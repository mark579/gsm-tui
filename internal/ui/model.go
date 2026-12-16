// Package ui is the Bubble Tea program: the cross-environment grid and its
// detail screens.
package ui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/mark579/gsm-tui/internal/config"
	"github.com/mark579/gsm-tui/internal/editor"
	"github.com/mark579/gsm-tui/internal/gsm"
)

const (
	loadTimeout  = 2 * time.Minute
	readTimeout  = 30 * time.Second
	writeTimeout = time.Minute
	copyLifetime = 30 * time.Second
	flashTime    = 4 * time.Second
)

// Clipboard is what Copy needs from the system clipboard.
type Clipboard interface {
	Write(v []byte) error
	// ClearIf clears the clipboard only if it still holds the value with
	// this SHA-256.
	ClearIf(sum [sha256.Size]byte) (bool, error)
}

// Deps are the model's collaborators.
type Deps struct {
	Client gsm.Client
	// Clipboard is nil when no clipboard tool is available; ClipboardErr
	// then says why, and Copy reports it.
	Clipboard    Clipboard
	ClipboardErr error
	Now          func() time.Time

	// Demo marks every screen as using disposable sample projects.
	Demo bool
	// ReadOnly disables every write action.
	ReadOnly bool
	// EditDir holds Add version's temp files; empty means editor.MemDir.
	EditDir string
	// Getenv finds the editor; nil means os.Getenv.
	Getenv func(string) string
}

type screen int

const (
	screenGrid screen = iota
	screenReveal
	screenVersions
	screenCompare
	screenDiff
	screenPick   // Promote: choose the target environment
	screenReview // confirm a write
)

// envLoadedMsg carries one environment's list result. gen discards results
// from before the last refresh.
type envLoadedMsg struct {
	idx, gen int
	secrets  []gsm.Secret
	err      error
}

// pendingCopy is a value on the clipboard awaiting clearing. Only its hash is
// kept.
type pendingCopy struct {
	seq     int
	sum     [sha256.Size]byte
	label   string
	expires time.Time
}

type (
	copyMsg struct {
		pending *pendingCopy
		err     error
	}
	copyTickMsg    struct{}
	copyClearedMsg struct {
		cleared bool
		err     error
	}
	flashMsg struct{ until time.Time }
)

// flash is a short-lived status-line message.
type flash struct {
	text  string
	isErr bool
	until time.Time
}

// Model is the root Bubble Tea model.
type Model struct {
	deps Deps
	envs []config.Env

	states []envState
	gen    int
	rows   []row // all rows; the grid shows filterRows(rows, ...)

	cursorRow, cursorCol int
	rowOffset            int // first visible row
	colOffset            int // first visible environment column
	width, height        int

	filter    textinput.Model
	filtering bool
	gapsOnly  bool

	// Detail screens. seq tags requests so a result arriving after the user
	// has left (or reopened) a screen is dropped.
	screen   screen
	seq      int
	reveal   *revealState
	versions *versionsState
	compare  *compareState
	diff     *diffState
	pick     *pickState
	review   *reviewState
	edit     *editState // the editor is open; set only on the grid

	copies   *copySession
	lastCopy int
	copied   *pendingCopy
	flash    flash

	keys    keyMap
	help    help.Model
	spinner spinner.Model
	styles  styles
}

// New builds the model with every column loading.
func New(envs []config.Env, deps Deps) Model {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.EditDir == "" {
		deps.EditDir = editor.MemDir
	}
	if deps.Getenv == nil {
		deps.Getenv = os.Getenv
	}
	fi := textinput.New()
	fi.Prompt = "/"
	m := Model{
		copies:  &copySession{},
		deps:    deps,
		envs:    envs,
		filter:  fi,
		keys:    newKeyMap(),
		help:    help.New(),
		spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		width:   80,
		height:  24,
	}
	m.setStyles(newStyles(false))
	m.markLoading()
	m.clamp()
	return m
}

// Init starts the loads New marked as pending. It cannot change the model
// (value receiver), so all state is set up in New.
func (m Model) Init() tea.Cmd { return tea.Batch(m.loadAll(), m.spinner.Tick) }

