// Package clipboard writes, reads and clears the system clipboard through the
// platform's command-line tool. Values travel over the tool's stdin, never as
// arguments, so they don't appear in process listings.
package clipboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"
)

const timeout = 5 * time.Second

// ErrNoTool means no supported clipboard tool was found.
var ErrNoTool = errors.New("no clipboard tool found: install wl-clipboard (Wayland), xclip or xsel (X11)")

// Tool is one platform clipboard tool.
type Tool struct {
	Name  string
	write []string
	read  []string
	clear []string // nil: clear by writing nothing
}

var (
	wayland = Tool{
		Name: "wl-copy",
		// --sensitive asks clipboard managers not to keep the value in history.
		write: []string{"wl-copy", "--sensitive"},
		read:  []string{"wl-paste", "--no-newline"},
		clear: []string{"wl-copy", "--clear"},
	}
	xclip = Tool{
		Name:  "xclip",
		write: []string{"xclip", "-selection", "clipboard", "-in"},
		read:  []string{"xclip", "-selection", "clipboard", "-out"},
	}
	xsel = Tool{
		Name:  "xsel",
		write: []string{"xsel", "--clipboard", "--input"},
		read:  []string{"xsel", "--clipboard", "--output"},
		clear: []string{"xsel", "--clipboard", "--clear"},
	}
	pbcopy = Tool{Name: "pbcopy", write: []string{"pbcopy"}, read: []string{"pbpaste"}}
)

// Detect picks the tool for the current session.
func Detect() (*Tool, error) {
	return detect(runtime.GOOS, os.Getenv, exec.LookPath)
}

func detect(goos string, getenv func(string) string, lookPath func(string) (string, error)) (*Tool, error) {
	var candidates []Tool
	switch {
	case goos == "darwin":
		candidates = []Tool{pbcopy}
	case getenv("WAYLAND_DISPLAY") != "":
		candidates = []Tool{wayland, xclip, xsel} // X11 tools work under XWayland
	case getenv("DISPLAY") != "":
		candidates = []Tool{xclip, xsel}
	}
	for _, t := range candidates {
		if t.available(lookPath) {
			return &t, nil
		}
	}
	return nil, ErrNoTool
}

func (t Tool) available(lookPath func(string) (string, error)) bool {
	for _, cmd := range [][]string{t.write, t.read, t.clear} {
		if cmd == nil {
			continue
		}
		if _, err := lookPath(cmd[0]); err != nil {
			return false
		}
	}
	return true
}

// Write puts v on the clipboard.
func (t Tool) Write(v []byte) error { return run(t.write, v, nil) }

// Clear empties the clipboard.
func (t Tool) Clear() error {
	if t.clear == nil {
		return run(t.write, nil, nil)
	}
	return run(t.clear, nil, nil)
}

// ClearIf returns true only when the matching entry was cleared. A changed
// entry is left alone. If the helper cannot read the clipboard, report that
// cleanup is unverified without echoing its output.
func (t Tool) ClearIf(sum [sha256.Size]byte) (bool, error) {
	var out bytes.Buffer
	err := run(t.read, nil, &out)
	current := out.Bytes()
	defer clear(current)
	if err != nil {
		return false, errors.New("clipboard contents could not be verified")
	}
	if sha256.Sum256(current) != sum {
		return false, nil
	}
	if err := t.Clear(); err != nil {
		return false, errors.New("clipboard helper failed to clear the entry")
	}
	return true, nil
}

// run executes argv with stdin. Without stdout capture the child's output goes
// to /dev/null: tools like xclip fork a server that would otherwise hold a
// captured pipe open.
func run(argv []string, stdin []byte, stdout *bytes.Buffer) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv comes from the fixed tool table above
	cmd.Stdin = bytes.NewReader(stdin)
	if stdout != nil {
		cmd.Stdout = stdout
	}
	return cmd.Run()
}
