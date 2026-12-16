package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mark579/gsm-tui/internal/gsm"
)

// Writes (Phase 3).

var tab = tea.KeyPressMsg{Code: tea.KeyTab}

// writable loads the fixture with editor temp files in a test directory and
// new versions stamped with the test clock.
func writable(t *testing.T) (*harness, *gsm.Fake) {
	t.Helper()
	f := fixture()
	f.Now = func() time.Time { return now }
	h := loaded(t, f)
	h.m.deps.EditDir = t.TempDir()
	return h, f
}

func access(t *testing.T, f *gsm.Fake, project, secret string, version int) string {
	t.Helper()
	v, err := f.Access(context.Background(), project, secret, version)
	if err != nil {
		t.Fatalf("access %s v%d in %s: %v", secret, version, project, err)
	}
	return string(v)
}

// edit presses a on the selected cell, checks the temp file starts with want,
// replaces its contents with typed (as the user's editor would) and reports
// the editor exiting with editorErr.
func (h *harness) edit(t *testing.T, want, typed string, editorErr error) *harness {
	t.Helper()
	h.act(keys("a")[0])
	st := h.m.edit
	if st == nil || st.session == nil {
		t.Fatalf("editor not started; screen:\n%s", h.text())
	}
	path := st.session.Path()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("temp file starts as %q, want %q", got, want)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("temp file mode = %v, want 0600", info.Mode().Perm())
	}
	if err := os.WriteFile(path, []byte(typed), 0o600); err != nil {
		t.Fatal(err)
	}
	h.m = update(h.m, finishEdit(st.seq, st.session)(editorErr))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file left behind after the editor exited: %v", err)
	}
	return h
}

func TestReadOnlyDisablesWrites(t *testing.T) {
	h, _ := writable(t)
	h.m.deps.ReadOnly = true
	h.to("api-key", 0)
	out := h.text()
	mustContain(t, out, "read-only")
	mustNotContain(t, out, "a add version", "p promote")
	if h.press(keys("a")...); h.m.edit != nil {
		t.Error("a started an edit in read-only mode")
	}
	if h.press(keys("p")...); h.m.screen != screenGrid {
		t.Error("p opened promote in read-only mode")
	}
	h.act(enter).press(down) // versions, on a non-latest enabled-or-not version
	mustNotContain(t, h.text(), "b roll back", "x disable")
	if h.press(keys("x")...); h.m.screen != screenVersions {
		t.Error("x opened a review in read-only mode")
	}
}

func TestAddVersion(t *testing.T) {
	h, f := writable(t)
	h.to("api-key", 0).edit(t, "val-shared", "val-new\n", nil)
	if h.m.screen != screenReview {
		t.Fatalf("no review:\n%s", h.text())
	}
	out := h.text()
	mustContain(t, out, "gsm-tui › api-key › dev › review", "Add version", "p-dev",
		"7 bytes, one trailing newline removed", "[ Cancel ]", "[ Confirm ]")
	mustNotContain(t, out, "val-new", "Type the secret name")

	// Focus starts on Cancel.
	held := h.m.review.payload
	h.press(enter)
	if h.m.screen != screenGrid {
		t.Fatal("enter on Cancel did not cancel")
	}
	if strings.Trim(string(held), "\x00") != "" {
		t.Errorf("payload not zeroed on cancel: %q", held)
	}
	if _, err := f.Access(context.Background(), "p-dev", "api-key", 5); err == nil {
		t.Fatal("cancel wrote a version")
	}

	h.edit(t, "val-shared", "val-new\n", nil).press(tab).act(enter)
	if got := access(t, f, "p-dev", "api-key", 5); got != "val-new" {
		t.Errorf("v5 = %q, want the edited value without its newline", got)
	}
	if h.m.screen != screenGrid || h.m.review != nil {
		t.Error("did not return to the grid after the write")
	}
	if !h.m.states[0].loading {
		t.Error("the written column did not reload")
	}
	mustContain(t, h.text(), "✓ added api-key v5 in dev")
}

func TestAddVersionSavesNothingWhenUnchangedOrEmpty(t *testing.T) {
	tests := []struct{ name, typed, want string }{
		{"unchanged", "val-shared\n", "nothing saved: the value is unchanged"},
		{"unchanged without newline", "val-shared", "nothing saved: the value is unchanged"},
		{"empty", "", "nothing saved: the value is empty"},
		{"only a newline", "\n", "nothing saved: the value is empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := writable(t)
			h.to("api-key", 0).edit(t, "val-shared", tc.typed, nil)
			if h.m.screen != screenGrid {
				t.Fatalf("review opened:\n%s", h.text())
			}
			mustContain(t, h.text(), tc.want)
		})
	}
}

