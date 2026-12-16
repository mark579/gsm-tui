// Command gsm-tui shows Google Secret Manager secrets across environments in
// one grid.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/mark579/gsm-tui/internal/clipboard"
	"github.com/mark579/gsm-tui/internal/config"
	"github.com/mark579/gsm-tui/internal/editor"
	"github.com/mark579/gsm-tui/internal/gsm"
	"github.com/mark579/gsm-tui/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gsm-tui:", err)
		os.Exit(1)
	}
}

func run() error {
	defaultPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	configPath := flag.String("config", defaultPath, "path to config file")
	readOnly := flag.Bool("readonly", false, "disable every write action")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	client, err := gsm.NewGCP(context.Background())
	if err != nil {
		return err
	}
	defer client.Close()

	// A previous run killed while its editor was open leaves its temp file
	// behind; it can only be removed now.
	editor.Sweep(editor.MemDir)

	deps := ui.Deps{Client: client, ReadOnly: *readOnly}
	if tool, err := clipboard.Detect(); err != nil {
		deps.ClipboardErr = err
	} else {
		deps.Clipboard = tool
	}

	final, runErr := tea.NewProgram(ui.New(cfg.Envs, deps)).Run()
	// Quitting early must not leave a secret on the clipboard or in a temp
	// file.
	if m, ok := final.(ui.Model); ok {
		if err := m.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "gsm-tui: could not clear clipboard:", err)
		}
	}
	return runErr
}
