package ui

import "charm.land/bubbles/v2/key"

// keyMap is the single source for key handling, footer hints and full help.
// Bindings that don't apply to the selected cell are disabled, which hides
// them from the hints and stops them matching.
type keyMap struct {
	Up, Down, Left, Right key.Binding
	Top, Bottom           key.Binding
	PageUp, PageDown      key.Binding
	Filter, Clear, Gaps   key.Binding
	Refresh, Help, Quit   key.Binding

	// Actions on the selected cell or row.
	Versions, Reveal, Copy, Compare, Diff key.Binding
	Add, Promote                          key.Binding

	// Versions screen writes.
	Rollback, Disable key.Binding

	// Filter-input mode.
	Apply, Cancel key.Binding

	// Detail screens.
	Back, Show key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Left:     key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "left")),
		Right:    key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "right")),
		Top:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
		Bottom:   key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("ctrl+u", "page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("ctrl+d", "page down")),
		Filter:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
		Clear:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear")),
		Gaps:     key.NewBinding(key.WithKeys("!"), key.WithHelp("!", "gaps only")),
		Refresh:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Help:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:     key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Versions: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "versions")),
		Reveal:   key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "reveal")),
		Copy:     key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "copy")),
		Compare:  key.NewBinding(key.WithKeys("="), key.WithHelp("=", "compare")),
		Diff:     key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "diff keys")),
		Add:      key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add version")),
		Promote:  key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "promote")),
		Rollback: key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "roll back")),
		Disable:  key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "disable")),
		Apply:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "apply")),
		Cancel:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Show:     key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "show/hide")),
	}
}

// scrollHint stands in for up/down on detail screens.
var scrollHint = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "scroll"))

func (k keyMap) gridShortHelp() []key.Binding {
	return []key.Binding{k.Versions, k.Reveal, k.Copy, k.Compare, k.Diff, k.Add, k.Promote, k.Filter, k.Clear, k.Help, k.Quit}
}

func (k keyMap) gridFullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Left, k.Right},
		{k.Top, k.Bottom, k.PageUp, k.PageDown},
		{k.Versions, k.Reveal, k.Copy, k.Compare, k.Diff},
		{k.Add, k.Promote},
		{k.Filter, k.Gaps, k.Clear},
		{k.Refresh, k.Help, k.Quit},
	}
}

func (k keyMap) filterShortHelp() []key.Binding {
	return []key.Binding{k.Apply, k.Cancel}
}
