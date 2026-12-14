package ui

import (
	"charm.land/bubbles/v2/table"
	"slices"
	"strconv"
	"strings"
	"time"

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
	off   bool // hidden until C's picker shows it
	asked bool // C's picker showed it: dropped for room last
}

const colGap = 2

func fitCols(w int, sorted string, cols ...col) []col {
	cols = slices.Clone(cols)
	for i := range cols {
		cols[i].cell = i
	}
	return fit(w, sorted, cols)
}

// shownCols is fitCols with the columns C's picker hid on screen left out.
// The first, the rows' name, always stays.
func shownCols(screen string, w int, sorted string, cols ...col) []col {
	var keep []col
	for i, c := range cols {
		c.cell = i
		if i == 0 || colShown(screen, c) {
			c.asked = colPrefs["col:"+screen+":"+c.title] == 1
			keep = append(keep, c)
		}
	}
	return fit(w, sorted, keep)
}

// colShown is whether a column is shown: as C's picker left it, else
// unless it's one of the extra ones.
func colShown(screen string, c col) bool {
	if colPrefs == nil {
		colPrefs = viewPrefs()
	}
	switch colPrefs["col:"+screen+":"+c.title] {
	case 1:
		return true
	case 2:
		return false
	}
	return !c.off
}

// colPrefs are the view settings, read once a frame: colShown asks for
// every column of every row.
var colPrefs map[string]int

func fit(w int, sorted string, cols []col) []col {
	flex := max(0, slices.IndexFunc(cols, func(c col) bool { return c.w == 0 }))
	for {
		rest := 0
		for i, c := range cols {
			if i != flex {
				rest += c.w + colGap
			}
		}
		drop := -1 // the rightmost that may go, one C's picker asked for only if no other
		for i := len(cols) - 1; i >= 0; i-- {
			if i != flex && cols[i].title != sorted && (drop < 0 || cols[drop].asked && !cols[i].asked) {
				drop = i
			}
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
		if c.title == strings.TrimPrefix(sorted, revMark) {
			titles[c.cell] = sAccent.Render(sorted)
		}
		titles[c.cell] = mark("col:"+c.title, titles[c.cell])
	}
	return "  " + cells(cols, titles...)
}

// tops are each table's first row in view (keyed by its rows' id and
// columns) and its cursor then, kept between frames so the view moves only
// when the cursor moves out of it: a click selects a row where it is, and
// the wheel or the scrollbar scrolls the view without touching the cursor.
var tops = map[string]viewAt{}

type viewAt struct{ top, cursor int }

func stickyTop(key string, cursor, n, fit int) int {
	v, seen := tops[key]
	top := v.top
	if !seen || v.cursor != cursor {
		top = max(min(top, cursor), cursor-fit+1)
	}
	top = max(0, min(top, n-fit))
	tops[key] = viewAt{top, cursor}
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
		t, lit := c.title, c.title == strings.TrimPrefix(sorted, revMark)
		if lit {
			t = sorted
		}
		if c.right {
			t = strings.Repeat(" ", max(0, c.w-lipgloss.Width(t))) + t
		}
		if lit {
			t = sAccent.Render(t)
		}
		tc[i] = table.Column{Title: mark("col:"+c.title, t), Width: c.w}
	}
	fit := max(1, h-2) // the header and its rule
	key := id(0) + strings.Join(titles(cols), "|")
	start := stickyTop(key, cursor, n, fit)
	bar := n > fit && fit >= 3 && w > 20 // more rows than fit: a scrollbar on the right
	if bar {
		w--
	}
	// The rows are laid out here as bubbles' table would, cell by cell:
	// its two lipgloss styles a cell measured each one over and over, a
	// third of a frame on Users.
	gap := strings.Repeat(" ", colGap)
	rows := make([]string, 0, fit)
	for i := start; i < min(n, start+fit); i++ {
		cells := row(i)
		var b strings.Builder
		for _, c := range cols {
			if c.w <= 0 {
				continue
			}
			v := ""
			if c.cell < len(cells) {
				v = strings.ReplaceAll(cells[c.cell], "\n", "")
			}
			vw := ansi.StringWidth(v)
			if c.right && vw < c.w {
				v, vw = strings.Repeat(" ", c.w-vw)+v, c.w
			}
			if vw > c.w {
				v = ansi.Truncate(v, c.w, "…")
				vw = ansi.StringWidth(v)
			}
			v += strings.Repeat(" ", max(0, c.w-vw))
			if i == cursor {
				v = onPick(v) // its colours kept, on the tint
			}
			b.WriteString(v + gap)
		}
		r := b.String()
		if i == cursor {
			r = lipgloss.NewStyle().Background(cPick).Foreground(cText).Bold(true).Render(r)
		}
		rows = append(rows, r)
	}
	header := lipgloss.NewStyle().PaddingRight(colGap).Foreground(cFaint).BorderStyle(lipgloss.NormalBorder()).BorderBottom(true).BorderForeground(cFaint)
	heads := make([]string, 0, len(tc))
	for _, c := range tc {
		if c.Width > 0 {
			heads = append(heads, header.Render(lipgloss.NewStyle().Width(c.Width).MaxWidth(c.Width).Inline(true).Render(ansi.Truncate(c.Title, c.Width, "…"))))
		}
	}
	body := lipgloss.NewStyle().Width(w).Height(len(rows)).Render(strings.Join(rows, "\n")) // as the table's viewport: each line padded to w
	lines := append(strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, heads...), "\n"), strings.Split(body, "\n")...)
	for i := 2; i < len(lines); i++ {
		lines[i] = markRow(id(start+i-2), lines[i], w)
	}
	if bar {
		lastBar = scrollbar{n: n, fit: fit, h: len(lines) - 2, key: key}
		thumb, at := lastBar.thumb(start)
		lines[0] = truncateANSI(lines[0], w) + " " // cut first: the header and rule can be wider than the rows
		lines[1] = truncateANSI(lines[1], w) + sFaint.Render("─")
		for i := 2; i < len(lines); i++ {
			c := sFaint.Render("│")
			if k := i - 2; k >= at && k < at+thumb {
				c = sAccent.Render("┃")
			}
			lines[i] += mark("sbar:"+strconv.Itoa(i-2), c)
		}
	}
	return strings.Join(lines, "\n")
}