// Close cleans up after the program exits: it zeroes any value still held,
// removes an editor temp file the program quit before using, and clears the
// clipboard if it still holds a value this model copied, so quitting early
// doesn't leave a secret behind.
func (m Model) Close() error {
	m.closeDetail()
	if m.edit != nil && m.edit.session != nil {
		m.edit.session.Remove()
	}
	return m.copies.close(m.deps.Clipboard)
}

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
	client, project := m.deps.Client, m.envs[idx].Project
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
	return m.detailLoading()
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

	case copyMsg:
		return m.copyDone(msg)
	case copyTickMsg:
		return m.copyTick()
	case copyClearedMsg:
		if m.copied != nil {
			return m, nil
		}
		if msg.err != nil {
			return m.setFlash("clipboard cleanup unverified", true)
		}
		if !msg.cleared {
			return m.setFlash("clipboard changed, left untouched", false)
		}
		return m.setFlash("clipboard cleared", false)
	case flashMsg:
		if msg.until.Equal(m.flash.until) {
			m.flash = flash{}
		}
		return m, nil

	case revealMsg, versionsMsg, compareMsg, diffMsg:
		return m.detailResult(msg), nil

	case editValueMsg:
		return m.editValue(msg)
	case editResultMsg:
		return m.editResult(msg)
	case writeDoneMsg:
		return m.writeDone(msg)

	case tea.KeyPressMsg:
		switch {
		case m.edit != nil:
			// Waiting for the editor to start or report back: only ctrl+c
			// works, and Close removes the temp file.
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		case m.screen != screenGrid:
			return m.updateDetail(msg)
		case m.filtering:
			return m.updateFilter(msg)
		default:
			return m.updateGrid(msg)
		}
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
	m.clamp()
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
	case key.Matches(msg, k.Versions):
		return m.openVersions()
	case key.Matches(msg, k.Reveal):
		return m.openReveal()
	case key.Matches(msg, k.Copy):
		return m.startCopy()
	case key.Matches(msg, k.Compare):
		return m.openCompare()
	case key.Matches(msg, k.Diff):
		return m.openDiff()
	case key.Matches(msg, k.Add):
		return m.startEdit()
	case key.Matches(msg, k.Promote):
		return m.openPick()
	}
	m.clamp()
	return m, nil
}

func (m Model) visibleRows() []row { return filterRows(m.rows, m.filter.Value(), m.gapsOnly) }

// selected returns the selected row and cell, or ok=false when no row is
// visible.
func (m Model) selected() (r row, c cell, ok bool) {
	rows := m.visibleRows()
	if len(rows) == 0 {
		return row{}, cell{}, false
	}
	r = rows[m.cursorRow]
	return r, r.cells[m.cursorCol], true
}

// clamp keeps the cursor on a real cell, scrolls rows and columns so it
// stays visible, and enables only the keys that apply.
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

	r, c, ok := m.selected()
	present := 0
	for _, rc := range r.cells {
		if rc.kind == cellPresent {
			present++
		}
	}
	m.keys.Versions.SetEnabled(ok && (c.kind == cellPresent || c.kind == cellNoEnabled))
	m.keys.Reveal.SetEnabled(ok && c.kind == cellPresent)
	m.keys.Copy.SetEnabled(ok && c.kind == cellPresent)
	m.keys.Compare.SetEnabled(present >= 2)
	m.keys.Diff.SetEnabled(present >= 1)
	write := !m.deps.ReadOnly
	m.keys.Add.SetEnabled(write && ok && (c.kind == cellPresent || c.kind == cellNoEnabled))
	m.keys.Promote.SetEnabled(write && ok && c.kind == cellPresent && len(m.envs) > 1)
}

// setFlash shows a short-lived status message.
func (m Model) setFlash(text string, isErr bool) (tea.Model, tea.Cmd) {
	until := m.deps.Now().Add(flashTime)
	m.flash = flash{text: text, isErr: isErr, until: until}
	return m, tea.Tick(flashTime, func(time.Time) tea.Msg { return flashMsg{until: until} })
}

// startCopy reads the selected cell's version and puts it on the clipboard.
// The value stays inside the command: only its hash comes back.
func (m Model) startCopy() (tea.Model, tea.Cmd) {
	if m.deps.Clipboard == nil {
		reason := "no clipboard"
		if m.deps.ClipboardErr != nil {
			reason = m.deps.ClipboardErr.Error()
		}
		return m.setFlash("copy unavailable: "+reason, true)
	}
	r, c, _ := m.selected()
	env := m.envs[m.cursorCol]
	label := fmt.Sprintf("%s (%s v%d)", r.name, env.Name, c.version.Number)
	m.seq++
	pending := &pendingCopy{seq: m.seq, label: label}
	client, clip, copies := m.deps.Client, m.deps.Clipboard, m.copies
	project, name, version := env.Project, r.name, c.version.Number
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		v, err := client.Access(ctx, project, name, version)
		if err != nil {
			return copyMsg{pending: pending, err: err}
		}
		defer clear(v)
		return copies.write(clip, pending, v)
	}
}

func (m Model) copyDone(msg copyMsg) (tea.Model, tea.Cmd) {
	if msg.pending.seq <= m.lastCopy {
		return m, nil
	}
	if msg.err != nil {
		return m.setFlash("copy failed: "+errCode(msg.err), true)
	}
	m.lastCopy = msg.pending.seq
	restart := m.copied == nil
	m.copied = msg.pending
	m.copied.expires = m.deps.Now().Add(copyLifetime)
	if !restart {
		return m, nil
	}
	return m, copyTick()
}

func copyTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return copyTickMsg{} })
}

func (m Model) copyTick() (tea.Model, tea.Cmd) {
	if m.copied == nil {
		return m, nil
	}
	if m.deps.Now().Before(m.copied.expires) {
		return m, copyTick()
	}
	pending, clip, copies := m.copied, m.deps.Clipboard, m.copies
	m.copied = nil
	return m, func() tea.Msg { return copies.expire(clip, pending) }
}
