package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadKeepsFileOrder(t *testing.T) {
	c, err := Load(write(t, `
[[env]]
name = "dev"
project = "example-dev"

[[env]]
name = "prod"
project = "example-prod"
protected = true
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Env{
		{Name: "dev", Project: "example-dev"},
		{Name: "prod", Project: "example-prod", Protected: true},
	}
	if len(c.Envs) != len(want) {
		t.Fatalf("got %d envs, want %d", len(c.Envs), len(want))
	}
	for i := range want {
		if c.Envs[i] != want[i] {
			t.Errorf("env %d = %+v, want %+v", i, c.Envs[i], want[i])
		}
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"empty":      {``, "no [[env]]"},
		"no name":    {"[[env]]\nproject = \"p\"", "name is empty"},
		"no project": {"[[env]]\nname = \"dev\"", "project is empty"},
		"dup name":   {"[[env]]\nname = \"dev\"\nproject = \"a\"\n[[env]]\nname = \"dev\"\nproject = \"b\"", "used twice"},
		"duplicate project": {`[[env]]
name = "prod"
project = "example-prod"
protected = true
[[env]]
name = "alias"
project = "example-prod"
`, `project "example-prod" used by both "prod" and "alias"`},
		"misspelt key": {"[[env]]\nname = \"prod\"\nproject = \"p\"\nprotcted = true", "unknown keys"},
		"bad toml":     {"[[env]\n", "read config"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestDefaultPathUsesXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	p, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if p != "/tmp/xdg/gsm-tui/config.toml" {
		t.Fatalf("got %s", p)
	}
}