// scrollbar is the last list drawn with a bar: a click or drag on it
// moves that list's cursor (mouse.go).
type scrollbar struct {
	n, fit, h int    // rows, rows in view, the bar's lines
	key       string // its view in tops
}

var lastBar scrollbar

// thumb is the thumb's length and first line with the view at top.
func (b scrollbar) thumb(top int) (size, at int) {
	size = max(1, b.h*b.fit/b.n)
	return size, (top*(b.h-size) + (b.n-b.fit)/2) / max(1, b.n-b.fit)
}

// scrollTo puts the view's first row at top, the cursor left where it is.
func (b scrollbar) scrollTo(top int) {
	v := tops[b.key]
	tops[b.key] = viewAt{max(0, min(top, b.n-b.fit)), v.cursor}
}

// onPick keeps the picked row's tint through a cell's own colours: each
// reset in it would end the row's background, so the tint follows it.
func onPick(s string) string {
	bg, _, _ := strings.Cut(lipgloss.NewStyle().Background(cPick).Render("x"), "x")
	if bg == "" { // no colours: --plain, or a terminal without
		return s
	}
	return strings.NewReplacer("\x1b[m", "\x1b[m"+bg, "\x1b[0m", "\x1b[0m"+bg).Replace(s)
}

// revMark marks the title of a column sorted the other way round.
const revMark = "↑"

// sortedTitle is the title the header lights: marked when reversed.
func sortedTitle(title string, rev bool) string {
	if rev {
		return revMark + title
	}
	return title
}

// textOrder orders text A to Z, case aside, the blank last.
func textOrder(a, b string) int {
	if (a == "") != (b == "") {
		return map[bool]int{true: 1, false: -1}[a == ""]
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

// timeOrder orders times newest first, unknown (zero) last.
func timeOrder(a, b time.Time) int {
	if a.IsZero() != b.IsZero() {
		return map[bool]int{true: 1, false: -1}[a.IsZero()]
	}
	return b.Compare(a)
}
