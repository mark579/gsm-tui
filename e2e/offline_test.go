//go:build e2e

package e2e

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Only the controlled demo needs a clipboard. Model a single synthetic copy
// in the helper without saving clipboard contents or invoking desktop tools.
func installClipboard(t *testing.T, dir string) {
	t.Helper()
	const script = `#!/bin/sh
set -eu
case "$3" in
    -in)
        value=$(cat)
        case "$value" in
            demo-current-dev) : > "$HOME/copied" ;;
            "") : > "$HOME/cleared" ;;
            *) exit 1 ;;
        esac ;;
    -out)
        test -f "$HOME/copied"
        printf '%s' demo-current-dev ;;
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
