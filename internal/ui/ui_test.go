package ui

import (
	"crypto/sha256"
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

var envs = []config.Env{
	{Name: "dev", Project: "p-dev"},
	{Name: "staging", Project: "p-stg"},
	{Name: "prod", Project: "p-prd", Protected: true},
}

// hist builds n versions: v1..v(n-1) disabled, vn enabled with payload and
// created daysAgo.
func hist(n, daysAgo int, payload string) []gsm.FakeVersion {
	vs := make([]gsm.FakeVersion, n)
	created := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
	for i := range vs {
		vs[i] = gsm.FakeVersion{State: gsm.StateDisabled, Created: created.Add(-time.Duration(n-i) * time.Hour), Payload: []byte("old")}
	}
	vs[n-1] = gsm.FakeVersion{State: gsm.StateEnabled, Created: created, Payload: []byte(payload)}
	return vs
}

func fixture() *gsm.Fake {
	f := gsm.NewFake()
	f.Put("p-dev", "api-key", hist(4, 12, "val-shared")...)
	f.Put("p-stg", "api-key", hist(4, 12, "val-staging")...)
	f.Put("p-prd", "api-key", hist(4, 12, "val-shared")...)
	f.Put("p-dev", "sftp-host-key", hist(1, 210, "k1")...)
	f.Put("p-stg", "sftp-host-key", hist(1, 210, "k1")...)
	f.Put("p-dev", "bot-secret", hist(7, 2, "b7")...)
	f.Put("p-stg", "bot-secret", hist(6, 9, "b6")...)
	f.Put("p-prd", "bot-secret", gsm.FakeVersion{State: gsm.StateDisabled, Created: now}) // nothing enabled
	f.Put("p-dev", "config-env", hist(1, 1, "A=1\nB=2\n")...)
	f.Put("p-stg", "config-env", hist(1, 1, "A=1\n")...)
	f.Put("p-prd", "config-env", hist(1, 1, `{"A": 1, "B": 2}`)...)
	return f
}

// fakeClip records the clipboard in memory.
type fakeClip struct {
	board    []byte
	clearIfs [][sha256.Size]byte
}

func (c *fakeClip) Write(v []byte) error { c.board = append([]byte(nil), v...); return nil }

func (c *fakeClip) ClearIf(sum [sha256.Size]byte) error {
	c.clearIfs = append(c.clearIfs, sum)
	if sha256.Sum256(c.board) == sum {
		c.board = nil
	}
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

type harness struct {
	m     Model
	clip  *fakeClip
	clock *clock
}

// loaded runs every environment's load synchronously, as the program would.
func loaded(t *testing.T, client gsm.Client) *harness {
	t.Helper()
	h := &harness{clip: &fakeClip{}, clock: &clock{t: now}}
	m := New(envs, Deps{Client: client, Clipboard: h.clip, Now: h.clock.now})
	for i := range envs {
		m = update(m, m.load(i, m.gen)())
	}
	h.m = update(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	return h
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

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	right = tea.KeyPressMsg{Code: tea.KeyRight}
)

func (h *harness) press(ks ...tea.KeyPressMsg) *harness {
	for _, k := range ks {
		h.m = update(h.m, k)
	}
	return h
}

// act presses a key that starts a command, runs the command's first part
// (the API call, not the spinner) and applies the result.
func (h *harness) act(k tea.KeyPressMsg) *harness {
	next, cmd := h.m.Update(k)
	h.m = next.(Model)
	if cmd == nil {
		return h
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		msg = b[0]()
	}
	h.m = update(h.m, msg)
	return h
}

// to moves the cursor to the named row and environment column.
func (h *harness) to(name string, col int) *harness {
	for i, r := range h.m.visibleRows() {
		if r.name == name {
			h.m.cursorRow, h.m.cursorCol = i, col
			h.m.clamp()
			return h
		}
	}
	panic("no row " + name)
}

func (h *harness) text() string { return ansi.Strip(h.m.render()) }

func mustContain(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("screen missing %q:\n%s", w, out)
		}
	}
}

func mustNotContain(t *testing.T, out string, nots ...string) {
	t.Helper()
	for _, n := range nots {
		if strings.Contains(out, n) {
			t.Errorf("screen must not contain %q:\n%s", n, out)
		}
	}
}

// Grid (Phase 1, 1.1).

func TestFreshModelRendersLoading(t *testing.T) {
	m := New(envs, Deps{Client: fixture(), Now: func() time.Time { return now }})
	out := ansi.Strip(m.render())
	mustContain(t, out, "loading…", m.spinner.View()+" dev", "prod *")
}

func TestBuildRowsFlagsGaps(t *testing.T) {
	h := loaded(t, fixture())
	got := map[string]bool{}
	var order []string
	for _, r := range h.m.rows {
		got[r.name] = r.flagged
		order = append(order, r.name)
	}
	if strings.Join(order, ",") != "api-key,bot-secret,config-env,sftp-host-key" {
		t.Errorf("rows not sorted by name: %v", order)
	}
	want := map[string]bool{"api-key": false, "config-env": false, "sftp-host-key": true, "bot-secret": true}
	for name, flagged := range want {
		if got[name] != flagged {
			t.Errorf("%s flagged = %v, want %v", name, got[name], flagged)
		}
	}
}

func TestScreenShowsCellsTitleAndStatus(t *testing.T) {
	out := loaded(t, fixture()).text()
	mustContain(t, out, "missing", "disabled", "4 secrets · 2 with gaps", "dev · p-dev", "1/4", "prod *")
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
	h := loaded(t, f)
	out := h.text()
	mustContain(t, out, "prod * ✗ denied")
	if !regexp.MustCompile(`v4\s+12d`).MatchString(out) {
		t.Errorf("other columns did not render:\n%s", out)
	}
	h.press(keys("ll")...)
	mustContain(t, h.text(), "✗ prod (p-prd):", "secretmanager.secrets.list denied")
	for _, r := range h.m.rows {
		if r.name == "sftp-host-key" && r.flagged {
			t.Errorf("unknown cells must not flag a row")
		}
	}
}

func TestPerSecretErrorShowsInCellAndStatus(t *testing.T) {
	f := fixture()
	f.FailSecret("p-dev", "api-key", status.Error(codes.PermissionDenied, "no access"))
	mustContain(t, loaded(t, f).text(), "✗ denied", "✗ api-key in dev:", "no access")
}

func TestStaleLoadIgnoredAfterRefresh(t *testing.T) {
	h := loaded(t, fixture())
	old := h.m.load(0, h.m.gen)
	h.press(keys("r")...)
	if !update(h.m, old()).states[0].loading {
		t.Fatal("result from before the refresh was applied")
	}
}

func TestFilterAndCursor(t *testing.T) {
	h := loaded(t, fixture())
	h.press(keys("/Key")...).press(enter) // case-insensitive
	rows := h.m.visibleRows()
	if len(rows) != 2 || rows[0].name != "api-key" || rows[1].name != "sftp-host-key" {
		t.Fatalf("filter rows = %v", rows)
	}
	mustContain(t, h.text(), "filter: Key")
	h.press(down, down, right)
	if h.m.cursorRow != 1 || h.m.cursorCol != 1 {
		t.Errorf("cursor = %d,%d, want clamped to 1,1", h.m.cursorRow, h.m.cursorCol)
	}
	h.press(esc)
	if len(h.m.visibleRows()) != 4 {
		t.Errorf("esc did not clear the filter")
	}
}

func TestGapsOnly(t *testing.T) {
	h := loaded(t, fixture()).press(keys("!")...)
	if n := len(h.m.visibleRows()); n != 2 {
		t.Fatalf("gaps only shows %d rows, want 2", n)
	}
	mustContain(t, h.text(), "gaps only", "1/2")
	h.press(esc)
	if h.m.gapsOnly {
		t.Error("esc did not turn off gaps only")
	}
}

func TestHelpToggle(t *testing.T) {
	h := loaded(t, fixture()).press(keys("?")...)
	mustContain(t, h.text(), "page down", "* protected", "diff keys")
	h.press(esc)
	if h.m.help.ShowAll || strings.Contains(h.text(), "page down") {
		t.Error("esc did not close help")
	}
}

func TestNarrowTerminalScrollsColumnsAndKeepsName(t *testing.T) {
	h := loaded(t, fixture())
	h.m = update(h.m, tea.WindowSizeMsg{Width: 50, Height: 20})
	if fit := h.m.layout().fit; fit != 1 {
		t.Fatalf("fit = %d, want 1 at width 50", fit)
	}
	out := h.text()
	mustContain(t, out, "NAME", "dev", "›")
	mustNotContain(t, out, "staging")
	h.press(keys("ll")...)
	out = h.text()
	mustContain(t, out, "NAME", "‹", "prod")
	mustNotContain(t, out, "›")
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
	h := loaded(t, fixture())
	if h.m.styles.selected.GetReverse() {
		t.Fatal("colour terminals should use a background, not reverse")
	}
	h.m = update(h.m, tea.ColorProfileMsg{Profile: colorprofile.Ascii})
	if !h.m.styles.selected.GetReverse() {
		t.Error("no-colour terminals must use reverse video for the selection")
	}
}

// Actions (Phase 2).

func TestActionsOnlyWhereTheyApply(t *testing.T) {
	h := loaded(t, fixture()).to("sftp-host-key", 2) // prod: missing
	out := h.text()
	mustNotContain(t, out, "v reveal", "c copy", "enter versions")
	mustContain(t, out, "= compare", "d diff keys") // the row has two readable cells
	h.press(keys("v")...).press(enter)
	if h.m.screen != screenGrid {
		t.Fatal("an action opened on a missing cell")
	}
	h.to("bot-secret", 2) // prod: nothing enabled, but versions exist
	mustContain(t, h.text(), "enter versions")
	mustNotContain(t, h.text(), "v reveal")
}

func TestRevealMaskedUntilAskedAndZeroedOnClose(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 1).act(keys("v")[0])
	if h.m.screen != screenReveal {
		t.Fatal("reveal did not open")
	}
	out := h.text()
	mustContain(t, out, "gsm-tui › api-key › staging v4", "••••••••", "press v to show")
	mustNotContain(t, out, "val-staging")

	held := h.m.reveal.value
	h.press(keys("v")...)
	mustContain(t, h.text(), "val-staging")
	h.press(down) // scrolling keeps it open
	if h.m.screen != screenReveal {
		t.Fatal("scrolling closed the reveal")
	}

	h.press(keys("x")...) // any other key
	if h.m.screen != screenGrid || h.m.reveal != nil {
		t.Fatal("reveal still open")
	}
	if strings.Trim(string(held), "\x00") != "" {
		t.Errorf("value not zeroed on close: %q", held)
	}
	mustNotContain(t, h.text(), "val-staging")
}

