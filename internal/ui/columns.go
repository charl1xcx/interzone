package ui

import (
	"charm.land/bubbles/v2/table"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Columns ────────────────────────────────────────────────────────
//
// Lists lay their rows out in columns under a header. The column with
// no width (the first, unless another is) takes what the others leave;
// columns that don't fit go, from the right, but never that one or the
// one the list is sorted by.

type col struct {
	title string
	w     int
	right bool // figures
	cell  int  // which of a row's cells it shows: its place before fitCols dropped any
}

const colGap = 2

func fitCols(w int, sorted string, cols ...col) []col {
	cols = slices.Clone(cols)
	for i := range cols {
		cols[i].cell = i
	}
	flex := max(0, slices.IndexFunc(cols, func(c col) bool { return c.w == 0 }))
	for {
		rest := 0
		for i, c := range cols {
			if i != flex {
				rest += c.w + colGap
			}
		}
		drop := len(cols) - 1
		for drop >= 0 && (drop == flex || cols[drop].title == sorted) {
			drop--
		}
		if w-rest >= 16 || drop < 0 {
			cols[flex].w = max(1, w-rest)
			return cols
		}
		cols = slices.Delete(cols, drop, drop+1)
		if drop < flex {
			flex--
		}
	}
}

// cells lays vals out in cols; one past its width is cut with "…".
func cells(cols []col, vals ...string) string {
	var b strings.Builder
	for i, c := range cols {
		v := ""
		if c.cell < len(vals) {
			v = ansi.Truncate(vals[c.cell], c.w, "…")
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
	n := 0
	for _, c := range cols {
		n = max(n, c.cell+1)
	}
	titles := make([]string, n)
	for _, c := range cols {
		titles[c.cell] = sFaint.Render(c.title)
		if c.title == sorted {
			titles[c.cell] = sAccent.Render(c.title)
		}
		titles[c.cell] = mark("col:"+c.title, titles[c.cell])
	}
	return "  " + cells(cols, titles...)
}

// tops are each table's first row in view (keyed by its rows' id and
// columns), kept between frames so the view moves only when the cursor
// leaves it: a click selects a row where it is, without scrolling.
var tops = map[string]int{}

func stickyTop(key string, cursor, n, fit int) int {
	top := max(min(tops[key], cursor), cursor-fit+1)
	top = max(0, min(top, n-fit))
	tops[key] = top
	return top
}

func titles(cols []col) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.title
	}
	return out
}

// tableView draws n rows with bubbles' table, h lines with its header,
// the cursor's row picked; row gives a row's cells and id names it for
// clicks. The screen keeps its own cursor and keys: the table is given
// the rows in view, so only those are drawn.
func tableView(cols []col, sorted string, n int, row func(int) []string, cursor, h, w int, id func(int) string) string {
	tc := make([]table.Column, len(cols))
	for i, c := range cols {
		t := c.title
		if c.right {
			t = strings.Repeat(" ", max(0, c.w-len(t))) + t
		}
		if c.title == sorted {
			t = sAccent.Render(t)
		}
		tc[i] = table.Column{Title: mark("col:"+c.title, t), Width: c.w}
	}
	fit := max(1, h-2) // the header and its rule
	start := stickyTop(id(0)+strings.Join(titles(cols), "|"), cursor, n, fit)
	view := make([]table.Row, 0, fit)
	for i := start; i < min(n, start+fit); i++ {
		cells := row(i)
		r := make(table.Row, len(cols))
		for j := range cols {
			if c := cols[j].cell; c < len(cells) {
				r[j] = cells[c]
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
