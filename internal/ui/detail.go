package ui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mark579/gsm-tui/internal/gsm"
	"github.com/mark579/gsm-tui/internal/values"
)

// Detail screens open from the grid with an action key and return with esc.
// Only Reveal holds a secret value in the model, and it zeroes it on close;
// Compare and Diff read values inside their commands and return only
// results.

type revealState struct {
	seq     int
	env     int
	secret  string
	version int
	loading bool
	err     error
	value   []byte
	shown   bool
	scroll  int
}

type versionsState struct {
	seq      int
	env      int
	secret   string
	loading  bool
	err      error
	versions []gsm.Version
	cursor   int
	offset   int
}

// envNote explains why an environment took no part in a comparison.
type envNote struct{ env, note string }

type compareState struct {
	seq     int
	secret  string
	loading bool
	groups  [][]string // environment names with equal values
	skipped []envNote
}

type diffEnv struct {
	name string
	keys map[string]bool
	note string // set when this environment was not parsed
}

type diffState struct {
	seq     int
	secret  string
	loading bool
	keys    []string
	envs    []diffEnv
	offset  int
}

type (
	revealMsg struct {
		seq   int
		value []byte
		err   error
	}
	versionsMsg struct {
		seq      int
		versions []gsm.Version
		err      error
	}
	compareMsg struct {
		seq     int
		groups  [][]string
		skipped []envNote
	}
	diffMsg struct {
		seq  int
		keys []string
		envs []diffEnv
	}
)

var closeHint = key.NewBinding(key.WithKeys("esc"), key.WithHelp("other keys", "close"))

func (m Model) detailLoading() bool {
	switch m.screen {
	case screenReveal:
		return m.reveal.loading
	case screenVersions:
		return m.versions.loading
	case screenCompare:
		return m.compare.loading
	case screenDiff:
		return m.diff.loading
	case screenReview:
		return m.review.busy
	default:
		return false
	}
}

// open switches to a detail screen and keeps the spinner running while it
// loads.
func (m Model) open(s screen, load tea.Cmd) (tea.Model, tea.Cmd) {
	m.screen = s
	m.help.ShowAll = false
	return m, tea.Batch(load, m.spinner.Tick)
}

func (m Model) openReveal() (tea.Model, tea.Cmd) {
	r, c, _ := m.selected()
	m.seq++
	m.reveal = &revealState{seq: m.seq, env: m.cursorCol, secret: r.name, version: c.version.Number, loading: true}
	client, project, seq := m.deps.Client, m.envs[m.cursorCol].Project, m.seq
	name, version := r.name, c.version.Number
	return m.open(screenReveal, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		v, err := client.Access(ctx, project, name, version)
		return revealMsg{seq: seq, value: v, err: err}
	})
}

func (m Model) openVersions() (tea.Model, tea.Cmd) {
	r, _, _ := m.selected()
	return m.loadVersions(m.cursorCol, r.name)
}

// loadVersions opens (or reopens, after a write) the Versions screen.
func (m Model) loadVersions(env int, name string) (Model, tea.Cmd) {
	m.seq++
	m.versions = &versionsState{seq: m.seq, env: env, secret: name, loading: true}
	client, project, seq := m.deps.Client, m.envs[env].Project, m.seq
	next, cmd := m.open(screenVersions, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		vs, err := client.ListVersions(ctx, project, name)
		return versionsMsg{seq: seq, versions: vs, err: err}
	})
	return next.(Model), cmd
}

// target is one environment's part in a row-wide action.
type target struct {
	env, project string
	version      int    // 0: not readable
	note         string // why not, when version is 0
}

func (m Model) rowTargets(r row) []target {
	out := make([]target, len(m.envs))
	for i, c := range r.cells {
		t := target{env: m.envs[i].Name, project: m.envs[i].Project}
		switch c.kind {
		case cellPresent:
			t.version = c.version.Number
		case cellMissing:
			t.note = "missing"
		case cellNoEnabled:
			t.note = "no enabled version"
		case cellError:
			t.note = "error: " + errCode(c.err)
		case cellUnknown:
			t.note = "not loaded"
		}
		out[i] = t
	}
	return out
}

// readEach reads every readable target's value and hands it to use; the value
// is zeroed after use returns. A read failure becomes the target's note.
func readEach(client gsm.Client, secret string, ts []target, use func(i int, v []byte)) []target {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	for i := range ts {
		if ts[i].version == 0 {
			continue
		}
		v, err := client.Access(ctx, ts[i].project, secret, ts[i].version)
		if err != nil {
			ts[i].version, ts[i].note = 0, "error: "+errCode(err)
			continue
		}
		use(i, v)
		values.Zero(v)
	}
	return ts
}