func TestRevealResultAfterLeavingIsZeroed(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0)
	next, cmd := h.m.Update(keys("v")[0])
	h.m = next.(Model)
	late := cmd().(tea.BatchMsg)[0]().(revealMsg)
	h.press(esc)
	h.m = update(h.m, late)
	if strings.Trim(string(late.value), "\x00") != "" {
		t.Errorf("late value not zeroed: %q", late.value)
	}
	if h.m.screen != screenGrid {
		t.Error("late result reopened the reveal")
	}
}

func TestRevealNeutralisesEscapesAndHidesBinary(t *testing.T) {
	f := fixture()
	f.Put("p-dev", "api-key", gsm.FakeVersion{State: gsm.StateEnabled, Created: now, Payload: []byte("a\x1b[2Jb")})
	f.Put("p-stg", "api-key", gsm.FakeVersion{State: gsm.StateEnabled, Created: now, Payload: []byte{0xff, 0x00, 0xfe}})
	h := loaded(t, f).to("api-key", 0).act(keys("v")[0]).press(keys("v")...)
	if strings.Contains(h.m.render(), "\x1b[2J") {
		t.Error("escape sequence from the value reached the terminal")
	}
	mustContain(t, h.text(), "a\uFFFD[2Jb")

	h.press(esc).to("api-key", 1).act(keys("v")[0]).press(keys("v")...)
	mustContain(t, h.text(), "binary value, 3 bytes, not displayed")
}

