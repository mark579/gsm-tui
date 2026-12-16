package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mark579/gsm-tui/internal/config"
	"github.com/mark579/gsm-tui/internal/gsm"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func ver(n, daysAgo int) *gsm.Version {
	return &gsm.Version{Number: n, Created: now.Add(-time.Duration(daysAgo) * 24 * time.Hour)}
}

var envs = []config.Env{
	{Name: "dev", Project: "p-dev"},
	{Name: "staging", Project: "p-stg"},
	{Name: "prod", Project: "p-prd", Protected: true},
}

func fixture() *gsm.Fake {
	f := gsm.NewFake()
	for _, p := range []string{"p-dev", "p-stg", "p-prd"} {
		f.Put(p, gsm.Secret{Name: "api-key", Latest: ver(4, 12)})
	}
	f.Put("p-dev", gsm.Secret{Name: "sftp-host-key", Latest: ver(1, 210)})
	f.Put("p-stg", gsm.Secret{Name: "sftp-host-key", Latest: ver(1, 210)})
	f.Put("p-dev", gsm.Secret{Name: "bot-secret", Latest: ver(7, 2)})
	f.Put("p-stg", gsm.Secret{Name: "bot-secret", Latest: ver(6, 9)})
	f.Put("p-prd", gsm.Secret{Name: "bot-secret"}) // no enabled version
	return f
}

// loaded runs every environment's load synchronously, as the program would.
func loaded(t *testing.T, client gsm.Client) Model {
	t.Helper()
	m := New(client, envs, func() time.Time { return now })
	m.render() // a fresh model must render before any load lands
	for i := range envs {
		next, _ := m.Update(m.load(i, m.gen)())
		m = next.(Model)
	}
	return m
}

func press(m Model, keys ...tea.KeyPressMsg) Model {
	for _, k := range keys {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	return m
}

func TestBuildRowsFlagsGaps(t *testing.T) {
	m := loaded(t, fixture())
	got := map[string]bool{}
	var order []string
	for _, r := range m.rows {
		got[r.name] = r.flagged
		order = append(order, r.name)
	}
	if strings.Join(order, ",") != "api-key,bot-secret,sftp-host-key" {
		t.Errorf("rows not sorted by name: %v", order)
	}
	want := map[string]bool{"api-key": false, "sftp-host-key": true, "bot-secret": true}
	for name, flagged := range want {
		if got[name] != flagged {
			t.Errorf("%s flagged = %v, want %v", name, got[name], flagged)
		}
	}
}

func TestViewShowsVersionsAgesAndGaps(t *testing.T) {
	out := loaded(t, fixture()).render()
	for _, want := range []string{"v4   12d", "v7   2d", "—  missing", "—  disabled", "3 secrets", "2 with gaps"} {
		if !strings.Contains(out, want) {
			t.Errorf("view missing %q:\n%s", want, out)
		}
	}
}

func TestFailedProjectOnlyAffectsItsColumn(t *testing.T) {
	f := fixture()
	f.FailProject("p-prd", status.Error(codes.PermissionDenied, "secretmanager.secrets.list denied"))
	m := loaded(t, f)
	m.width = 200 // error lines are cut to the terminal width
	out := m.render()
	if !strings.Contains(out, "prod ✗ denied") {
		t.Errorf("header does not show the error:\n%s", out)
	}
	if !strings.Contains(out, "secretmanager.secrets.list denied") {
		t.Errorf("full error not listed:\n%s", out)
	}
	if !strings.Contains(out, "v4   12d") {
		t.Errorf("other columns did not render:\n%s", out)
	}
	// sftp-host-key is only absent from prod. With prod unlistable that is
	// unknown, not a gap, so the row must not be flagged.
	for _, r := range m.rows {
		if r.name == "sftp-host-key" && r.flagged {
			t.Errorf("unknown cells must not flag a row")
		}
	}
}

func TestPerSecretErrorShowsInCell(t *testing.T) {
	f := fixture()
	f.Put("p-prd", gsm.Secret{Name: "api-key", Err: status.Error(codes.PermissionDenied, "no")})
	out := loaded(t, f).render()
	if !strings.Contains(out, "✗ denied") {
		t.Errorf("cell error not shown:\n%s", out)
	}
}

func TestStaleLoadIgnoredAfterRefresh(t *testing.T) {
	m := loaded(t, fixture())
	old := m.load(0, m.gen)
	m = press(m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	next, _ := m.Update(old())
	if !next.(Model).states[0].loading {
		t.Fatal("result from before the refresh was applied")
	}
}

func TestFilterAndCursor(t *testing.T) {
	m := loaded(t, fixture())
	m = press(m,
		tea.KeyPressMsg{Code: '/', Text: "/"},
		tea.KeyPressMsg{Code: 'K', Text: "K"}, // case-insensitive
		tea.KeyPressMsg{Code: 'e', Text: "e"},
		tea.KeyPressMsg{Code: 'y', Text: "y"},
		tea.KeyPressMsg{Code: tea.KeyEnter},
	)
	rows := m.visibleRows()
	if len(rows) != 2 || rows[0].name != "api-key" || rows[1].name != "sftp-host-key" {
		t.Fatalf("filter rows = %v", rows)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyRight})
	if m.cursorRow != 1 || m.cursorCol != 1 {
		t.Errorf("cursor = %d,%d, want clamped to 1,1", m.cursorRow, m.cursorCol)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(m.visibleRows()) != 3 {
		t.Errorf("esc did not clear the filter")
	}
}

func TestAge(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Minute:         "0m",
		5 * time.Minute:      "5m",
		3 * time.Hour:        "3h",
		49 * time.Hour:       "2d",
		210 * 24 * time.Hour: "210d",
	}
	for d, want := range cases {
		if got := age(d); got != want {
			t.Errorf("age(%v) = %s, want %s", d, got, want)
		}
	}
}

func TestErrCodeFallsBackForPlainErrors(t *testing.T) {
	if got := errCode(errors.New("boom")); got != "error" {
		t.Errorf("got %s", got)
	}
}
