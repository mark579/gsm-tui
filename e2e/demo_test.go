//go:build e2e

// Package e2e drives the real binary through a private tmux pseudo-terminal.
package e2e

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type terminal struct {
	t         *testing.T
	dir       string
	socket    string
	clipboard bool
}

func (p terminal) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-S", p.socket, "-f", "/dev/null"}, args...)...)
	// Do not inherit the user's tmux session, cloud settings or desktop.
	cmd.Env = []string{
		"PATH=" + p.dir + ":" + os.Getenv("PATH"), "HOME=" + p.dir, "SHELL=/bin/sh", "LANG=C.UTF-8", "TZ=UTC",
		"VISUAL=/bin/sh " + filepath.Join(p.dir, "edit"), "GOOGLE_APPLICATION_CREDENTIALS=" + filepath.Join(p.dir, "missing.json"),
	}
	if p.clipboard {
		cmd.Env = append(cmd.Env, "DISPLAY=:demo")
	}
	return cmd
}

func (p terminal) run(args ...string) string {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 5*time.Second)
	defer cancel()
	out, err := p.command(ctx, args...).CombinedOutput()
	if err != nil {
		p.t.Fatalf("tmux %s: %v", args[0], err)
	}
	return string(out)
}

func (p terminal) keys(keys ...string) {
	p.t.Helper()
	p.run(append([]string{"send-keys"}, keys...)...)
}

// Wait for rendered state, including asynchronous column reloads. Keep both
// the screen and expected values out of failure logs.
func (p terminal) wait(wants ...string) string {
	p.t.Helper()
	return p.waitFor(8*time.Second, 30*time.Millisecond, wants...)
}

func (p terminal) waitFor(timeout, interval time.Duration, wants ...string) string {
	p.t.Helper()
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(interval) {
		screen := strings.Join(strings.Fields(p.run("capture-pane", "-p")), " ")
		ok := true
		for _, want := range wants {
			if !strings.Contains(screen, want) {
				ok = false
				break
			}
		}
		if ok {
			return screen
		}
	}
	p.t.Fatal("timed out waiting for expected terminal state")
	return ""
}

func start(t *testing.T, bin string, flags ...string) terminal {
	t.Helper()
	return startDemo(t, bin, os.Getenv("GSM_OFFLINE_BIN") != "", flags...)
}

func startDemo(t *testing.T, bin string, clipboard bool, flags ...string) terminal {
	t.Helper()
	// Unix socket paths are short. CI's TMPDIR plus the subtest name can
	// exceed the limit before tmux even starts.
	dir, err := os.MkdirTemp("/tmp", "gsm-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	p := terminal{t: t, clipboard: clipboard, dir: dir, socket: filepath.Join(dir, "tmux.sock")}
	const script = `set -eu
printf '%s' "$1" > "$HOME/edited-path"
printf 'edited-in-demo\n' > "$1"
`
	if err := os.WriteFile(filepath.Join(dir, "edit"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = p.command(ctx, "kill-server").Run()
	})
	args := []string{"new-session", "-d", "-x", "120", "-y", "30"}
	if os.Getenv("GSM_OFFLINE_BIN") != "" {
		if clipboard {
			installClipboard(t, dir)
		}
		// Keep stdout attached to the terminal. Check stderr in memory, including
		// helper failures on exit, without saving diagnostics or printing values.
		const diagnostics = `exec 3>&1
"$@" 2>&1 >&3 | awk '/demo-current-|demo-old-|demo-mail|edited-in-demo|demo-shared/ { leaked=1 } END { exit leaked }'`
		args = append(args, "bash", "-o", "pipefail", "-c", diagnostics, "demo")
		args = append(args, traceArgs(filepath.Join(dir, "sockets"))...)
	}
	args = append(args, bin, "--demo")
	p.run(append(args, flags...)...)
	p.run("set-option", "-w", "remain-on-exit", "on")
	p.wait("DEMO", "api-key v2 3d v2 3d v2 3d", "smtp-password v1 2d missing missing", "worker-token missing v1 9d disabled")
	return p
}

func (p terminal) quit() {
	p.t.Helper()
	p.keys("q")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
		if strings.TrimSpace(p.run("display-message", "-p", "#{pane_dead}:#{pane_dead_status}")) == "1:0" {
			if os.Getenv("GSM_OFFLINE_BIN") != "" {
				verifyTrace(p.t, filepath.Join(p.dir, "sockets"))
			}
			return
		}
	}
	p.t.Fatal("demo did not exit cleanly")
}

