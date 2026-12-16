// Package ui is the Bubble Tea program: the cross-environment grid.
package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mark579/gsm-tui/internal/config"
	"github.com/mark579/gsm-tui/internal/gsm"
)

const (
	loadTimeout  = 2 * time.Minute
	maxNameWidth = 48
	minColWidth  = 14
	// Lines outside the scrolling body: header, blank, footer status, help.
	chromeLines = 4
)

var (
	headerStyle   = lipgloss.NewStyle().Bold(true)
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	gapStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	dimStyle      = lipgloss.NewStyle().Faint(true)
	selectedStyle = lipgloss.NewStyle().Reverse(true)
)

// envLoadedMsg carries one environment's list result. gen discards results
// from before the last refresh.
type envLoadedMsg struct {
	idx, gen int
	secrets  []gsm.Secret
	err      error
}

// Model is the root Bubble Tea model.
type Model struct {
	client gsm.Client
	envs   []config.Env
	now    func() time.Time

	states []envState
	gen    int
	rows   []row // all rows; the view shows filterRows(rows, filter)

	cursorRow, cursorCol int
	offset               int // first visible row
	width, height        int

	filter    textinput.Model
	filtering bool
}

// New builds the model. now is injectable for tests.
func New(client gsm.Client, envs []config.Env, now func() time.Time) Model {
	fi := textinput.New()
	fi.Prompt = "/"
	m := Model{client: client, envs: envs, now: now, filter: fi, height: 24, width: 80}
	m.markLoading()
	return m
}

// Init starts the loads New marked as pending. It cannot change the model
// (value receiver), so all state is set up in New.
func (m Model) Init() tea.Cmd { return m.loadAll() }

// reload starts a fresh load of every column, discarding in-flight results.
func (m *Model) reload() tea.Cmd {
	m.markLoading()
	return m.loadAll()
}

func (m *Model) markLoading() {
	m.gen++
	m.states = make([]envState, len(m.envs))
	for i := range m.states {
		m.states[i].loading = true
	}
	m.rows = buildRows(m.states)
}

// loadAll starts one independent load per environment, so a slow or failing
// project never holds up the others.
func (m Model) loadAll() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.envs))
	for i := range m.envs {
		cmds[i] = m.load(i, m.gen)
	}
	return tea.Batch(cmds...)
}

func (m Model) load(idx, gen int) tea.Cmd {
	client, project := m.client, m.envs[idx].Project
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
		defer cancel()
		secrets, err := client.ListSecrets(ctx, project)
		return envLoadedMsg{idx: idx, gen: gen, secrets: secrets, err: err}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampCursor()
		return m, nil

	case envLoadedMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		st := envState{err: msg.err, secrets: make(map[string]gsm.Secret, len(msg.secrets))}
		for _, s := range msg.secrets {
			st.secrets[s.Name] = s
		}
		m.states[msg.idx] = st
		m.rows = buildRows(m.states)
		m.clampCursor()
		return m, nil

	case tea.KeyPressMsg:
		if m.filtering {
			return m.updateFilter(msg)
		}
		return m.updateGrid(msg)
	}
	return m, nil
}

func (m Model) updateFilter(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return m, nil
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.clampCursor()
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.cursorRow, m.offset = 0, 0
	return m, cmd
}

func (m Model) updateGrid(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		m.cursorRow--
	case "down", "j":
		m.cursorRow++
	case "left", "h":
		m.cursorCol--
	case "right", "l":
		m.cursorCol++
	case "pgup":
		m.cursorRow -= m.bodyHeight()
	case "pgdown":
		m.cursorRow += m.bodyHeight()
	case "home", "g":
		m.cursorRow = 0
	case "end", "G":
		m.cursorRow = len(m.visibleRows()) - 1
	case "/":
		m.filtering = true
		return m, m.filter.Focus()
	case "esc":
		m.filter.SetValue("")
	case "r":
		cmd := m.reload()
		m.clampCursor()
		return m, cmd
	}
	m.clampCursor()
	return m, nil
}

func (m Model) visibleRows() []row { return filterRows(m.rows, m.filter.Value()) }

func (m Model) bodyHeight() int { return max(1, m.height-chromeLines-len(m.errorLines())) }

func (m *Model) clampCursor() {
	n := len(m.visibleRows())
	m.cursorRow = max(0, min(m.cursorRow, n-1))
	m.cursorCol = max(0, min(m.cursorCol, len(m.envs)-1))
	h := m.bodyHeight()
	if m.cursorRow < m.offset {
		m.offset = m.cursorRow
	}
	if m.cursorRow >= m.offset+h {
		m.offset = m.cursorRow - h + 1
	}
	m.offset = max(0, min(m.offset, n-1))
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "gsm-tui"
	return v
}

