// Command gsm-tui shows Google Secret Manager secrets across environments in
// one grid.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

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

	_, err = tea.NewProgram(ui.New(client, cfg.Envs, time.Now)).Run()
	return err
}
