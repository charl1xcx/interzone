package ui

import (
	"charm.land/bubbles/v2/table"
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

// tableView draws rows with bubbles' table, h lines with its header, the
// cursor's row picked; id names each row for clicks. The screen keeps
// its own cursor and keys: the table is given the rows in view.
func tableView(cols []col, sorted string, rows [][]string, cursor, h, w int, id func(int) string) string {
	tc := make([]table.Column, len(cols))
	for i, c := range cols {
		t := c.title
		if c.right {
			t = strings.Repeat(" ", max(0, c.w-len(t))) + t
		}
		if c.title == sorted {
			t = sAccent.Render(t)
		}
		tc[i] = table.Column{Title: t, Width: c.w}
	}
	n := max(1, h-2) // the header and its rule
	start := max(0, min(cursor-n/3, len(rows)-n))
	view := make([]table.Row, 0, n)
	for i := start; i < min(len(rows), start+n); i++ {
		r := make(table.Row, len(cols))
		for j := range cols {
			if j < len(rows[i]) {
				r[j] = rows[i][j]
			}
			if cols[j].right {
				r[j] = lipgloss.NewStyle().Width(cols[j].w).Align(lipgloss.Right).Render(r[j])
			}
			if i == cursor {
				r[j] = ansi.Strip(r[j]) // the picked row's own colours
			}
		}
		view = append(view, r)
	}
	pad := lipgloss.NewStyle().PaddingRight(colGap)
	t := table.New(table.WithColumns(tc), table.WithRows(view), table.WithWidth(w), table.WithStyles(table.Styles{
		Header:   pad.Foreground(cFaint).BorderStyle(lipgloss.NormalBorder()).BorderBottom(true).BorderForeground(cFaint),
		Cell:     pad,
		Selected: lipgloss.NewStyle().Background(cPurple).Foreground(cOnAccent).Bold(true),
	}))
	t.SetHeight(min(h, len(view)+2))
	t.SetCursor(cursor - start)
	lines := strings.Split(t.View(), "\n")
	for i := 2; i < len(lines); i++ {
		lines[i] = markRow(id(start+i-2), lines[i], w)
	}
	return strings.Join(lines, "\n")
}
