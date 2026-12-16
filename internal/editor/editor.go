// Package editor edits a secret value in the user's $EDITOR without writing
// it to disk: the temp file lives on a memory-backed filesystem, is mode
// 0600, and is removed when editing ends.
package editor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MemDir is the memory-backed directory used for temp files.
const MemDir = "/dev/shm"

// Available reports whether dir can hold temp files.
func Available(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("editing needs a memory-backed %s, which this system lacks", dir)
	}
	return nil
}

// Session is one temp file being edited.
type Session struct {
	path string
}

// Prepare writes initial to a new 0600 temp file in dir.
func Prepare(dir string, initial []byte) (*Session, error) {
	if err := Available(dir); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "gsm-tui-*") // CreateTemp uses mode 0600
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	s := &Session{path: f.Name()}
	_, werr := f.Write(initial)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		s.Remove()
		return nil, fmt.Errorf("write temp file: %w", err)
	}
	return s, nil
}

// Path is the temp file's path.
func (s *Session) Path() string { return s.path }

// Command builds the editor command for this session's file.
func (s *Session) Command(getenv func(string) string) *exec.Cmd {
	argv := Argv(getenv, s.path)
	return exec.Command(argv[0], argv[1:]...) //nolint:gosec,noctx // gosec: the user's own $VISUAL/$EDITOR is the intended command; noctx: it runs interactively until the user exits
}

// Finish reads the edited contents and removes the file. It always removes
// the file, even when reading fails.
func (s *Session) Finish() ([]byte, error) {
	defer s.Remove()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read edited file: %w", err)
	}
	return b, nil
}

// Remove deletes the temp file. Safe to call more than once.
func (s *Session) Remove() { _ = os.Remove(s.path) }

// vimFlags stop vi/vim/nvim from copying the buffer to disk: no swap file,
// no viminfo/ShaDa (registers, history), no undo file, no backups. The
// options go in --cmd (before the user's config) and again in -c (after the
// config and the file have loaded), because a user config that turns on
// undofile would otherwise win.
var vimFlags = []string{
	"-n", "-i", "NONE",
	"--cmd", "set noundofile nobackup nowritebackup",
	"-c", "set noundofile nobackup nowritebackup | setlocal noswapfile noundofile",
}

// Argv is the editor command line for path: $VISUAL, else $EDITOR, else vi.
// The variable may carry arguments ("code --wait").
func Argv(getenv func(string) string, path string) []string {
	cmd := strings.Fields(getenv("VISUAL"))
	if len(cmd) == 0 {
		cmd = strings.Fields(getenv("EDITOR"))
	}
	if len(cmd) == 0 {
		cmd = []string{"vi"}
	}
	switch filepath.Base(cmd[0]) {
	case "vi", "vim", "nvim", "gvim":
		cmd = append(cmd[:1:1], append(append([]string(nil), vimFlags...), cmd[1:]...)...)
	}
	return append(cmd, path)
}

// TrimNewline removes one trailing newline (LF or CRLF), which editors add on
// save. It reports whether it removed one.
func TrimNewline(b []byte) ([]byte, bool) {
	if t, ok := bytes.CutSuffix(b, []byte("\r\n")); ok {
		return t, true
	}
	if t, ok := bytes.CutSuffix(b, []byte("\n")); ok {
		return t, true
	}
	return b, false
}