func (m Model) openCompare() (tea.Model, tea.Cmd) {
	r, _, _ := m.selected()
	m.seq++
	m.compare = &compareState{seq: m.seq, secret: r.name, loading: true}
	client, seq, name, ts := m.deps.Client, m.seq, r.name, m.rowTargets(r)
	return m.open(screenCompare, func() tea.Msg {
		vals := make([][]byte, len(ts))
		ts = readEach(client, name, ts, func(i int, v []byte) { vals[i] = append([]byte(nil), v...) })
		var names []string
		var compared [][]byte
		var skipped []envNote
		for i, t := range ts {
			if t.version == 0 {
				skipped = append(skipped, envNote{env: t.env, note: t.note})
				continue
			}
			names = append(names, t.env)
			compared = append(compared, vals[i])
		}
		groups := values.Group(names, compared)
		for _, v := range compared {
			values.Zero(v)
		}
		return compareMsg{seq: seq, groups: groups, skipped: skipped}
	})
}

func (m Model) openDiff() (tea.Model, tea.Cmd) {
	r, _, _ := m.selected()
	m.seq++
	m.diff = &diffState{seq: m.seq, secret: r.name, loading: true}
	client, seq, name, ts := m.deps.Client, m.seq, r.name, m.rowTargets(r)
	return m.open(screenDiff, func() tea.Msg {
		envs := make([]diffEnv, len(ts))
		all := map[string]bool{}
		ts = readEach(client, name, ts, func(i int, v []byte) {
			keys, err := values.Keys(v)
			if err != nil {
				envs[i].note = err.Error() // ErrNotKeyValue carries no input
				return
			}
			envs[i].keys = map[string]bool{}
			for _, k := range keys {
				envs[i].keys[k] = true
				all[k] = true
			}
		})
		for i, t := range ts {
			envs[i].name = t.env
			if t.version == 0 {
				envs[i].note = t.note
			}
		}
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return diffMsg{seq: seq, keys: keys, envs: envs}
	})
}

// detailResult applies a detail screen's result if it is still wanted.
func (m Model) detailResult(msg tea.Msg) Model {
	switch msg := msg.(type) {
	case revealMsg:
		if m.screen != screenReveal || msg.seq != m.reveal.seq {
			values.Zero(msg.value) // the user already left
			return m
		}
		m.reveal.loading, m.reveal.value, m.reveal.err = false, msg.value, msg.err
	case versionsMsg:
		if m.screen == screenVersions && msg.seq == m.versions.seq {
			m.versions.loading, m.versions.versions, m.versions.err = false, msg.versions, msg.err
		}
	case compareMsg:
		if m.screen == screenCompare && msg.seq == m.compare.seq {
			m.compare.loading, m.compare.groups, m.compare.skipped = false, msg.groups, msg.skipped
		}
	case diffMsg:
		if m.screen == screenDiff && msg.seq == m.diff.seq {
			m.diff.loading, m.diff.keys, m.diff.envs = false, msg.keys, msg.envs
		}
	}
	return m
}

// closeDetail returns to the grid, zeroing any value held for Reveal or for
// an Add version review.
func (m Model) closeDetail() Model {
	if m.reveal != nil {
		values.Zero(m.reveal.value)
	}
	if m.review != nil {
		values.Zero(m.review.payload)
	}
	m.reveal, m.versions, m.compare, m.diff, m.pick, m.review = nil, nil, nil, nil, nil, nil
	m.screen = screenGrid
	m.clamp()
	return m
}

func (m Model) updateDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := m.keys
	if msg.String() == "ctrl+c" {
		return m.closeDetail(), tea.Quit
	}
	switch m.screen {
	case screenReveal:
		return m.updateReveal(msg)
	case screenPick:
		return m.updatePick(msg)
	case screenReview:
		return m.updateReview(msg)
	case screenGrid, screenVersions, screenCompare, screenDiff:
	}
	rollback, disable := m.versionActions()
	switch {
	case m.screen == screenVersions && rollback && key.Matches(msg, k.Rollback):
		return m.openVersionWrite(actRollback)
	case m.screen == screenVersions && disable && key.Matches(msg, k.Disable):
		return m.openVersionWrite(actDisable)
	case key.Matches(msg, k.Back):
		return m.closeDetail(), nil
	case key.Matches(msg, k.Quit):
		return m.closeDetail(), tea.Quit
	case key.Matches(msg, k.Up):
		m.moveDetail(-1)
	case key.Matches(msg, k.Down):
		m.moveDetail(1)
	case key.Matches(msg, k.PageUp):
		m.moveDetail(-m.detailBodyHeight())
	case key.Matches(msg, k.PageDown):
		m.moveDetail(m.detailBodyHeight())
	}
	return m, nil
}

