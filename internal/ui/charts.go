package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

// ── Charts ─────────────────────────────────────────────────────────
//
// Small charts for the Federations and Live screens: bars, a ring and a
// line over time, drawn in braille on the map's canvas where they need
// more than whole cells.

// barRow is one bar: a label and its value.
type barRow struct {
	label string
	n     float64
}

// tally counts how many of each label, the most first, the rest past
// top in one "other" row.
func tally(labels []string, top int) []barRow {
	n := map[string]float64{}
	for _, l := range labels {
		n[l]++
	}
	var rows []barRow
	for l, v := range n {
		rows = append(rows, barRow{l, v})
	}
	slices.SortFunc(rows, func(a, b barRow) int { return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.label, b.label)) })
	if len(rows) > top {
		other := barRow{label: "other"}
		for _, r := range rows[top-1:] {
			other.n += r.n
		}
		rows = append(rows[:top-1], other)
	}
	return rows
}

// bars draws rows as horizontal bars w wide under a title.
func bars(title string, rows []barRow, w int, col ac) []string {
	out := []string{sSub.Render(title)}
	if len(rows) == 0 {
		return append(out, sFaint.Render("nothing yet"))
	}
	top, lw := 0.0, 0
	for _, r := range rows {
		top, lw = math.Max(top, r.n), max(lw, len([]rune(r.label)))
	}
	lw = min(lw, max(4, w/3))
	bw := max(4, w-lw-7)
	st := lipgloss.NewStyle().Foreground(col)
	for _, r := range rows {
		// Three-quarter-height blocks leave a gap between rows.
		bar := strings.Repeat("▆", max(1, int(math.Round(r.n/math.Max(top, 1)*float64(bw)))))
		label := sMuted.Render(fmt.Sprintf("%-*s ", lw, truncate(r.label, lw)))
		out = append(out, truncate(label+st.Render(bar)+" "+sTitle.Render(fmt.Sprintf("%.0f", r.n)), w))
	}
	return out
}

// ringPart is a share of a ring chart.
type ringPart struct {
	label string
	n     int
	col   ac
}

// ring draws a ring h rows tall, its parts going round clockwise from the
// top, the total in the middle and a legend beside it, w wide in all.
func ring(parts []ringPart, what string, w, h int) []string {
	h = max(4, h)
	cw := min(2*h, w/2) // a cell is about twice as tall as wide
	c := newMapCanvas(cw, h, false)
	total := 0
	for _, p := range parts {
		total += p.n
	}
	cx, cy := float64(cw), float64(2*h) // the middle, in dots
	outer := math.Min(cx, cy) - 0.5
	inner := outer * 0.6
	faint := c.style(cFaint, false)
	styles := make([]int, len(parts))
	for i, p := range parts {
		styles[i] = c.style(p.col, false)
	}
	for y := range 4 * h {
		for x := range 2 * cw {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			if d := math.Hypot(dx, dy); d > outer || d < inner {
				continue
			}
			st := faint
			if total > 0 {
				at := math.Mod(math.Atan2(dx, -dy)/(2*math.Pi)+1, 1) * float64(total) // clockwise from the top
				sum := 0.0
				for i, p := range parts {
					if sum += float64(p.n); at < sum {
						st = styles[i]
						break
					}
				}
			}
			c.dot(x, y, layerFill, st)
		}
	}
	mid := fmt.Sprint(total)
	c.put(cw/2-len(mid)/2, h/2, mid, layerText, c.style(cText, true))
	rows := c.render()
	var legend []string
	legend = append(legend, sSub.Render(what))
	for _, p := range parts {
		pct := 0
		if total > 0 {
			pct = int(math.Round(100 * float64(p.n) / float64(total)))
		}
		legend = append(legend, lipgloss.NewStyle().Foreground(p.col).Render("●")+" "+sTitle.Render(fmt.Sprint(p.n))+sMuted.Render(fmt.Sprintf(" %s  %d%%", p.label, pct)))
	}
	top := max(0, (h-len(legend))/2)
	for i, l := range legend {
		if top+i < len(rows) {
			rows[top+i] += "  " + truncate(l, max(0, w-cw-2))
		}
	}
	return rows
}

// lineChart draws vals, oldest first, as a filled line w×h under a
// title, scaled to the largest.
func lineChart(title string, vals []float64, w, h int, col ac) []string {
	h = max(2, h-1)
	c := newMapCanvas(w, h, false)
	top := 0.0
	for _, v := range vals {
		top = math.Max(top, v)
	}
	head := sSub.Render(title) + sMuted.Render(fmt.Sprintf("  up to %.0f", math.Ceil(top)))
	line, fill := c.style(col, true), c.style(mix(col, cFaint, 0.7), false)
	base := c.style(cFaint, false)
	dw, dh := 2*w, 4*h
	at := func(x int) float64 { // the value under dot column x
		if len(vals) == 0 {
			return 0
		}
		f := float64(x) / float64(max(1, dw-1)) * float64(len(vals)-1)
		i := int(f)
		if i+1 >= len(vals) {
			return vals[len(vals)-1]
		}
		return vals[i] + (vals[i+1]-vals[i])*(f-float64(i))
	}
	prev := -1
	for x := range dw {
		c.dot(x, dh-1, layerGrid, base)
		y := dh - 1
		if top > 0 {
			y = dh - 1 - int(math.Round(at(x)/top*float64(dh-2)))
		}
		for yy := y + 1; yy < dh-1; yy += 2 {
			c.dot(x, yy, layerFill, fill)
		}
		if prev >= 0 { // join to the last column so steep rises stay one line
			for yy := min(prev, y); yy <= max(prev, y); yy++ {
				c.dot(x, yy, layerLink, line)
			}
		}
		c.dot(x, y, layerLink, line)
		prev = y
	}
	return append([]string{truncate(head, w)}, c.render()...)
}

// beside puts two columns of lines side by side, the left one half wide.
func beside(left, right []string, half int) []string {
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = l + strings.Repeat(" ", max(0, half-lipgloss.Width(l))) + "  " + r
	}
	return out
}

// box cuts and pads lines to exactly w wide, and at most h of them.
func box(lines []string, w, h int) []string {
	lines = lines[:min(len(lines), max(h, 0))]
	for i, l := range lines {
		l = truncate(l, w)
		lines[i] = l + strings.Repeat(" ", max(0, w-lipgloss.Width(l)))
	}
	return lines
}

// sum adds vals up.
func sum(vals []float64) float64 {
	t := 0.0
	for _, v := range vals {
		t += v
	}
	return t
}