func TestDemo(t *testing.T) {
	bin := os.Getenv("GSM_OFFLINE_BIN")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "gsm-tui")
		if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "..").CombinedOutput(); err != nil {
			t.Fatalf("build: %v: %s", err, out)
		}
	} else {
		testClipboard(t, bin)
	}

	t.Run("compare and diff", func(t *testing.T) {
		p := start(t, bin)
		p.keys("j", "d")
		if strings.Contains(p.wait("DEBUG ✓ ✓ missing", "PORT ✓ ✓ ✓"), "8080") {
			t.Fatal("key diff displayed a value")
		}
		p.keys("Escape")
		p.wait("NAME dev staging prod")
		p.keys("j", "=")
		if strings.Contains(p.wait("all 3 compared environments hold the same value"), "demo-shared") {
			t.Fatal("comparison displayed a value")
		}
		p.quit()
	})

	t.Run("editor and reveal", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("Add version requires Linux /dev/shm")
		}
		p := start(t, bin)
		p.keys("a")
		p.wait("Add version", "one trailing newline removed", "[ Confirm ]")
		path, err := os.ReadFile(filepath.Join(p.dir, "edited-path"))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(string(path)) != "/dev/shm" {
			t.Fatal("unexpected editor directory")
		}
		if _, err := os.Stat(string(path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("editor file was not removed")
		}
		p.keys("Tab", "Enter")
		p.wait("NAME dev staging prod", "api-key v3 0m", "added api-key v3 in dev")
		p.keys("v")
		if strings.Contains(p.wait("••••••••"), "edited-in-demo") {
			t.Fatal("reveal started unmasked")
		}
		p.keys("v")
		p.wait("edited-in-demo")
		p.keys("Escape")
		p.wait("NAME dev staging prod", "api-key v3 0m")
		p.quit()
	})

	t.Run("protected promotion", func(t *testing.T) {
		p := start(t, bin)
		p.keys("j", "j", "j", "p")
		p.wait("Promote to:", "create the secret")
		p.keys("j", "Enter")
		p.wait("demo-prod", "Type the secret name")
		// Enter with an incomplete name must leave the review active.
		p.keys("smtp-passwor", "Tab", "Enter", "d")
		p.wait("Type the secret name to confirm: smtp-password", "nothing is written until you confirm")
		p.keys("Enter")
		p.wait("created smtp-password in prod", "smtp-password v1 2d missing v1")
		p.keys("l", "l", "v")
		p.wait("••••••••", "prod v1")
		p.keys("v")
		p.wait("demo-mail")
		p.keys("Escape")
		p.wait("smtp-password v1 2d missing v1")
		p.quit()
	})

	t.Run("resize cancel disable and roll back", func(t *testing.T) {
		p := start(t, bin)
		p.keys("Enter")
		p.wait("v2 enabled", "v1 enabled")
		p.keys("x", "Tab")
		p.wait("Disable version", "There is no fallback")
		p.run("resize-window", "-y", "10")
		p.wait("Resize terminal")
		p.keys("Enter", "Escape")
		p.wait("v2 enabled", "v1 enabled")
		p.run("resize-window", "-y", "30")
		p.keys("x")
		p.wait("Disable version", "[ Confirm ]")
		p.keys("Enter")
		p.wait("v2 enabled", "v1 enabled")
		p.keys("x", "Tab", "Enter")
		p.wait("v2 disabled", "v1 enabled")
		p.keys("j", "b")
		p.wait("add a copy of v1 as the new latest")
		p.keys("Tab", "Enter")
		p.wait("v3 enabled", "v2 disabled", "rolled back api-key")
		p.keys("Escape")
		p.wait("NAME dev staging prod", "api-key v3 0m")
		p.keys("v")
		p.wait("••••••••")
		p.keys("v")
		p.wait("demo-old-dev")
		p.keys("Escape")
		p.wait("NAME dev staging prod", "api-key v3 0m")
		p.quit()
	})

	t.Run("fresh read-only session", func(t *testing.T) {
		p := start(t, bin, "--readonly")
		p.wait("read-only")
		p.keys("a", "p", "Enter")
		p.wait("v2 enabled", "v1 enabled")
		p.keys("x", "j", "b", "Escape")
		p.wait("read-only", "api-key v2 3d v2 3d v2 3d")
		p.quit()
	})
}