// updateReveal: v toggles the value, arrows scroll it, anything else closes
// the screen and drops the value.
func (m Model) updateReveal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k, st := m.keys, m.reveal
	switch {
	case key.Matches(msg, k.Show) && st.value != nil:
		st.shown = !st.shown
		st.scroll = 0
		return m, nil
	case st.shown && key.Matches(msg, k.Up):
		m.scrollReveal(-1)
		return m, nil
	case st.shown && key.Matches(msg, k.Down):
		m.scrollReveal(1)
		return m, nil
	case st.shown && key.Matches(msg, k.PageUp):
		m.scrollReveal(-m.detailBodyHeight())
		return m, nil
	case st.shown && key.Matches(msg, k.PageDown):
		m.scrollReveal(m.detailBodyHeight())
		return m, nil
	}
	return m.closeDetail(), nil
}

func (m *Model) scrollReveal(delta int) {
	lines, _ := m.revealLines()
	m.reveal.scroll = max(0, min(m.reveal.scroll+delta, len(lines)-m.detailBodyHeight()))
}

// revealLines is the revealed value made safe for display and wrapped to the
// screen, or ok=false for a binary value.
func (m Model) revealLines() (lines []string, ok bool) {
	text, ok := values.Displayable(m.reveal.value)
	if !ok {
		return nil, false
	}
	text = strings.ReplaceAll(text, "\t", "    ")
	return strings.Split(ansi.Hardwrap(text, max(10, m.width-6), true), "\n"), true
}

func (m *Model) moveDetail(delta int) {
	h := m.detailBodyHeight()
	switch m.screen {
	case screenVersions:
		st := m.versions
		st.cursor = max(0, min(st.cursor+delta, len(st.versions)-1))
		if st.cursor < st.offset {
			st.offset = st.cursor
		}
		if st.cursor >= st.offset+h {
			st.offset = st.cursor - h + 1
		}
	case screenDiff:
		st := m.diff
		st.offset = max(0, min(st.offset+delta, len(st.keys)-h))
	case screenGrid, screenReveal, screenCompare, screenPick, screenReview:
	}
}

// Rendering. Detail screens share the grid's frame: title, body, status,
// footer.

const detailFixedLines = 4 // title, blank, blank, status

func (m Model) detailBodyHeight() int {
	return max(1, m.height-detailFixedLines-lipgloss.Height(m.detailFooter()))
}

// reviewLayout uses the same wrapped lines for rendering and input gating.
func (m Model) reviewLayout() ([]string, string, bool) {
	body, status := m.reviewBody()
	lines := strings.Split(ansi.Hardwrap(strings.Join(body, "\n"), max(1, m.width), true), "\n")
	if len(lines) > m.detailBodyHeight() || m.width < lipgloss.Width(body[len(body)-1]) {
		return []string{truncate("Resize terminal to review", m.width)}, "Confirmation disabled · esc cancels", false
	}
	return lines, status, true
}

func (m Model) renderDetail() string {
	var crumbs []string
	var body []string
	var status string
	switch m.screen {
	case screenReveal:
		st := m.reveal
		crumbs = []string{st.secret, fmt.Sprintf("%s v%d", m.envs[st.env].Name, st.version)}
		body, status = m.revealBody()
	case screenVersions:
		st := m.versions
		crumbs = []string{st.secret, m.envs[st.env].Name, "versions"}
		body, status = m.versionsBody()
	case screenCompare:
		crumbs = []string{m.compare.secret, "compare values"}
		body, status = m.compareBody(), "values are compared in memory and never shown"
	case screenDiff:
		crumbs = []string{m.diff.secret, "diff keys"}
		body, status = m.diffBody()
	case screenPick:
		st := m.pick
		crumbs = []string{st.secret, fmt.Sprintf("promote from %s v%d", m.envs[st.src].Name, st.version)}
		body, status = m.pickBody()
	case screenReview:
		st := m.review
		crumbs = []string{st.secret, m.envs[st.env].Name, "review"}
		body, status, _ = m.reviewLayout()
	case screenGrid:
	}

	h := m.detailBodyHeight()
	if len(body) > h {
		body = body[:h]
	}
	for len(body) < h {
		body = append(body, "")
	}
	title := " " + m.styles.title.Render(m.appTitle()) + m.styles.dim.Render(" › "+strings.Join(crumbs, " › "))

	var b strings.Builder
	b.WriteString(truncate(title, m.width) + "\n\n")
	b.WriteString(strings.Join(body, "\n") + "\n\n")
	if ansi.Strip(status) == status { // plain context reads as secondary, like the grid's
		status = m.styles.dim.Render(status)
	}
	b.WriteString(m.statusFrame(status, "") + "\n")
	b.WriteString(m.detailFooter())
	return b.String()
}

