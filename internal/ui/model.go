// Package ui is the Bubble Tea program: the cross-environment grid.
package ui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/mark579/gsm-tui/internal/config"
	"github.com/mark579/gsm-tui/internal/gsm"
)

const loadTimeout = 2 * time.Minute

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
	rows   []row // all rows; the view shows filterRows(rows, ...)

	cursorRow, cursorCol int
	rowOffset            int // first visible row
	colOffset            int // first visible environment column
	width, height        int

	filter    textinput.Model
	filtering bool
	gapsOnly  bool

	keys    keyMap
	help    help.Model
	spinner spinner.Model
	styles  styles
}

// New builds the model with every column loading. now is injectable for
// tests.
func New(client gsm.Client, envs []config.Env, now func() time.Time) Model {
	fi := textinput.New()
	fi.Prompt = "/"
	m := Model{
		client:  client,
		envs:    envs,
		now:     now,
		filter:  fi,
		keys:    newKeyMap(),
		help:    help.New(),
		spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		width:   80,
		height:  24,
	}
	m.setStyles(newStyles(false))
	m.markLoading()
	return m
}

// Init starts the loads New marked as pending. It cannot change the model
// (value receiver), so all state is set up in New.
func (m Model) Init() tea.Cmd { return tea.Batch(m.loadAll(), m.spinner.Tick) }

func (m *Model) setStyles(s styles) {
	m.styles = s
	m.help.Styles = s.help
}

// reload starts a fresh load of every column, discarding in-flight results.
func (m *Model) reload() tea.Cmd {
	m.markLoading()
	return tea.Batch(m.loadAll(), m.spinner.Tick)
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

func (m Model) anyLoading() bool {
	for _, st := range m.states {
		if st.loading {
			return true
		}
	}
	return false
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width)
		m.clamp()
		return m, nil

	case tea.ColorProfileMsg:
		m.setStyles(newStyles(msg.Profile <= colorprofile.Ascii))
		return m, nil

	case spinner.TickMsg:
		if !m.anyLoading() {
			return m, nil // let the tick loop stop
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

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
		m.clamp()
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
	switch {
	case msg.String() == "ctrl+c":
		return m, tea.Quit
	case key.Matches(msg, m.keys.Apply):
		m.filtering = false
		m.filter.Blur()
		return m, nil
	case key.Matches(msg, m.keys.Cancel):
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.clamp()
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.cursorRow, m.rowOffset = 0, 0
	return m, cmd
}

func (m Model) updateGrid(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := m.keys
	switch {
	case key.Matches(msg, k.Quit):
		return m, tea.Quit
	case key.Matches(msg, k.Up):
		m.cursorRow--
	case key.Matches(msg, k.Down):
		m.cursorRow++
	case key.Matches(msg, k.Left):
		m.cursorCol--
	case key.Matches(msg, k.Right):
		m.cursorCol++
	case key.Matches(msg, k.PageUp):
		m.cursorRow -= m.bodyHeight()
	case key.Matches(msg, k.PageDown):
		m.cursorRow += m.bodyHeight()
	case key.Matches(msg, k.Top):
		m.cursorRow = 0
	case key.Matches(msg, k.Bottom):
		m.cursorRow = len(m.visibleRows()) - 1
	case key.Matches(msg, k.Filter):
		m.filtering = true
		return m, m.filter.Focus()
	case key.Matches(msg, k.Gaps):
		m.gapsOnly = !m.gapsOnly
		m.cursorRow, m.rowOffset = 0, 0
	case key.Matches(msg, k.Help):
		m.help.ShowAll = !m.help.ShowAll
	case key.Matches(msg, k.Clear):
		// esc backs out one level at a time and never quits.
		if m.help.ShowAll {
			m.help.ShowAll = false
		} else {
			m.filter.SetValue("")
			m.gapsOnly = false
		}
	case key.Matches(msg, k.Refresh):
		cmd := m.reload()
		m.clamp()
		return m, cmd
	}
	m.clamp()
	return m, nil
}

func (m Model) visibleRows() []row { return filterRows(m.rows, m.filter.Value(), m.gapsOnly) }

// clamp keeps the cursor on a real cell and scrolls rows and columns so it
// stays visible.
func (m *Model) clamp() {
	n := len(m.visibleRows())
	m.cursorRow = max(0, min(m.cursorRow, n-1))
	m.cursorCol = max(0, min(m.cursorCol, len(m.envs)-1))

	h := m.bodyHeight()
	if m.cursorRow < m.rowOffset {
		m.rowOffset = m.cursorRow
	}
	if m.cursorRow >= m.rowOffset+h {
		m.rowOffset = m.cursorRow - h + 1
	}
	m.rowOffset = max(0, min(m.rowOffset, n-1))

	m.colOffset = colWindow(len(m.envs), m.layout().fit, m.cursorCol, m.colOffset)

	m.keys.Clear.SetEnabled(m.filter.Value() != "" || m.gapsOnly || m.help.ShowAll)
	multi := len(m.envs) > 1
	m.keys.Left.SetEnabled(multi)
	m.keys.Right.SetEnabled(multi)
}
