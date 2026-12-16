//go:build e2e

package e2e

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only the controlled demo needs a clipboard. Track synthetic copies
// in the helper without saving clipboard contents or invoking desktop tools.
func installClipboard(t *testing.T, dir string) {
	t.Helper()
	const script = `#!/bin/sh
set -eu
case "$3" in
    -in)
        value=$(cat)
        case "$value" in
            demo-current-dev|demo-current-staging)
                : > "$HOME/writing"
                if test -f "$HOME/delay"; then sleep 1; fi
                case "$value" in
                    demo-current-dev) : > "$HOME/dev" ;;
                    demo-current-staging) : > "$HOME/staging" ;;
                esac ;;
            "") : > "$HOME/cleared" ;;
            *) exit 1 ;;
        esac ;;
    -out)
        if test -f "$HOME/unreadable"; then
            printf demo-current-dev >&2
            exit 1
        elif test -f "$HOME/changed"; then printf newer
        elif test -f "$HOME/staging"; then printf demo-current-staging
        elif test -f "$HOME/dev"; then printf demo-current-dev
        else exit 1; fi ;;
    *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// Follow the demo and its helpers, not the tmux server. Include exit_group
// so an empty trace cannot be mistaken for a successful offline test.
func traceArgs(path string) []string {
	return []string{"strace", "-f", "-qq", "-e", "trace=socket,connect,exit_group", "-o", path}
}

func attemptedIP(t *testing.T, path string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	trace := string(data)
	if !strings.Contains(trace, "exit_group(") {
		t.Fatal("no process exit recorded in demo trace")
	}
	return strings.Contains(trace, "AF_INET") // includes AF_INET6
}

func verifyTrace(t *testing.T, path string) {
	t.Helper()
	if attemptedIP(t, path) {
		t.Fatal("demo attempted IPv4 or IPv6 networking")
	}
	t.Log("demo and helpers made no IPv4 or IPv6 socket attempts")
}

// Verify the observer separately from the application. The child opens an
// ephemeral UDP socket inside the isolated namespace without sending packets.
func TestOfflineObserver(t *testing.T) {
	if os.Getenv("GSM_OFFLINE_BIN") == "" {
		t.Skip("requires make offline")
	}
	if os.Getenv("GSM_TEST_SOCKET") == "1" {
		var lc net.ListenConfig
		conn, err := lc.ListenPacket(t.Context(), "udp4", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}

	path := filepath.Join(t.TempDir(), "control")
	args := append(traceArgs(path), os.Args[0], "-test.run=^TestOfflineObserver$")
	cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "GSM_TEST_SOCKET=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("trace control: %v: %s", err, out)
	}
	if !attemptedIP(t, path) {
		t.Fatal("observer missed the control socket")
	}
}

func (p terminal) mark(name string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), nil, 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p terminal) marked(name string) bool {
	p.t.Helper()
	_, err := os.Stat(filepath.Join(p.dir, name))
	if err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	return err == nil
}

func testClipboard(t *testing.T, bin string) {
	t.Helper()
	t.Run("clipboard unavailable", func(t *testing.T) {
		p := startDemo(t, bin, false)
		p.keys("c")
		p.wait("copy unavailable")
		p.quit()
	})
	t.Run("consecutive copies and quit", func(t *testing.T) {
		p := start(t, bin)
		p.keys("c")
		p.wait("copied api-key (dev v2)")
		p.keys("l", "c")
		p.wait("copied api-key (staging v2)")
		p.quit()
		if !p.marked("dev") || !p.marked("staging") || !p.marked("cleared") {
			t.Fatal("latest copy not cleared at exit")
		}
	})
	t.Run("quit during clipboard write", func(t *testing.T) {
		p := start(t, bin)
		p.mark("delay")
		p.keys("c")
		for deadline := time.Now().Add(3 * time.Second); !p.marked("writing"); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("clipboard helper did not start")
			}
		}
		p.quit()
		if !p.marked("cleared") {
			t.Fatal("delayed write was not cleared on exit")
		}
	})
	for _, tc := range []struct {
		mode, want string
		cleared    bool
	}{
		{"unchanged", "clipboard cleared", true},
		{"changed", "clipboard changed, left untouched", false},
		{"unreadable", "clipboard cleanup unverified", false},
	} {
		t.Run("clipboard expiry "+tc.mode, func(t *testing.T) {
			t.Parallel()
			p := start(t, bin)
			p.keys("c")
			p.wait("clipboard clears")
			p.mark(tc.mode)
			screen := p.waitFor(40*time.Second, 200*time.Millisecond, tc.want)
			if strings.Contains(screen, "demo-current-dev") {
				t.Fatal("clipboard value in expiry status")
			}
			if p.marked("cleared") != tc.cleared {
				t.Fatal("unexpected cleanup at expiry")
			}
			p.quit()
			if p.marked("cleared") != tc.cleared {
				t.Fatal("unexpected cleanup at exit")
			}
		})
	}
}
