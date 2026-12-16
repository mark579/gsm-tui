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

	deps := ui.Deps{Client: client}
	if tool, err := clipboard.Detect(); err != nil {
		deps.ClipboardErr = err
	} else {
		deps.Clipboard = tool
	}

	final, runErr := tea.NewProgram(ui.New(cfg.Envs, deps)).Run()
	// Quitting before the copy countdown ends must not leave a secret on the
	// clipboard.
	if m, ok := final.(ui.Model); ok {
		if err := m.ClearCopied(); err != nil {
			fmt.Fprintln(os.Stderr, "gsm-tui: could not clear clipboard:", err)
		}
	}
	return runErr
}