func (m Model) detailFooter() string {
	k := m.keys
	var hints []key.Binding
	switch m.screen {
	case screenReveal:
		if m.reveal.value != nil {
			hints = append(hints, k.Show)
		}
		if m.reveal.shown {
			hints = append(hints, scrollHint)
		}
		hints = append(hints, closeHint)
	case screenVersions:
		hints = []key.Binding{scrollHint}
		rollback, disable := m.versionActions()
		if rollback {
			hints = append(hints, k.Rollback)
		}
		if disable {
			hints = append(hints, k.Disable)
		}
		hints = append(hints, k.Back, k.Quit)
	case screenPick:
		hints = []key.Binding{scrollHint, pickHint, cancelHint}
	case screenReview:
		hints = []key.Binding{focusHint, selectHint, cancelHint}
	case screenDiff:
		hints = []key.Binding{scrollHint, k.Back, k.Quit}
	case screenCompare, screenGrid:
		hints = []key.Binding{k.Back, k.Quit}
	}
	return " " + m.help.ShortHelpView(hints)
}

func (m Model) loadingLine(what string) string {
	return "   " + m.spinner.View() + " " + m.styles.dim.Render(what)
}

func (m Model) revealBody() ([]string, string) {
	st := m.reveal
	env := m.envs[st.env]
	ctx := fmt.Sprintf("%s · %s · v%d", env.Name, env.Project, st.version)
	switch {
	case st.loading:
		return []string{m.loadingLine("reading…")}, ctx
	case st.err != nil:
		return []string{"   " + m.styles.err.Render("✗ "+errCode(st.err))}, ctx
	case !st.shown:
		return []string{"   " + m.styles.bold.Render("••••••••")}, ctx + " · press v to show"
	}
	lines, ok := m.revealLines()
	if !ok {
		return []string{"   " + m.styles.dim.Render(fmt.Sprintf("binary value, %d bytes, not displayed", len(st.value)))}, ctx
	}
	h := m.detailBodyHeight()
	start := max(0, min(st.scroll, len(lines)-h)) // the width may have changed
	end := min(len(lines), start+h)
	body := make([]string, 0, end-start)
	for _, l := range lines[start:end] {
		body = append(body, "   "+l)
	}
	if len(lines) > h {
		ctx += fmt.Sprintf(" · lines %d–%d of %d", start+1, end, len(lines))
	}
	return body, ctx
}

func (m Model) versionsBody() ([]string, string) {
	st := m.versions
	env := m.envs[st.env]
	ctx := env.Name + " · " + env.Project
	switch {
	case st.loading:
		return []string{m.loadingLine("listing versions…")}, ctx
	case st.err != nil:
		return []string{"   " + m.styles.err.Render("✗ "+errCode(st.err))}, ctx
	case len(st.versions) == 0:
		return []string{"   " + m.styles.dim.Render("no versions")}, ctx
	}
	header := fmt.Sprintf("   %-9s %-11s %-18s %-6s", "VERSION", "STATE", "CREATED", "AGE")
	body := []string{m.styles.header.Render(header), m.styles.rule.Render("   " + strings.Repeat("─", lipgloss.Width(header)-3))}
	h := m.detailBodyHeight() - len(body)
	for i := st.offset; i < len(st.versions) && i < st.offset+h; i++ {
		v := st.versions[i]
		created := v.Created.Local().Format("2006-01-02 15:04")
		line := fmt.Sprintf("%-9s %-11s %-18s %-6s", "v"+strconv.Itoa(v.Number), v.State, created, age(m.deps.Now().Sub(v.Created)))
		tag := ""
		if i == 0 {
			tag = "latest"
		}
		switch {
		case i == st.cursor:
			line = m.styles.selected.Render(line)
		case v.State == gsm.StateDisabled:
			line = m.styles.disabled.Render(line)
		case v.State == gsm.StateDestroyed:
			line = m.styles.dim.Render(line)
		}
		body = append(body, "   "+line+" "+m.styles.dim.Render(tag))
	}
	return body, fmt.Sprintf("%s · %d versions", ctx, len(st.versions))
}

