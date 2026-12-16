package ui

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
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
	for i := range envs {
		m = update(m, m.load(i, m.gen)())
	}
	return update(m, tea.WindowSizeMsg{Width: 120, Height: 30})
}

func update(m Model, msg tea.Msg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

func keys(s string) []tea.KeyPressMsg {
	var out []tea.KeyPressMsg
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

func press(m Model, ks ...tea.KeyPressMsg) Model {
	for _, k := range ks {
		m = update(m, k)
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.render()) }

func mustContain(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("screen missing %q:\n%s", w, out)
		}
	}
}

func TestFreshModelRendersLoading(t *testing.T) {
	m := New(fixture(), envs, func() time.Time { return now })
	mustContain(t, screen(m), "loading…", m.spinner.View()+" dev", "prod *")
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

func TestScreenShowsCellsTitleAndStatus(t *testing.T) {
	out := screen(loaded(t, fixture()))
	mustContain(t, out, "missing", "disabled", "3 secrets · 2 with gaps", "dev · p-dev", "1/3", "prod *")
	if !regexp.MustCompile(`v4\s+12d`).MatchString(out) {
		t.Errorf("no version/age cell:\n%s", out)
	}
	if got := strings.Count(out, "●"); got != 2 {
		t.Errorf("gap markers = %d, want 2", got)
	}
}

func TestFailedProjectOnlyAffectsItsColumn(t *testing.T) {
	f := fixture()
	f.FailProject("p-prd", status.Error(codes.PermissionDenied, "secretmanager.secrets.list denied"))
	m := loaded(t, f)
	out := screen(m)
	mustContain(t, out, "prod * ✗ denied")
	if !regexp.MustCompile(`v4\s+12d`).MatchString(out) {
		t.Errorf("other columns did not render:\n%s", out)
	}
	// The full error shows in the status line once prod is selected.
	m = press(m, keys("ll")...)
	mustContain(t, screen(m), "✗ prod (p-prd):", "secretmanager.secrets.list denied")

	// sftp-host-key is only absent from prod. With prod unlistable that is
	// unknown, not a gap, so the row must not be flagged.
	for _, r := range m.rows {
		if r.name == "sftp-host-key" && r.flagged {
			t.Errorf("unknown cells must not flag a row")
		}
	}
}

func TestPerSecretErrorShowsInCellAndStatus(t *testing.T) {
	f := fixture()
	f.Put("p-dev", gsm.Secret{Name: "api-key", Err: status.Error(codes.PermissionDenied, "no access")})
	out := screen(loaded(t, f))
	mustContain(t, out, "✗ denied", "✗ api-key in dev:", "no access")
}

func TestStaleLoadIgnoredAfterRefresh(t *testing.T) {
	m := loaded(t, fixture())
	old := m.load(0, m.gen)
	m = press(m, keys("r")...)
	if !update(m, old()).states[0].loading {
		t.Fatal("result from before the refresh was applied")
	}
}

func TestFilterAndCursor(t *testing.T) {
	m := loaded(t, fixture())
	m = press(m, keys("/Key")...) // case-insensitive
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	rows := m.visibleRows()
	if len(rows) != 2 || rows[0].name != "api-key" || rows[1].name != "sftp-host-key" {
		t.Fatalf("filter rows = %v", rows)
	}
	mustContain(t, screen(m), "filter: Key")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyRight})
	if m.cursorRow != 1 || m.cursorCol != 1 {
		t.Errorf("cursor = %d,%d, want clamped to 1,1", m.cursorRow, m.cursorCol)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(m.visibleRows()) != 3 {
		t.Errorf("esc did not clear the filter")
	}
}

func TestGapsOnly(t *testing.T) {
	m := press(loaded(t, fixture()), keys("!")...)
	if n := len(m.visibleRows()); n != 2 {
		t.Fatalf("gaps only shows %d rows, want 2", n)
	}
	mustContain(t, screen(m), "gaps only", "1/2")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.gapsOnly {
		t.Error("esc did not turn off gaps only")
	}
}

func TestHelpToggle(t *testing.T) {
	m := press(loaded(t, fixture()), keys("?")...)
	mustContain(t, screen(m), "page down", "* protected")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.help.ShowAll {
		t.Error("esc did not close help")
	}
	if strings.Contains(screen(m), "page down") {
		t.Error("full help still shown")
	}
}

func TestNarrowTerminalScrollsColumnsAndKeepsName(t *testing.T) {
	m := update(loaded(t, fixture()), tea.WindowSizeMsg{Width: 50, Height: 20})
	if fit := m.layout().fit; fit != 1 {
		t.Fatalf("fit = %d, want 1 at width 50", fit)
	}
	out := screen(m)
	mustContain(t, out, "NAME", "dev", "›")
	if strings.Contains(out, "staging") {
		t.Errorf("hidden column rendered:\n%s", out)
	}
	m = press(m, keys("ll")...)
	out = screen(m)
	mustContain(t, out, "NAME", "‹", "prod")
	if strings.Contains(out, "›") {
		t.Errorf("right marker shown at the last column:\n%s", out)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if w := ansi.StringWidth(line); w > 50 {
			t.Errorf("line wider than terminal (%d): %q", w, line)
		}
	}
}

func TestColWindow(t *testing.T) {
	tests := []struct{ n, fit, cursor, offset, want int }{
		{n: 3, fit: 3, cursor: 2, offset: 0, want: 0},
		{n: 5, fit: 2, cursor: 3, offset: 0, want: 2},
		{n: 5, fit: 2, cursor: 1, offset: 3, want: 1},
		{n: 5, fit: 2, cursor: 2, offset: 1, want: 1}, // already visible: no jump
		{n: 5, fit: 0, cursor: 4, offset: 0, want: 4}, // at least one column
	}
	for _, tc := range tests {
		if got := colWindow(tc.n, tc.fit, tc.cursor, tc.offset); got != tc.want {
			t.Errorf("colWindow(%+v) = %d, want %d", tc, got, tc.want)
		}
	}
}

func TestNoColorSelectionUsesReverse(t *testing.T) {
	m := loaded(t, fixture())
	if m.styles.selected.GetReverse() {
		t.Fatal("colour terminals should use a background, not reverse")
	}
	m = update(m, tea.ColorProfileMsg{Profile: colorprofile.Ascii})
	if !m.styles.selected.GetReverse() {
		t.Error("no-colour terminals must use reverse video for the selection")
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