func TestVersions(t *testing.T) {
	h := loaded(t, fixture()).to("bot-secret", 0).act(enter)
	out := h.text()
	mustContain(t, out, "gsm-tui › bot-secret › dev › versions", "dev · p-dev · 7 versions")
	if !regexp.MustCompile(`v7\s+enabled .*latest`).MatchString(out) || !regexp.MustCompile(`v6\s+disabled`).MatchString(out) {
		t.Errorf("versions not listed:\n%s", out)
	}
	h.press(down, down)
	if h.m.versions.cursor != 2 {
		t.Errorf("cursor = %d, want 2", h.m.versions.cursor)
	}
	h.press(esc)
	if h.m.screen != screenGrid {
		t.Error("esc did not return to the grid")
	}
}

func TestCompareValues(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0).act(keys("=")[0])
	out := h.text()
	if !regexp.MustCompile(`dev, prod\s+value A`).MatchString(out) || !regexp.MustCompile(`staging\s+value B`).MatchString(out) {
		t.Errorf("groups wrong:\n%s", out)
	}
	mustContain(t, out, "2 different values across 3 environments", "never shown")
	mustNotContain(t, out, "val-shared", "val-staging")

	h.press(esc).to("sftp-host-key", 0).act(keys("=")[0])
	mustContain(t, h.text(), "all 2 compared environments hold the same value", "prod", "missing, not compared")
}