func TestAddVersionOnSecretWithNothingEnabledStartsEmpty(t *testing.T) {
	h, _ := writable(t)
	h.to("bot-secret", 2).edit(t, "", "fresh", nil)
	mustContain(t, h.text(), "5 bytes", "Type the secret name") // prod is protected
	mustNotContain(t, h.text(), "newline removed")
}

func TestEditorFailureSavesNothing(t *testing.T) {
	h, _ := writable(t)
	h.to("api-key", 0).edit(t, "val-shared", "changed", errors.New("exit status 1"))
	if h.m.screen != screenGrid {
		t.Fatal("review opened after the editor failed")
	}
	mustContain(t, h.text(), "✗ add version: editor: exit status 1")
}

func TestAddVersionUnavailableWithoutMemDir(t *testing.T) {
	h, _ := writable(t)
	h.m.deps.EditDir = "/nonexistent-gsm-tui"
	h.to("api-key", 0).press(keys("a")...)
	if h.m.edit != nil {
		t.Fatal("edit started without a temp directory")
	}
	mustContain(t, h.text(), "add version unavailable")
}

func TestQuitBeforeEditorRunsRemovesTempFile(t *testing.T) {
	h, _ := writable(t)
	h.to("api-key", 0).act(keys("a")[0])
	path := h.m.edit.session.Path()
	h.press(keys("q")...) // ignored while the editor is pending
	if err := h.m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file left behind: %v", err)
	}
}

func TestProtectedWriteNeedsTypedName(t *testing.T) {
	h, f := writable(t)
	h.to("api-key", 2).edit(t, "val-shared", "val-prod", nil).press(tab)
	mustContain(t, h.text(), "Type the secret name to confirm", "prod * protected", "type the secret name to enable Confirm")

	if _, cmd := h.m.Update(enter); cmd != nil {
		t.Fatal("Confirm worked without the secret name")
	}
	h.press(keys("api-ke")...).press(enter)
	if h.m.review.busy {
		t.Fatal("Confirm worked with a partial name")
	}
	h.press(keys("y")...).act(enter)
	if got := access(t, f, "p-prd", "api-key", 5); got != "val-prod" {
		t.Errorf("prod v5 = %q", got)
	}
	mustContain(t, h.text(), "✓ added api-key v5 in prod")
}

func TestPromoteCreatesMissingSecret(t *testing.T) {
	h, f := writable(t)
	h.to("sftp-host-key", 0).press(keys("p")...)
	out := h.text()
	mustContain(t, out, "promote from dev v1", "staging", "add a new version", "prod *", "create the secret, then add v1")
	if h.m.pick.targets[h.m.pick.cursor].env != 1 {
		t.Errorf("cursor not on the first target")
	}

	h.press(down, enter)
	mustContain(t, h.text(), "Promote", "from", "dev v1 (p-dev)", "create the secret, then add v1")
	h.press(keys("sftp-host-key")...).press(tab).act(enter)
	if got := access(t, f, "p-prd", "sftp-host-key", 1); got != "k1" {
		t.Errorf("prod v1 = %q, want dev's value", got)
	}
	mustContain(t, h.text(), "✓ created sftp-host-key in prod as v1 from dev v1")
}

func TestPromoteAddsVersion(t *testing.T) {
	h, f := writable(t)
	h.to("api-key", 1).press(keys("p")...).press(enter).press(tab).act(enter) // staging → dev
	if got := access(t, f, "p-dev", "api-key", 5); got != "val-staging" {
		t.Errorf("dev v5 = %q", got)
	}
	mustContain(t, h.text(), "✓ promoted api-key staging v4 → dev v5")
}

func TestPromoteRefusesUnloadedTarget(t *testing.T) {
	f := fixture()
	f.FailProject("p-prd", status.Error(codes.PermissionDenied, "denied"))
	h := loaded(t, f)
	h.to("api-key", 0).press(keys("p")...).press(down)
	mustContain(t, h.text(), "not loaded")
	h.press(enter)
	if h.m.screen != screenPick {
		t.Fatal("review opened for a column that did not load")
	}
	mustContain(t, h.text(), "cannot promote to prod: not loaded")
}

