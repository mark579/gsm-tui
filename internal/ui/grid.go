package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mark579/gsm-tui/internal/gsm"
)

// envState is what is known about one environment's column.
type envState struct {
	loading bool
	err     error
	secrets map[string]gsm.Secret
}

type cellKind int

const (
	cellUnknown   cellKind = iota // column still loading or failed to list
	cellMissing                   // secret does not exist in this environment
	cellNoEnabled                 // secret exists but has no enabled version
	cellPresent                   // has a latest enabled version
	cellError                     // secret listed, its versions could not be
)

type cell struct {
	kind    cellKind
	version gsm.Version
	err     error
}

// gap reports whether the cell is a hole a consumer would fall into: no
// secret, or a secret with nothing enabled for "latest" to resolve to.
func (c cell) gap() bool { return c.kind == cellMissing || c.kind == cellNoEnabled }

type row struct {
	name    string
	cells   []cell
	flagged bool
}

// buildRows joins every environment's secrets by name, sorted by name.
func buildRows(envs []envState) []row {
	names := map[string]bool{}
	for _, e := range envs {
		for n := range e.secrets {
			names[n] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	rows := make([]row, len(sorted))
	for i, name := range sorted {
		r := row{name: name, cells: make([]cell, len(envs))}
		for j, e := range envs {
			r.cells[j] = cellFor(e, name)
			r.flagged = r.flagged || r.cells[j].gap()
		}
		rows[i] = r
	}
	return rows
}

func cellFor(e envState, name string) cell {
	if e.loading || e.err != nil {
		return cell{kind: cellUnknown}
	}
	s, ok := e.secrets[name]
	switch {
	case !ok:
		return cell{kind: cellMissing}
	case s.Err != nil:
		return cell{kind: cellError, err: s.Err}
	case s.Latest == nil:
		return cell{kind: cellNoEnabled}
	default:
		return cell{kind: cellPresent, version: *s.Latest}
	}
}

// filterRows keeps rows whose name contains query, case-insensitively, and
// with gapsOnly only flagged rows.
func filterRows(rows []row, query string, gapsOnly bool) []row {
	if query == "" && !gapsOnly {
		return rows
	}
	q := strings.ToLower(query)
	var out []row
	for _, r := range rows {
		if gapsOnly && !r.flagged {
			continue
		}
		if strings.Contains(strings.ToLower(r.name), q) {
			out = append(out, r)
		}
	}
	return out
}

// colWindow returns the first visible environment column when only fit of n
// columns fit, moving the previous first column (offset) as little as needed
// to keep cursor visible.
func colWindow(n, fit, cursor, offset int) int {
	fit = max(1, min(fit, n))
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+fit {
		offset = cursor - fit + 1
	}
	return max(0, min(offset, n-fit))
}

// age formats a duration the way the grid shows it: 5m, 3h, 12d.
func age(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(0, int(d/time.Minute)))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}
