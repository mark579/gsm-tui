package ui

import (
	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"
)

// Only the 16 standard terminal colours are used, so the user's theme decides
// the actual shades on light and dark backgrounds alike.
var (
	black  = lipgloss.Color("0")
	red    = lipgloss.Color("1")
	yellow = lipgloss.Color("3")
	blue   = lipgloss.Color("4")
)

type styles struct {
	title, header, protected lipgloss.Style
	rule, dim, bold          lipgloss.Style
	gap, disabled, err       lipgloss.Style
	selected                 lipgloss.Style
	help                     help.Styles
}

// newStyles builds the palette. Without colour support the selected cell uses
// reverse video, since a background colour would be stripped.
func newStyles(noColor bool) styles {
	s := styles{
		title:     lipgloss.NewStyle().Bold(true),
		header:    lipgloss.NewStyle().Bold(true),
		protected: lipgloss.NewStyle().Bold(true).Foreground(yellow),
		rule:      lipgloss.NewStyle().Faint(true),
		dim:       lipgloss.NewStyle().Faint(true),
		bold:      lipgloss.NewStyle().Bold(true),
		gap:       lipgloss.NewStyle().Foreground(red),
		disabled:  lipgloss.NewStyle().Foreground(yellow),
		err:       lipgloss.NewStyle().Foreground(red),
		// Black on blue: most current themes use a light-to-medium blue,
		// where white text washes out.
		selected: lipgloss.NewStyle().Bold(true).Background(blue).Foreground(black),
	}
	if noColor {
		s.selected = lipgloss.NewStyle().Bold(true).Reverse(true)
	}
	s.help = help.Styles{
		ShortKey:       lipgloss.NewStyle().Bold(true),
		ShortDesc:      lipgloss.NewStyle().Faint(true),
		ShortSeparator: lipgloss.NewStyle().Faint(true),
		FullKey:        lipgloss.NewStyle().Bold(true),
		FullDesc:       lipgloss.NewStyle().Faint(true),
		FullSeparator:  lipgloss.NewStyle().Faint(true),
		Ellipsis:       lipgloss.NewStyle().Faint(true),
	}
	return s
}