func TestRollBack(t *testing.T) {
	h, f := writable(t)
	f.Put("p-dev", "multi",
		gsm.FakeVersion{State: gsm.StateEnabled, Created: now, Payload: []byte("m1")},
		gsm.FakeVersion{State: gsm.StateEnabled, Created: now, Payload: []byte("m2")})
	h.act(keys("r")[0]) // reload dev so the new secret shows
	for i := range envs {
		h.m = update(h.m, h.m.load(i, h.m.gen)())
	}
	h.to("multi", 0).act(enter)
	mustContain(t, h.text(), "x disable")
	mustNotContain(t, h.text(), "b roll back") // v2 is already latest

	h.press(down)
	mustContain(t, h.text(), "b roll back")
	h.press(keys("b")...)
	mustContain(t, h.text(), "Roll back", "add a copy of v1 as the new latest")
	h.press(tab).act(enter)
	if got := access(t, f, "p-dev", "multi", 3); got != "m1" {
		t.Errorf("v3 = %q, want a copy of v1", got)
	}
	if h.m.screen != screenVersions || !h.m.versions.loading {
		t.Error("did not return to a reloading versions screen")
	}
	mustContain(t, h.text(), "✓ rolled back multi in dev: v1 is now v3")
}

func TestDisableLastEnabledVersionWarns(t *testing.T) {
	h, f := writable(t)
	h.to("api-key", 0).act(enter).press(keys("x")...)
	mustContain(t, h.text(), "Disable version", "disable v4", `Reads of "latest" will fail`)
	h.press(esc)
	if h.m.screen != screenVersions {
		t.Fatal("esc did not return to the versions screen")
	}
	h.press(keys("x")...).press(tab).act(enter)
	if _, err := f.Access(context.Background(), "p-dev", "api-key", 4); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("v4 still readable: %v", err)
	}
	mustContain(t, h.text(), "✓ disabled api-key v4 in dev; reads of latest now fail")
}

// failingWrites is a Fake whose writes are denied.
type failingWrites struct{ *gsm.Fake }

func (failingWrites) AddVersion(context.Context, string, string, []byte) (gsm.Version, error) {
	return gsm.Version{}, status.Error(codes.PermissionDenied, "secretmanager.versions.add denied")
}

func TestWriteFailureStaysOnReview(t *testing.T) {
	f := fixture()
	h := loaded(t, failingWrites{f})
	h.m.deps.EditDir = t.TempDir()
	h.to("api-key", 0).edit(t, "val-shared", "val-new", nil).press(tab).act(enter)
	if h.m.screen != screenReview || h.m.review.busy {
		t.Fatal("left the review after a failed write")
	}
	mustContain(t, h.text(), "✗ rpc error: code = PermissionDenied desc = secretmanager.versions.add denied")
	held := h.m.review.payload
	h.press(esc)
	if strings.Trim(string(held), "\x00") != "" {
		t.Errorf("payload not zeroed: %q", held)
	}
}

func TestUnchangedEditorPreservesExistingNewline(t *testing.T) {
	for _, value := range []string{"original\n", "original\r\n"} {
		h, f := writable(t)
		f.Put("p-dev", "sftp-host-key", gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte(value)})
		h.to("sftp-host-key", 0).edit(t, value, value, nil)
		mustContain(t, h.text(), "nothing saved: the value is unchanged")
		if h.m.review != nil {
			t.Fatal("unchanged file opened a review")
		}
	}
}

func TestPromoteConcurrentCreationRequiresNewReview(t *testing.T) {
	h, f := writable(t)
	h.to("sftp-host-key", 0).press(keys("p")...).press(down, enter)
	f.Put("p-prd", "sftp-host-key", gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte("other")})
	h.press(keys("sftp-host-key")...).press(tab).act(enter)
	if h.m.screen != screenGrid || !h.m.states[2].loading || h.m.review != nil {
		t.Fatal("expected stale review to close and prod to reload")
	}
	mustContain(t, h.text(), "Secret already exists in prod")
	vs, err := f.ListVersions(t.Context(), "p-prd", "sftp-host-key")
	if err != nil || len(vs) != 1 {
		t.Fatalf("unexpected destination versions: %v, %v", vs, err)
	}
	h.m = update(h.m, h.m.load(2, h.m.gen)())
	h.to("sftp-host-key", 0).press(keys("p")...).press(down, enter)
	mustContain(t, h.text(), "add a new version")
	if h.m.review.canConfirm(true) || h.m.review.confirm {
		t.Fatal("new review retained previous confirmation")
	}
}

