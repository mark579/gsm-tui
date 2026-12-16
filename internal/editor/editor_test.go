package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestSweepRemovesOnlyOrphans(t *testing.T) {
	dir := t.TempDir()
	dead := exec.CommandContext(t.Context(), "true")
	if err := dead.Run(); err != nil {
		t.Skip("cannot start a process:", err)
	}
	own, err := Prepare(dir, []byte("mine"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{ // name → should survive
		filepath.Base(own.Path()):                            true,
		"gsm-tui-" + strconv.Itoa(dead.Process.Pid) + "-123": false,
		"gsm-tui-notapid-123":                                true,
		"other-file":                                         true,
	}
	for name := range files {
		if name != filepath.Base(own.Path()) {
			if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n := Sweep(dir); n != 1 {
		t.Errorf("Sweep removed %d files, want 1", n)
	}
	for name, keep := range files {
		_, err := os.Stat(filepath.Join(dir, name))
		if exists := err == nil; exists != keep {
			t.Errorf("%s exists = %v, want %v", name, exists, keep)
		}
	}
	if Sweep(filepath.Join(dir, "missing")) != 0 {
		t.Error("Sweep of a missing directory removed something")
	}
}

func TestPrepareFinishRemovesAndKeepsMode(t *testing.T) {
	dir := t.TempDir()
	s, err := Prepare(dir, []byte("initial"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
	if filepath.Dir(s.Path()) != dir {
		t.Errorf("temp file in %s, want %s", filepath.Dir(s.Path()), dir)
	}

	if err := os.WriteFile(s.Path(), []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Finish()
	if err != nil || string(got) != "edited\n" {
		t.Fatalf("Finish = %q, %v", got, err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Error("temp file not removed")
	}
}

func TestFinishRemovesEvenWhenReadFails(t *testing.T) {
	dir := t.TempDir()
	s, err := Prepare(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Replace the file with a directory so reading fails.
	if err := os.Remove(s.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(); err == nil {
		t.Fatal("expected a read error")
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Error("path left behind after failed read")
	}
}

func TestPrepareNeedsDir(t *testing.T) {
	if _, err := Prepare(filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Error("Prepare accepted a missing directory")
	}
}

func TestArgv(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	vim := append([]string{"nvim"}, vimFlags...)
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"default vi, hardened", nil, append(append([]string{"vi"}, vimFlags...), "/f")},
		{"VISUAL wins", map[string]string{"VISUAL": "nano", "EDITOR": "vim"}, []string{"nano", "/f"}},
		{"EDITOR with args", map[string]string{"EDITOR": "code --wait"}, []string{"code", "--wait", "/f"}},
		{"nvim path hardened, own args kept", map[string]string{"EDITOR": "/usr/bin/nvim -u NONE"}, append(append([]string{"/usr/bin/nvim"}, vim[1:]...), "-u", "NONE", "/f")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Argv(env(tc.env), "/f"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Argv = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTrimNewline(t *testing.T) {
	tests := []struct {
		in, want string
		trimmed  bool
	}{
		{"abc\n", "abc", true},
		{"abc\r\n", "abc", true},
		{"abc\n\n", "abc\n", true}, // only one
		{"abc", "abc", false},
		{"", "", false},
	}
	for _, tc := range tests {
		got, trimmed := TrimNewline([]byte(tc.in))
		if string(got) != tc.want || trimmed != tc.trimmed {
			t.Errorf("TrimNewline(%q) = %q, %v; want %q, %v", tc.in, got, trimmed, tc.want, tc.trimmed)
		}
	}
}