func (m Model) render() string {
	rows := m.visibleRows()
	nameW := len("NAME")
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(r.name))
	}
	nameW = min(nameW, maxNameWidth)
	colW := minColWidth
	for i := range m.envs {
		colW = max(colW, lipgloss.Width(m.headerText(i))+2)
	}

	var b strings.Builder
	// Header. Two leading columns hold the gap flag.
	b.WriteString("  " + headerStyle.Render(pad("NAME", nameW)))
	for i := range m.envs {
		text := pad(m.headerText(i), colW)
		if m.states[i].err != nil {
			text = errorStyle.Render(text)
		} else {
			text = headerStyle.Render(text)
		}
		b.WriteString("  " + text)
	}
	b.WriteString("\n")

	end := min(len(rows), m.offset+m.bodyHeight())
	for ri := m.offset; ri < end; ri++ {
		r := rows[ri]
		flag := "  "
		if r.flagged {
			flag = gapStyle.Render("!") + " "
		}
		b.WriteString(flag + pad(truncate(r.name, nameW), nameW))
		for ci, c := range r.cells {
			text := pad(m.cellText(c), colW)
			switch {
			case ri == m.cursorRow && ci == m.cursorCol:
				text = selectedStyle.Render(text)
			case c.gap():
				text = gapStyle.Render(text)
			case c.kind == cellError:
				text = errorStyle.Render(text)
			case c.kind == cellUnknown:
				text = dimStyle.Render(text)
			}
			b.WriteString("  " + text)
		}
		b.WriteString("\n")
	}
	if len(rows) == 0 {
		b.WriteString(dimStyle.Render("  "+m.emptyText()) + "\n")
	}
	for _, line := range m.errorLines() {
		b.WriteString(errorStyle.Render(truncate(line, max(10, m.width))) + "\n")
	}
	b.WriteString("\n" + m.statusLine(rows) + "\n")
	if m.filtering {
		b.WriteString(m.filter.View())
	} else {
		b.WriteString(dimStyle.Render("↑↓←→ move  / filter  esc clear filter  r refresh  q quit"))
	}
	return b.String()
}

func (m Model) headerText(i int) string {
	st := m.states[i]
	switch {
	case st.loading:
		return m.envs[i].Name + " …"
	case st.err != nil:
		return m.envs[i].Name + " ✗ " + errCode(st.err)
	default:
		return m.envs[i].Name
	}
}

func (m Model) cellText(c cell) string {
	switch c.kind {
	case cellMissing:
		return "—  missing"
	case cellNoEnabled:
		return "—  disabled"
	case cellPresent:
		return fmt.Sprintf("v%-3d %s", c.version.Number, age(m.now().Sub(c.version.Created)))
	case cellError:
		return "✗ " + errCode(c.err)
	default:
		return "…"
	}
}

func (m Model) emptyText() string {
	for _, st := range m.states {
		if st.loading {
			return "loading…"
		}
	}
	if m.filter.Value() != "" {
		return "no secrets match the filter"
	}
	return "no secrets"
}

// errorLines gives each failed environment's full error under the grid.
func (m Model) errorLines() []string {
	var lines []string
	for i, st := range m.states {
		if st.err != nil {
			lines = append(lines, fmt.Sprintf("%s (%s): %v", m.envs[i].Name, m.envs[i].Project, st.err))
		}
	}
	return lines
}

func (m Model) statusLine(rows []row) string {
	flagged := 0
	for _, r := range rows {
		if r.flagged {
			flagged++
		}
	}
	s := fmt.Sprintf("%d secrets", len(rows))
	if flagged > 0 {
		s += ", " + gapStyle.Render(fmt.Sprintf("%d with gaps", flagged))
	}
	if q := m.filter.Value(); q != "" && !m.filtering {
		s += dimStyle.Render("  filter: " + q)
	}
	return s
}

// errCode is a short label for a column header or cell; the full error is
// listed under the grid.
func errCode(err error) string {
	if s, ok := status.FromError(err); ok && s.Code() != codes.Unknown {
		switch s.Code() {
		case codes.PermissionDenied, codes.Unauthenticated:
			return "denied"
		case codes.NotFound:
			return "not found"
		case codes.DeadlineExceeded:
			return "timeout"
		default:
			return strings.ToLower(s.Code().String())
		}
	}
	return "error"
}

func pad(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