func TestReviewRequiresVisibleControls(t *testing.T) {
	h, _ := writable(t)
	h.to("api-key", 0).act(enter).press(keys("x")...).press(tab)
	for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 10}, {Width: 20, Height: 30}, {Width: 40, Height: 16}} {
		h.m = update(h.m, size)
		mustContain(t, h.text(), "Resize terminal")
		if _, cmd := h.m.Update(enter); cmd != nil {
			t.Fatal("hidden Confirm started a write")
		}
	}
	h.m = update(h.m, tea.WindowSizeMsg{Width: 120, Height: 30})
	mustContain(t, h.text(), "[ Confirm ]")
	if _, cmd := h.m.Update(enter); cmd == nil {
		t.Fatal("confirmation blocked after resizing")
	}
}

func TestDisableNewestAndRestoreOlderVersion(t *testing.T) {
	h, f := writable(t)
	f.Put("p-dev", "api-key",
		gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte("first")},
		gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte("second")})
	h.to("api-key", 0).act(enter).press(keys("x")...)
	mustContain(t, h.text(), `Reads of "latest" will fail`)
	mustNotContain(t, h.text(), "only enabled version")
	h.press(tab).act(enter)
	h.m = update(h.m, h.m.load(0, h.m.gen)())
	h.press(esc).to("api-key", 0).act(enter)
	mustContain(t, h.text(), "disabled")
	for line := range strings.SplitSeq(h.text(), "\n") {
		if strings.Contains(line, "disabled") {
			mustContain(t, line, "v2", "latest")
		}
	}
	h.press(down).press(keys("x")...)
	mustContain(t, h.text(), "only enabled version")
	mustNotContain(t, h.text(), "will fail")
	h.press(esc).press(keys("b")...).press(tab).act(enter)
	if got := access(t, f, "p-dev", "api-key", 3); got != "first" {
		t.Fatalf("restored %q", got)
	}
}

func TestDemoTitleOnGridAndReview(t *testing.T) {
	h, _ := writable(t)
	h.m.deps.Demo = true
	mustContain(t, h.text(), "DEMO · gsm-tui")
	h.to("api-key", 0).act(enter).press(keys("x")...)
	mustContain(t, h.text(), "DEMO · gsm-tui", "Disable version")
}

func TestPromotePartialFailureRequiresNewReview(t *testing.T) {
	f := fixture()
	h := loaded(t, failingWrites{f})
	h.to("sftp-host-key", 0).press(keys("p")...).press(down, enter)
	h.press(keys("sftp-host-key")...).press(tab).act(enter)
	if h.m.screen != screenGrid || h.m.review != nil || !h.m.states[2].loading {
		t.Fatal("expected stale review to close and prod to reload")
	}
	mustContain(t, h.text(), "Secret created, adding v1 failed (denied). Review again: sftp-host-key in prod")
	vs, err := f.ListVersions(t.Context(), "p-prd", "sftp-host-key")
	if err != nil || len(vs) != 0 {
		t.Fatalf("expected an empty secret, got %d versions, err %v", len(vs), err)
	}
	h.m = update(h.m, h.m.load(2, h.m.gen)())
	h.to("sftp-host-key", 2)
	if _, c, _ := h.m.selected(); c.kind != cellNoEnabled {
		t.Fatal("grid did not reflect the empty secret")
	}
	h.to("sftp-host-key", 0).press(keys("p")...).press(down, enter)
	mustContain(t, h.text(), "add a new version")
	if h.m.review.canConfirm(true) || h.m.review.confirm || h.m.review.create {
		t.Fatal("retry must require fresh confirmation without recreating the secret")
	}
}

func TestWriteStatusTakesPriorityOverCopy(t *testing.T) {
	h := loaded(t, failingWrites{fixture()})
	h.m.deps.EditDir = t.TempDir()
	h.to("api-key", 0).act(keys("c")[0])
	mustContain(t, h.text(), "clipboard clears")
	h.edit(t, "val-shared", "val-new", nil).press(tab)
	next, cmd := h.m.Update(enter)
	h.m = next.(Model)
	mustContain(t, h.text(), "writing…")
	h.m = update(h.m, cmd().(tea.BatchMsg)[0]())
	mustContain(t, h.text(), "PermissionDenied")
	h.m.flash = flash{text: "prior message", until: now.Add(time.Second)}
	mustContain(t, h.text(), "PermissionDenied")
	h.press(esc)
	mustContain(t, h.text(), "prior message")
}
