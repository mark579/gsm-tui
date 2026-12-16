// Command gsm-tui shows Google Secret Manager secrets across environments in
// one grid.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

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
	var configPath string
	flag.Func("config", "path to config file (defaults to the user config)", func(path string) error {
		if path == "" {
			return errors.New("config path cannot be empty")
		}
		configPath = path
		return nil
	})
	readOnly := flag.Bool("readonly", false, "disable every write action")
	demo := flag.Bool("demo", false, "run with disposable sample data and an in-memory Secret Manager API")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected arguments; use --demo for sample data")
	}
	deps := ui.Deps{ReadOnly: *readOnly, Demo: *demo}
	if *demo {
		if configPath != "" {
			return errors.New("--demo cannot be used with --config")
		}
		client, err := gsm.NewDemo(context.Background(), time.Now())
		if err != nil {
			return fmt.Errorf("start demo: %w", err)
		}
		defer client.Close()
		deps.Client = client
		return runUI([]config.Env{
			{Name: "dev", Project: "demo-dev"},
			{Name: "staging", Project: "demo-staging"},
			{Name: "prod", Project: "demo-prod", Protected: true},
		}, deps)
	}

	if configPath == "" {
		path, err := config.DefaultPath()
		if err != nil {
			return err
		}
		configPath = path
	}
	cfg, err := config.Load(configPath)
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

	deps.Client = client
	return runUI(cfg.Envs, deps)
}

func runUI(envs []config.Env, deps ui.Deps) error {
	if tool, err := clipboard.Detect(); err != nil {
		deps.ClipboardErr = err
	} else {
		deps.Clipboard = tool
	}

	final, runErr := tea.NewProgram(ui.New(envs, deps)).Run()
	// Quitting early must not leave a secret on the clipboard or in a temp
	// file.
	if m, ok := final.(ui.Model); ok {
		if err := m.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "gsm-tui: could not clear clipboard:", err)
		}
	}
	return runErr
}
