package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Columns ────────────────────────────────────────────────────────
//
// The Users, Rooms and Federations lists lay their rows out in columns
// under a header. The first column (the name) takes what the others
// leave; columns that don't fit go, from the right, but never the one
// the list is sorted by.

type col struct {
	title string
	w     int
	right bool // figures
}

const colGap = 2

func fitCols(w int, sorted string, cols ...col) []col {
	for {
		rest := 0
		for _, c := range cols[1:] {
			rest += c.w + colGap
		}
		if w-rest >= 16 || len(cols) == 1 {
			cols[0].w = max(1, w-rest)
			return cols
		}
		drop := len(cols) - 1
		if cols[drop].title == sorted && drop > 1 {
			drop--
		}
		cols = append(cols[:drop], cols[drop+1:]...)
	}
}

// cells lays vals out in cols; one past its width is cut with "…".
func cells(cols []col, vals ...string) string {
	var b strings.Builder
	for i, c := range cols {
		v := ""
		if i < len(vals) {
			v = ansi.Truncate(vals[i], c.w, "…")
		}
		st := lipgloss.NewStyle().Width(c.w)
		if c.right {
			st = st.Align(lipgloss.Right)
		}
		if i > 0 {
			b.WriteString(strings.Repeat(" ", colGap))
		}
		b.WriteString(st.Render(v))
	}
	return b.String()
}

// colHeader is the columns' titles, lit on the one sorted by, in the
// list's two-column margin.
func colHeader(cols []col, sorted string) string {
	titles := make([]string, len(cols))
	for i, c := range cols {
		titles[i] = sFaint.Render(c.title)
		if c.title == sorted {
			titles[i] = sAccent.Render(c.title)
		}
	}
	return "  " + cells(cols, titles...)
}
