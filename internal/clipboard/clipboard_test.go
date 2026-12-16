package clipboard

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDetect(t *testing.T) {
	has := func(names ...string) func(string) (string, error) {
		return func(n string) (string, error) {
			if slices.Contains(names, n) {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("not found")
		}
	}
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }

	tests := []struct {
		name   string
		goos   string
		env    map[string]string
		tools  []string
		want   string
		noTool bool
	}{
		{name: "wayland", goos: "linux", env: map[string]string{"WAYLAND_DISPLAY": "w"}, tools: []string{"wl-copy", "wl-paste", "xclip"}, want: "wl-copy"},
		{name: "wayland without wl-paste falls back", goos: "linux", env: map[string]string{"WAYLAND_DISPLAY": "w"}, tools: []string{"wl-copy", "xclip"}, want: "xclip"},
		{name: "x11 xsel", goos: "linux", env: map[string]string{"DISPLAY": ":0"}, tools: []string{"xsel"}, want: "xsel"},
		{name: "macos", goos: "darwin", tools: []string{"pbcopy", "pbpaste"}, want: "pbcopy"},
		{name: "headless", goos: "linux", tools: []string{"xclip"}, noTool: true},
		{name: "nothing installed", goos: "linux", env: map[string]string{"DISPLAY": ":0"}, noTool: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := detect(tc.goos, env(tc.env), has(tc.tools...))
			if tc.noTool {
				if !errors.Is(err, ErrNoTool) {
					t.Fatalf("err = %v, want ErrNoTool", err)
				}
				return
			}
			if err != nil || got.Name != tc.want {
				t.Fatalf("got %v, %v; want %s", got, err, tc.want)
			}
		})
	}
}

// stubTool is a clipboard backed by a file, driven through real processes.
func stubTool(t *testing.T) (Tool, string) {
	t.Helper()
	dir := t.TempDir()
	board := filepath.Join(dir, "board")
	script := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return Tool{
		Name:  "stub",
		write: []string{script("write", "cat > "+board)},
		read:  []string{script("read", "test -s "+board+" && cat "+board)},
		clear: []string{script("clear", ": > "+board)},
	}, board
}

func readBoard(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriteAndClearIf(t *testing.T) {
	tool, board := stubTool(t)
	if err := tool.Write([]byte("test-value")); err != nil {
		t.Fatal(err)
	}
	if got := readBoard(t, board); got != "test-value" {
		t.Fatal("board mismatch")
	}

	// Someone copied something else since: leave it.
	if err := tool.Write([]byte("newer")); err != nil {
		t.Fatal(err)
	}
	if cleared, err := tool.ClearIf(sha256.Sum256([]byte("test-value"))); err != nil || cleared {
		t.Fatal("expected changed clipboard")
	}
	if got := readBoard(t, board); got != "newer" {
		t.Fatal("ClearIf cleared someone else's copy: board mismatch")
	}

	// Still ours: clear it.
	if cleared, err := tool.ClearIf(sha256.Sum256([]byte("newer"))); err != nil || !cleared {
		t.Fatal("expected clear to succeed")
	}
	if got := readBoard(t, board); got != "" {
		t.Fatal("board should be empty")
	}

	if cleared, err := tool.ClearIf(sha256.Sum256(nil)); err == nil || cleared {
		t.Fatal("expected unverified status for unreadable clipboard")
	}
}

func TestClearWithoutClearCommandWritesNothing(t *testing.T) {
	tool, board := stubTool(t)
	tool.clear = nil
	if err := tool.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tool.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := readBoard(t, board); got != "" {
		t.Error("board should be empty")
	}
}
