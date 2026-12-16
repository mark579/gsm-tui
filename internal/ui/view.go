package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxNameWidth = 48
	minNameWidth = 8
	minColWidth  = 16
	gutterWidth  = 3 // " ● "
	sepWidth     = 2 // between environment columns
	leftWidth    = 3 // after NAME: " ‹ " when columns are scrolled off
	rightWidth   = 2 // after the last column: " ›" when more follow
	// Lines around the body: title, blank, header, rule, blank, status.
	fixedLines = 6
)

// layout is the column geometry for the current width.
type layout struct {
	nameW, colW int
	fit         int // environment columns that fit
}

func (m Model) layout() layout {
	colW := minColWidth
	for i := range m.envs {
		colW = max(colW, lipgloss.Width(m.headerText(i))+1)
	}
	nameW := len("NAME")
	for _, r := range m.rows {
		nameW = max(nameW, lipgloss.Width(r.name))
	}
	// Keep room for at least one environment column.
	room := m.width - gutterWidth - leftWidth - colW - rightWidth
	nameW = max(minNameWidth, min(nameW, maxNameWidth, room))
	// k columns take k*colW + (k-1)*sepWidth.
	fit := (m.width - gutterWidth - nameW - leftWidth - rightWidth + sepWidth) / (colW + sepWidth)
	return layout{nameW: nameW, colW: colW, fit: max(1, min(fit, len(m.envs)))}
}

func (m Model) bodyHeight() int {
	return max(1, m.height-fixedLines-lipgloss.Height(m.footer()))
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = m.appTitle()
	return v
}

func (m Model) render() string {
	if m.screen != screenGrid {
		return m.renderDetail()
	}
	l := m.layout()
	rows := m.visibleRows()
	first, last := m.colOffset, min(m.colOffset+l.fit, len(m.envs))

	var b strings.Builder
	b.WriteString(m.titleLine() + "\n\n")
	header := m.headerLine(l, first, last)
	b.WriteString(header + "\n")
	b.WriteString(m.styles.rule.Render(strings.Repeat("─", lipgloss.Width(header))) + "\n")

	body := make([]string, 0, m.bodyHeight())
	if len(rows) == 0 {
		body = append(body, strings.Repeat(" ", gutterWidth)+m.styles.dim.Render(m.emptyText()))
	}
	for ri := m.rowOffset; ri < len(rows) && len(body) < m.bodyHeight(); ri++ {
		body = append(body, m.rowLine(l, rows[ri], ri == m.cursorRow, first, last))
	}
	for len(body) < m.bodyHeight() {
		body = append(body, "")
	}
	b.WriteString(strings.Join(body, "\n") + "\n\n")

	b.WriteString(m.statusLine(rows) + "\n")
	b.WriteString(m.footer())
	return b.String()
}

func (m Model) appTitle() string {
	if m.deps.Demo {
		return "DEMO · gsm-tui"
	}
	return "gsm-tui"
}

func (m Model) titleLine() string {
	left := m.styles.title.Render(m.appTitle())
	var tags []string
	if m.deps.ReadOnly {
		tags = append(tags, "read-only")
	}
	if q := m.filter.Value(); q != "" && !m.filtering {
		tags = append(tags, "filter: "+q)
	}
	if m.gapsOnly {
		tags = append(tags, "gaps only")
	}
	if len(tags) > 0 {
		left += m.styles.dim.Render("  " + strings.Join(tags, " · "))
	}

	flagged := 0
	for _, r := range m.rows {
		if r.flagged {
			flagged++
		}
	}
	right := fmt.Sprintf("%d secrets", len(m.rows))
	if flagged > 0 {
		right += m.styles.dim.Render(" · ") + m.styles.gap.Render(fmt.Sprintf("%d with gaps", flagged))
	}
	return " " + spread(left, right, m.width-2)
}

func (m Model) headerLine(l layout, first, last int) string {
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", gutterWidth))
	b.WriteString(m.styles.header.Render(pad("NAME", l.nameW)))
	b.WriteString(m.leftMarker(first))
	for i := first; i < last; i++ {
		if i > first {
			b.WriteString(strings.Repeat(" ", sepWidth))
		}
		style := m.styles.header
		switch {
		case m.states[i].err != nil:
			style = m.styles.err
		case m.envs[i].Protected:
			style = m.styles.protected
		}
		b.WriteString(style.Render(pad(m.headerText(i), l.colW)))
	}
	b.WriteString(m.rightMarker(last))
	return b.String()
}

func (m Model) rowLine(l layout, r row, selectedRow bool, first, last int) string {
	var b strings.Builder
	if r.flagged {
		b.WriteString(" " + m.styles.gap.Render("●") + " ")
	} else {
		b.WriteString(strings.Repeat(" ", gutterWidth))
	}
	name := pad(truncate(r.name, l.nameW), l.nameW)
	if selectedRow {
		name = m.styles.bold.Render(name)
	}
	b.WriteString(name)
	b.WriteString(m.leftMarker(first))
	for ci := first; ci < last; ci++ {
		if ci > first {
			b.WriteString(strings.Repeat(" ", sepWidth))
		}
		b.WriteString(m.cellView(r.cells[ci], l.colW, selectedRow && ci == m.cursorCol))
	}
	b.WriteString(m.rightMarker(last))
	return b.String()
}