func TestDiffKeys(t *testing.T) {
	h := loaded(t, fixture()).to("config-env", 0).act(keys("d")[0])
	out := h.text()
	if !regexp.MustCompile(`●\s+B\s+✓\s+missing\s+✓`).MatchString(out) {
		t.Errorf("missing key not flagged:\n%s", out)
	}
	mustContain(t, out, "2 keys · 1 missing somewhere")
	mustNotContain(t, out, "=1", "=2")

	h.press(esc).to("api-key", 0).act(keys("d")[0]) // plain values
	mustContain(t, h.text(), "no keys to compare", "dev: not JSON or dotenv")
}

func TestCopyCountsDownAndClears(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 1).act(keys("c")[0])
	if string(h.clip.board) != "val-staging" {
		t.Fatalf("clipboard = %q", h.clip.board)
	}
	mustContain(t, h.text(), "✓ copied api-key (staging v4) · clipboard clears in 30s")

	h.clock.t = now.Add(12 * time.Second)
	h.m = update(h.m, copyTickMsg{})
	mustContain(t, h.text(), "clears in 18s")

	h.clock.t = now.Add(31 * time.Second)
	next, cmd := h.m.Update(copyTickMsg{})
	h.m = update(next.(Model), cmd())
	if h.clip.board != nil || h.m.copied != nil {
		t.Fatalf("not cleared: board %q", h.clip.board)
	}
	mustContain(t, h.text(), "✓ clipboard cleared")
}

func TestClearCopiedOnExit(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0).act(keys("c")[0])
	if err := h.m.ClearCopied(); err != nil {
		t.Fatal(err)
	}
	if len(h.clip.clearIfs) != 1 || h.clip.clearIfs[0] != sha256.Sum256([]byte("val-shared")) || h.clip.board != nil {
		t.Errorf("exit did not clear our copy: %v, board %q", h.clip.clearIfs, h.clip.board)
	}
}

func TestCopyWithoutClipboard(t *testing.T) {
	h := loaded(t, fixture())
	h.m.deps.Clipboard, h.m.deps.ClipboardErr = nil, errors.New("no clipboard tool found")
	h.to("api-key", 0).press(keys("c")...)
	mustContain(t, h.text(), "✗ copy unavailable: no clipboard tool found")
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
