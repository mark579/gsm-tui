package ui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mark579/gsm-tui/internal/editor"
	"github.com/mark579/gsm-tui/internal/gsm"
	"github.com/mark579/gsm-tui/internal/values"
)

// Writes (Phase 3). Every write goes through the review screen. Add version
// edits the value in $EDITOR; the edited value is the one other value the
// model holds, from the end of editing until the write or cancel, and it is
// zeroed then. Promote and Roll back read and write inside one command.

type writeAction int

const (
	actAdd writeAction = iota
	actPromote
	actRollback
	actDisable
)

// editState is an Add version in progress: the editor is open on session's
// temp file. Only the hash of the starting value is kept.
type editState struct {
	seq     int
	env     int
	secret  string
	session *editor.Session
	sum     [sha256.Size]byte
}

// pickTarget is one environment Promote could write to.
type pickTarget struct {
	env    int
	create bool   // secret missing there: create it first
	note   string // why it can't be a target; empty when it can
}

type pickState struct {
	secret  string
	src     int
	version int // source version
	targets []pickTarget
	cursor  int
}

type reviewState struct {
	seq    int
	action writeAction
	from   screen // where cancel and success return to
	secret string
	env    int
	create bool // Promote to a missing secret

	payload []byte // Add version only; zeroed on close
	trimmed bool

	src, srcVersion int // Promote
	version         int // Roll back, Disable
	latest          bool
	warn            string

	name    textinput.Model // typed secret name, protected environments only
	confirm bool            // focus is on Confirm (it starts on Cancel)
	busy    bool
	err     error
}

type (
	editValueMsg struct {
		seq   int
		value []byte
		err   error
	}
	editResultMsg struct {
		seq     int
		payload []byte
		err     error
	}
	writeDoneMsg struct {
		seq     int
		version gsm.Version
		created bool // CreateSecret succeeded, even if AddVersion failed
		err     error
	}
)

var (
	pickHint   = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "review"))
	focusHint  = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch"))
	selectHint = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select"))
	cancelHint = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
)

func (m Model) protected(env int) bool { return m.envs[env].Protected }

// Add version.

// startEdit reads the selected cell's current value to prefill the editor.
func (m Model) startEdit() (tea.Model, tea.Cmd) {
	if err := editor.Available(m.deps.EditDir); err != nil {
		return m.setFlash("add version unavailable: "+err.Error(), true)
	}
	r, c, _ := m.selected()
	m.seq++
	m.edit = &editState{seq: m.seq, env: m.cursorCol, secret: r.name}
	if c.kind != cellPresent { // nothing enabled: start empty
		return m.editValue(editValueMsg{seq: m.seq})
	}
	client, project, seq, name, version := m.deps.Client, m.envs[m.cursorCol].Project, m.seq, r.name, c.version.Number
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		v, err := client.Access(ctx, project, name, version)
		return editValueMsg{seq: seq, value: v, err: err}
	}
}

// editValue writes the starting value to the temp file and hands the terminal
// to the editor. The temp file is created here rather than in a command so
// that the model always knows about it: a file created by a command whose
// result never arrives (the user quit) could not be removed. It is one small
// write to a memory-backed filesystem.
func (m Model) editValue(msg editValueMsg) (tea.Model, tea.Cmd) {
	defer values.Zero(msg.value)
	if m.edit == nil || msg.seq != m.edit.seq {
		return m, nil
	}
	if msg.err != nil {
		m.edit = nil
		return m.setFlash("add version: read current value: "+errCode(msg.err), true)
	}
	s, err := editor.Prepare(m.deps.EditDir, msg.value)
	if err != nil {
		m.edit = nil
		return m.setFlash("add version: "+err.Error(), true)
	}
	m.edit.session, m.edit.sum = s, sha256.Sum256(msg.value)
	return m, tea.ExecProcess(s.Command(m.deps.Getenv), finishEdit(msg.seq, s))
}

// finishEdit is called as soon as the editor exits, so the temp file is
// removed even if the program is quitting.
func finishEdit(seq int, s *editor.Session) func(error) tea.Msg {
	return func(err error) tea.Msg {
		b, ferr := s.Finish()
		if err != nil {
			values.Zero(b)
			return editResultMsg{seq: seq, err: fmt.Errorf("editor: %w", err)}
		}
		if ferr != nil {
			return editResultMsg{seq: seq, err: ferr}
		}
		return editResultMsg{seq: seq, payload: b}
	}
}

