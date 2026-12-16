// Package config loads the list of environments from the TOML config file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Env is one environment: a named GCP project.
type Env struct {
	Name      string `toml:"name"`
	Project   string `toml:"project"`
	Protected bool   `toml:"protected"`
}

// Config is the whole config file. Env order is column order.
type Config struct {
	Envs []Env `toml:"env"`
}

// DefaultPath is $XDG_CONFIG_HOME/gsm-tui/config.toml, falling back to
// ~/.config/gsm-tui/config.toml on every platform.
func DefaultPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "gsm-tui", "config.toml"), nil
}

// Load reads and validates the config file at path.
func Load(path string) (Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	// Reject unknown keys: a misspelt "protected" must not silently turn off
	// the confirmation guard.
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return Config{}, fmt.Errorf("config %s: unknown keys: %s", path, strings.Join(keys, ", "))
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

func (c Config) validate() error {
	if len(c.Envs) == 0 {
		return errors.New("no [[env]] entries")
	}
	seen := make(map[string]bool, len(c.Envs))
	projects := make(map[string]string, len(c.Envs))
	for i, e := range c.Envs {
		if e.Name == "" {
			return fmt.Errorf("env %d: name is empty", i+1)
		}
		if e.Project == "" {
			return fmt.Errorf("env %q: project is empty", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("env %q: name used twice", e.Name)
		}
		if other, ok := projects[e.Project]; ok {
			return fmt.Errorf("project %q used by both %q and %q", e.Project, other, e.Name)
		}
		projects[e.Project] = e.Name
		seen[e.Name] = true
	}
	return nil
}