func (m Model) leftMarker(first int) string {
	if first > 0 {
		return m.styles.dim.Render(" ‹ ")
	}
	return strings.Repeat(" ", leftWidth)
}

func (m Model) rightMarker(last int) string {
	if last < len(m.envs) {
		return m.styles.dim.Render(" ›")
	}
	return ""
}

func (m Model) headerText(i int) string {
	st, env := m.states[i], m.envs[i]
	text := env.Name
	if env.Protected {
		text += " *"
	}
	switch {
	case st.loading:
		return m.spinner.View() + " " + text
	case st.err != nil:
		return text + " ✗ " + errCode(st.err)
	default:
		return text
	}
}

// cellView renders one cell at width w. The selected cell is rendered plain
// and styled as a whole, so inner styles can't cut its background short.
func (m Model) cellView(c cell, w int, selected bool) string {
	var text string
	style := lipgloss.NewStyle()
	switch c.kind {
	case cellPresent:
		ver := fmt.Sprintf("v%d", c.version.Number)
		ago := age(m.deps.Now().Sub(c.version.Created))
		gap := strings.Repeat(" ", max(1, w-lipgloss.Width(ver)-lipgloss.Width(ago)))
		if selected {
			return m.styles.selected.Render(ver + gap + ago)
		}
		return ver + gap + m.styles.dim.Render(ago)
	case cellMissing:
		text, style = "missing", m.styles.gap
	case cellNoEnabled:
		text, style = "disabled", m.styles.disabled
	case cellError:
		text, style = "✗ "+errCode(c.err), m.styles.err
	case cellUnknown:
		text, style = "·", m.styles.dim
	}
	if selected {
		style = m.styles.selected
	}
	return style.Render(pad(text, w))
}

// statusLine shows context for the selected cell, including the full error
// behind a ✗, and the cursor position on the right.
func (m Model) statusLine(rows []row) string {
	pos := "0/0"
	if len(rows) > 0 {
		pos = fmt.Sprintf("%d/%d", m.cursorRow+1, len(rows))
	}
	pos = m.styles.dim.Render(pos)

	var left string
	env, st := m.envs[m.cursorCol], m.states[m.cursorCol]
	switch {
	case st.err != nil:
		left = m.styles.err.Render(fmt.Sprintf("✗ %s (%s): %s", env.Name, env.Project, errCode(st.err)))
	case len(rows) > 0 && rows[m.cursorRow].cells[m.cursorCol].kind == cellError:
		r := rows[m.cursorRow]
		left = m.styles.err.Render(fmt.Sprintf("✗ %s in %s: %s", r.name, env.Name, errCode(r.cells[m.cursorCol].err)))
	default:
		ctx := env.Name + " · " + env.Project
		if env.Protected {
			ctx += " · protected"
		}
		left = m.styles.dim.Render(ctx)
	}
	return m.statusFrame(left, pos)
}

// statusFrame prioritizes the active write over earlier notifications.
func (m Model) statusFrame(context, right string) string {
	left := context
	now := m.deps.Now()
	switch {
	case m.screen == screenReview && (m.review.busy || m.review.err != nil):
		// Keep the review's progress or error visible.
	case m.flash.text != "" && now.Before(m.flash.until):
		if m.flash.isErr {
			left = m.styles.err.Render("✗ " + m.flash.text)
		} else {
			left = m.styles.bold.Render("✓ " + m.flash.text)
		}
	case m.copied != nil:
		secs := max(0, int(m.copied.expires.Sub(now).Round(time.Second)/time.Second))
		left = m.styles.bold.Render("✓ copied "+m.copied.label) + m.styles.dim.Render(fmt.Sprintf(" · clipboard clears in %ds", secs))
	}
	room := m.width - 2 - lipgloss.Width(right) - 1
	return " " + spread(truncate(left, room), right, m.width-2)
}

// footer is the key help: one line of hints that apply now, or the full help
// with a legend after ?.
func (m Model) footer() string {
	if m.filtering {
		return " " + m.filter.View() + "   " + m.help.ShortHelpView(m.keys.filterShortHelp())
	}
	if m.help.ShowAll {
		legend := m.styles.dim.Render("● gap   * protected   vN newest enabled version   age since it was created")
		return indent(m.help.FullHelpView(m.keys.gridFullHelp())) + "\n\n " + legend
	}
	return " " + m.help.ShortHelpView(m.keys.gridShortHelp())
}

func (m Model) emptyText() string {
	switch {
	case m.anyLoading():
		return "loading…"
	case len(m.rows) == 0:
		return "no secrets"
	default:
		return "no secrets match"
	}
}

// errCode returns a status category because upstream descriptions can quote request data.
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

// spread puts left and right at the two ends of a line of width w.
func spread(left, right string, w int) string {
	gap := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right
}

func indent(s string) string {
	return " " + strings.ReplaceAll(s, "\n", "\n ")
}

func pad(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// truncate shortens s to w cells, ending in "…", without breaking ANSI
// styling or wide characters.
func truncate(s string, w int) string { return ansi.Truncate(s, w, "…") }