// editResult opens the review for an edited value, unless there is nothing
// to save.
func (m Model) editResult(msg editResultMsg) (tea.Model, tea.Cmd) {
	st := m.edit
	if st == nil || msg.seq != st.seq {
		values.Zero(msg.payload)
		return m, nil
	}
	m.edit = nil
	payload, trimmed := editor.TrimNewline(msg.payload)
	switch {
	case msg.err != nil:
		return m.setFlash("add version: "+msg.err.Error(), true)
	case len(payload) == 0:
		values.Zero(msg.payload)
		return m.setFlash("nothing saved: the value is empty", false)
	case sha256.Sum256(msg.payload) == st.sum || (trimmed && sha256.Sum256(payload) == st.sum):
		values.Zero(msg.payload)
		return m.setFlash("nothing saved: the value is unchanged", false)
	}
	return m.openReview(reviewState{
		action: actAdd, from: screenGrid, secret: st.secret, env: st.env,
		payload: payload, trimmed: trimmed,
	})
}

// Promote.

func (m Model) openPick() (tea.Model, tea.Cmd) {
	r, c, _ := m.selected()
	st := &pickState{secret: r.name, src: m.cursorCol, version: c.version.Number, cursor: -1}
	for i, tc := range r.cells {
		if i == m.cursorCol {
			continue
		}
		t := pickTarget{env: i}
		switch tc.kind {
		case cellMissing:
			t.create = true
		case cellUnknown:
			t.note = "not loaded"
		case cellError:
			t.note = "error: " + errCode(tc.err)
		case cellPresent, cellNoEnabled:
		}
		if t.note == "" && st.cursor < 0 {
			st.cursor = len(st.targets)
		}
		st.targets = append(st.targets, t)
	}
	st.cursor = max(0, st.cursor)
	m.pick = st
	m.screen = screenPick
	m.help.ShowAll = false
	return m, nil
}

func (m Model) updatePick(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k, st := m.keys, m.pick
	switch {
	case key.Matches(msg, k.Back):
		return m.closeDetail(), nil
	case key.Matches(msg, k.Quit):
		return m.closeDetail(), tea.Quit
	case key.Matches(msg, k.Up):
		st.cursor = max(0, st.cursor-1)
	case key.Matches(msg, k.Down):
		st.cursor = min(len(st.targets)-1, st.cursor+1)
	case key.Matches(msg, pickHint):
		t := st.targets[st.cursor]
		if t.note != "" {
			return m.setFlash(fmt.Sprintf("cannot promote to %s: %s", m.envs[t.env].Name, t.note), true)
		}
		return m.openReview(reviewState{
			action: actPromote, from: screenGrid, secret: st.secret, env: t.env, create: t.create,
			src: st.src, srcVersion: st.version,
		})
	}
	return m, nil
}

// Roll back and Disable, from the Versions screen.

// versionActions reports what the selected version allows. Roll back needs
// an enabled version (disabled ones cannot be read) that is not latest.
func (m Model) versionActions() (rollback, disable bool) {
	st := m.versions
	if m.deps.ReadOnly || st == nil || st.loading || st.err != nil || len(st.versions) == 0 {
		return false, false
	}
	v := st.versions[st.cursor]
	if v.State != gsm.StateEnabled {
		return false, false
	}
	// ListVersions is newest first. The latest alias includes disabled versions.
	return st.cursor != 0, true
}

func (m Model) openVersionWrite(a writeAction) (tea.Model, tea.Cmd) {
	st := m.versions
	v := st.versions[st.cursor]
	rs := reviewState{action: a, from: screenVersions, secret: st.secret, env: st.env, version: v.Number}
	if a == actDisable {
		enabled := 0
		for _, x := range st.versions {
			if x.State == gsm.StateEnabled {
				enabled++
			}
		}
		rs.latest = st.cursor == 0
		if rs.latest {
			rs.warn = `Reads of "latest" will fail. There is no fallback.`
		}
		if enabled == 1 {
			rs.warn = strings.TrimSpace("This is the only enabled version. " + rs.warn)
		}
	}
	return m.openReview(rs)
}

// Review.

func (m Model) openReview(rs reviewState) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if m.protected(rs.env) {
		rs.name = textinput.New()
		rs.name.Prompt = ""
		rs.name.Placeholder = rs.secret
		rs.name.CharLimit = 255
		cmd = rs.name.Focus()
	}
	m.seq++
	rs.seq = m.seq
	m.review = &rs
	m.screen = screenReview
	m.help.ShowAll = false
	return m, cmd
}

// canConfirm: protected environments need the secret name typed exactly.
func (st *reviewState) canConfirm(protected bool) bool {
	return !protected || st.name.Value() == st.secret
}