func (m Model) compareBody() []string {
	st := m.compare
	if st.loading {
		return []string{m.loadingLine("reading values…")}
	}
	nameW := 0
	for _, g := range st.groups {
		nameW = max(nameW, lipgloss.Width(strings.Join(g, ", ")))
	}
	for _, s := range st.skipped {
		nameW = max(nameW, lipgloss.Width(s.env))
	}
	var body []string
	for i, g := range st.groups {
		label := "value " + string(rune('A'+i%26))
		body = append(body, "   "+pad(strings.Join(g, ", "), nameW)+"   "+label)
	}
	for _, s := range st.skipped {
		body = append(body, "   "+m.styles.dim.Render(pad(s.env, nameW)+"   "+s.note+", not compared"))
	}

	compared := 0
	for _, g := range st.groups {
		compared += len(g)
	}
	var summary string
	switch {
	case compared < 2:
		summary = "fewer than two environments could be read"
	case len(st.groups) == 1:
		summary = m.styles.bold.Render(fmt.Sprintf("all %d compared environments hold the same value", compared))
	default:
		summary = m.styles.gap.Render(fmt.Sprintf("%d different values across %d environments", len(st.groups), compared))
	}
	return append(body, "", "   "+summary)
}

func (m Model) diffBody() ([]string, string) {
	st := m.diff
	const privacy = "key names only; values are never shown"
	if st.loading {
		return []string{m.loadingLine("reading values…")}, privacy
	}
	parsed := 0
	for _, e := range st.envs {
		if e.note == "" {
			parsed++
		}
	}
	if parsed == 0 {
		body := []string{"   " + m.styles.dim.Render("no environment holds a JSON or dotenv document here, so there are no keys to compare"), ""}
		for _, e := range st.envs {
			body = append(body, "   "+m.styles.dim.Render(e.name+": "+e.note))
		}
		return body, privacy
	}
	keyW := len("KEY")
	for _, k := range st.keys {
		keyW = max(keyW, lipgloss.Width(k))
	}
	keyW = min(keyW, maxNameWidth)
	colW := 10
	for _, e := range st.envs {
		colW = max(colW, lipgloss.Width(e.name)+2)
	}

	var head strings.Builder
	head.WriteString(strings.Repeat(" ", gutterWidth) + m.styles.header.Render(pad("KEY", keyW)) + "   ")
	for _, e := range st.envs {
		style := m.styles.header
		if e.note != "" {
			style = m.styles.dim
		}
		head.WriteString(style.Render(pad(e.name, colW)))
	}
	body := []string{head.String(), m.styles.rule.Render(strings.Repeat("─", lipgloss.Width(head.String())))}

	gaps := 0
	rows := make([]string, 0, len(st.keys))
	for _, k := range st.keys {
		missing := false
		var cells strings.Builder
		for _, e := range st.envs {
			switch {
			case e.note != "":
				cells.WriteString(m.styles.dim.Render(pad("·", colW)))
			case e.keys[k]:
				cells.WriteString(pad("✓", colW))
			default:
				missing = true
				cells.WriteString(m.styles.gap.Render(pad("missing", colW)))
			}
		}
		flag := strings.Repeat(" ", gutterWidth)
		if missing {
			gaps++
			flag = " " + m.styles.gap.Render("●") + " "
		}
		rows = append(rows, flag+pad(truncate(k, keyW), keyW)+"   "+cells.String())
	}
	var notes []string
	for _, e := range st.envs {
		if e.note != "" {
			notes = append(notes, "   "+m.styles.dim.Render(e.name+": "+e.note))
		}
	}
	if len(st.keys) == 0 {
		rows = append(rows, "   "+m.styles.dim.Render("no keys found"))
	}

	h := m.detailBodyHeight() - len(body) - len(notes) - 1
	end := min(len(rows), st.offset+max(1, h))
	body = append(body, rows[min(st.offset, len(rows)):end]...)
	if len(notes) > 0 {
		body = append(body, "")
		body = append(body, notes...)
	}
	status := fmt.Sprintf("%d keys", len(st.keys))
	if gaps > 0 {
		status += " · " + m.styles.gap.Render(fmt.Sprintf("%d missing somewhere", gaps))
	}
	return body, status + m.styles.dim.Render(" · "+privacy)
}