func (m Model) updateReview(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	st := m.review
	if st.busy {
		return m, nil // the write is in flight; ctrl+c is handled earlier
	}
	if msg.String() == "esc" {
		return m.closeReview(), nil
	}
	if _, _, fits := m.reviewLayout(); !fits {
		return m, nil
	}
	prot := m.protected(st.env)
	switch s := msg.String(); {
	case s == "tab" || s == "shift+tab":
		st.confirm = !st.confirm
		return m, nil
	case !prot && (s == "left" || s == "right" || s == "h" || s == "l"):
		st.confirm = !st.confirm
		return m, nil
	case s == "enter":
		if !st.confirm {
			return m.closeReview(), nil
		}
		if !st.canConfirm(prot) {
			return m, nil
		}
		st.busy, st.err = true, nil
		return m, tea.Batch(m.writeCmd(), m.spinner.Tick)
	}
	if !prot {
		return m, nil
	}
	var cmd tea.Cmd
	st.name, cmd = st.name.Update(msg)
	return m, cmd
}

// closeReview zeroes any held value and returns to where the review came
// from.
func (m Model) closeReview() Model {
	st := m.review
	values.Zero(st.payload)
	m.review = nil
	if st.from == screenVersions && m.versions != nil {
		m.screen = screenVersions
		return m
	}
	return m.closeDetail()
}

// writeCmd performs the reviewed write. It works on its own copy of any held
// value and zeroes it, so closing the model mid-write cannot race it.
func (m Model) writeCmd() tea.Cmd {
	st := m.review
	client, seq, name := m.deps.Client, st.seq, st.secret
	project := m.envs[st.env].Project
	switch st.action {
	case actAdd:
		v := append([]byte(nil), st.payload...)
		return func() tea.Msg {
			defer values.Zero(v)
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			defer cancel()
			ver, err := client.AddVersion(ctx, project, name, v)
			return writeDoneMsg{seq: seq, version: ver, err: err}
		}
	case actPromote:
		srcProject, srcVersion, create := m.envs[st.src].Project, st.srcVersion, st.create
		return func() tea.Msg {
			ver, created, err := copyVersion(client, srcProject, project, name, srcVersion, create)
			return writeDoneMsg{seq: seq, version: ver, created: created, err: err}
		}
	case actRollback:
		version := st.version
		return func() tea.Msg {
			ver, _, err := copyVersion(client, project, project, name, version, false)
			return writeDoneMsg{seq: seq, version: ver, err: err}
		}
	default: // actDisable
		version := st.version
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			defer cancel()
			return writeDoneMsg{seq: seq, err: client.DisableVersion(ctx, project, name, version)}
		}
	}
}

// copyVersion adds src's version of secret as a new version in dst, creating
// the secret first when asked. The value never leaves this function.
func copyVersion(client gsm.Client, src, dst, secret string, version int, create bool) (gsm.Version, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	v, err := client.Access(ctx, src, secret, version)
	if err != nil {
		return gsm.Version{}, false, fmt.Errorf("read v%d: %w", version, err)
	}
	defer values.Zero(v)
	if create {
		if err := client.CreateSecret(ctx, dst, secret); err != nil {
			return gsm.Version{}, false, fmt.Errorf("create secret: %w", err)
		}
	}
	ver, err := client.AddVersion(ctx, dst, secret, v)
	return ver, create, err
}

// writeDone reports the result, reloads the affected column, and returns to
// where the review came from. A changed destination invalidates the review.
func (m Model) writeDone(msg writeDoneMsg) (tea.Model, tea.Cmd) {
	st := m.review
	if m.screen != screenReview || st == nil || msg.seq != st.seq {
		return m, nil
	}
	if msg.err != nil {
		if st.create && (msg.created || status.Code(msg.err) == codes.AlreadyExists) {
			env := m.envs[st.env].Name
			text := fmt.Sprintf("Secret already exists in %s. Review promotion again.", env)
			if msg.created {
				text = fmt.Sprintf("Secret created, adding v1 failed (%s). Review again: %s in %s", errCode(msg.err), st.secret, env)
			}
			m = m.closeReview()
			reload := m.reloadEnv(st.env)
			next, flash := m.setFlash(text, true)
			return next, tea.Batch(reload, flash)
		}
		st.busy, st.err = false, msg.err
		return m, nil
	}
	text := m.writeSummary(st, msg.version)
	env, from := st.env, st.from
	m = m.closeReview()
	cmds := []tea.Cmd{m.reloadEnv(env)}
	if from == screenVersions && m.screen == screenVersions {
		var cmd tea.Cmd
		m, cmd = m.loadVersions(m.versions.env, m.versions.secret)
		cmds = append(cmds, cmd)
	}
	next, flashCmd := m.setFlash(text, false)
	return next, tea.Batch(append(cmds, flashCmd)...)
}

func (m Model) writeSummary(st *reviewState, v gsm.Version) string {
	env := m.envs[st.env].Name
	switch st.action {
	case actAdd:
		return fmt.Sprintf("added %s v%d in %s", st.secret, v.Number, env)
	case actPromote:
		from := fmt.Sprintf("%s v%d", m.envs[st.src].Name, st.srcVersion)
		if st.create {
			return fmt.Sprintf("created %s in %s as v%d from %s", st.secret, env, v.Number, from)
		}
		return fmt.Sprintf("promoted %s %s → %s v%d", st.secret, from, env, v.Number)
	case actRollback:
		return fmt.Sprintf("rolled back %s in %s: v%d is now v%d", st.secret, env, st.version, v.Number)
	default:
		text := fmt.Sprintf("disabled %s v%d in %s", st.secret, st.version, env)
		if st.latest {
			text += "; reads of latest now fail"
		}
		return text
	}
}

// reloadEnv lists one environment again, after a write to it.
func (m *Model) reloadEnv(idx int) tea.Cmd {
	m.states[idx] = envState{loading: true}
	m.rows = buildRows(m.states)
	m.clamp()
	return tea.Batch(m.load(idx, m.gen), m.spinner.Tick)
}

// Rendering.

func (m Model) pickBody() ([]string, string) {
	st := m.pick
	nameW := 0
	for _, t := range st.targets {
		nameW = max(nameW, len(m.envs[t.env].Name)+2)
	}
	body := []string{"   Promote to:", ""}
	for i, t := range st.targets {
		name := m.envs[t.env].Name
		if m.protected(t.env) {
			name += " *"
		}
		var effect string
		switch {
		case t.note != "":
			effect = t.note
		case t.create:
			effect = "missing · create the secret, then add v1"
		default:
			effect = "add a new version"
		}
		line := pad(name, nameW) + "   " + effect
		switch {
		case i == st.cursor:
			line = m.styles.selected.Render(line)
		case t.note != "":
			line = m.styles.dim.Render(line)
		}
		body = append(body, "   "+line)
	}
	src := m.envs[st.src]
	return body, fmt.Sprintf("source %s v%d · %s", src.Name, st.version, src.Project)
}

func (m Model) reviewBody() ([]string, string) {
	st := m.review
	env := m.envs[st.env]
	prot := m.protected(st.env)

	var title, effect string
	switch st.action {
	case actAdd:
		title, effect = "Add version", "add a new version"
	case actPromote:
		title, effect = "Promote", "add a new version"
		if st.create {
			effect = "create the secret, then add v1"
		}
	case actRollback:
		title, effect = "Roll back", fmt.Sprintf("add a copy of v%d as the new latest", st.version)
	case actDisable:
		title, effect = "Disable version", fmt.Sprintf("disable v%d", st.version)
	}
	envText := env.Name
	if prot {
		envText += m.styles.protected.Render(" * protected")
	}
	field := func(k, v string) string { return "   " + m.styles.dim.Render(pad(k, 13)) + v }
	body := []string{
		"   " + m.styles.bold.Render(title),
		"",
		field("secret", st.secret),
		field("environment", envText),
		field("project", env.Project),
		field("action", effect),
	}
	switch st.action {
	case actAdd:
		val := fmt.Sprintf("%d bytes", len(st.payload))
		if st.trimmed {
			val += ", one trailing newline removed"
		}
		body = append(body, field("value", val))
	case actPromote:
		src := m.envs[st.src]
		body = append(body, field("from", fmt.Sprintf("%s v%d (%s)", src.Name, st.srcVersion, src.Project)))
	case actRollback, actDisable:
	}
	if st.warn != "" {
		body = append(body, "", "   "+m.styles.disabled.Render("⚠ "+st.warn))
	}
	if prot {
		body = append(body, "", "   Type the secret name to confirm: "+st.name.View())
	}

	cancel, confirm := "[ Cancel ]", "[ Confirm ]"
	can := st.canConfirm(prot)
	switch {
	case !st.confirm:
		cancel = m.styles.selected.Render(cancel)
		if !can {
			confirm = m.styles.dim.Render(confirm)
		}
	case can:
		confirm = m.styles.selected.Render(confirm)
	default: // focused but disabled: the status line says why
		confirm = m.styles.dim.Underline(true).Render(confirm)
	}
	body = append(body, "", "   "+cancel+"  "+confirm)

	var status string
	switch {
	case st.busy:
		status = m.spinner.View() + " writing…"
	case st.err != nil:
		status = m.styles.err.Render("✗ write failed: " + errCode(st.err))
	case prot && !st.canConfirm(prot):
		status = "protected environment: type the secret name to enable Confirm"
	default:
		status = strings.ToLower(title) + " · nothing is written until you confirm"
	}
	return body, status
}
