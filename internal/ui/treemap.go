package ui

import (
	"cmp"
	"image/color"
	"slices"
	"strconv"
)

// ── Treemap ────────────────────────────────────────────────────────
//
// Media's uploaders (or the servers files are cached from) as tiles, each
// as big as the space it takes: who fills the disk shows at a glance. The
// selected one's tile is lit, and a click on a tile selects it.

type tmItem struct {
	name  string
	bytes int64
	row   int // its index in the list, -1 for the rest put together
}

type tmRect struct{ x, y, w, h float64 }

// squarify lays areas (biggest first, summing to r's area) out in r as
// rectangles kept near square (Bruls, Huizing, van Wijk).
func squarify(areas []float64, r tmRect) []tmRect {
	worst := func(row []float64, side float64) float64 {
		var sum, lo, hi float64 = 0, row[0], row[0]
		for _, a := range row {
			sum, lo, hi = sum+a, min(lo, a), max(hi, a)
		}
		if sum == 0 || lo == 0 {
			return 1e18
		}
		return max(side*side*hi/(sum*sum), sum*sum/(side*side*lo))
	}
	var out []tmRect
	for len(areas) > 0 {
		side := min(r.w, r.h)
		n := 1
		for n < len(areas) && worst(areas[:n+1], side) <= worst(areas[:n], side) {
			n++
		}
		var sum float64
		for _, a := range areas[:n] {
			sum += a
		}
		if r.w >= r.h { // a column down the left
			cw := sum / max(r.h, 1e-9)
			y := r.y
			for _, a := range areas[:n] {
				out = append(out, tmRect{r.x, y, cw, a / max(cw, 1e-9)})
				y += a / max(cw, 1e-9)
			}
			r.x, r.w = r.x+cw, r.w-cw
		} else { // a row along the top
			rh := sum / max(r.w, 1e-9)
			x := r.x
			for _, a := range areas[:n] {
				out = append(out, tmRect{x, r.y, a / max(rh, 1e-9), rh})
				x += a / max(rh, 1e-9)
			}
			r.y, r.h = r.y+rh, r.h-rh
		}
		areas = areas[n:]
	}
	return out
}

// tmMost is how many tiles there are at most; the rest share one.
const tmMost = 14

// treemap is items as tiles in w×h cells, the one at row sel lit.
func treemap(items []tmItem, w, h, sel int) []string {
	items = slices.DeleteFunc(slices.Clone(items), func(it tmItem) bool { return it.bytes <= 0 })
	slices.SortStableFunc(items, func(a, b tmItem) int { return cmp.Compare(b.bytes, a.bytes) })
	if len(items) > tmMost {
		rest := tmItem{row: -1}
		for _, it := range items[tmMost-1:] {
			rest.bytes += it.bytes
		}
		rest.name = strconv.Itoa(len(items)-tmMost+1) + " more"
		items = append(items[:tmMost-1], rest)
	}
	if len(items) == 0 || w < 8 || h < 3 {
		return nil
	}
	var total float64
	for _, it := range items {
		total += float64(it.bytes)
	}
	// Cells are about twice as tall as wide: laid out on half the width,
	// the tiles come out square to the eye.
	vw := float64(w) / 2
	areas := make([]float64, len(items))
	for i, it := range items {
		areas[i] = float64(it.bytes) / total * vw * float64(h)
	}
	grid := make([][]mcell, h)
	for y := range grid {
		grid[y] = make([]mcell, w)
		for x := range grid[y] {
			grid[y][x] = mcell{r: ' '}
		}
	}
	hues := []ac{cPurple, cPink, cMint, cAmber}
	for i, rc := range squarify(areas, tmRect{0, 0, vw, float64(h)}) {
		it := items[i]
		x0, x1 := int(rc.x*2+0.5), int((rc.x+rc.w)*2+0.5)
		y0, y1 := int(rc.y+0.5), int(rc.y+rc.h+0.5)
		if x1-x0 >= 3 {
			x1-- // a gap on the right and below: the tiles part
		}
		if y1-y0 >= 2 {
			y1--
		}
		bg, fg := mix(hues[i%len(hues)], cPanel, 0.5+0.125*float64(i/len(hues)%3)), color.Color(cText)
		bold := false
		switch {
		case it.row == sel:
			bg, bold = mix(hues[i%len(hues)], cPanel, 0.125), true
		case it.row < 0:
			bg, fg = mix(cFaint, cPanel, 0.5), cMuted
		}
		id := ""
		if it.row >= 0 {
			id = "row:" + strconv.Itoa(it.row)
		}
		for y := y0; y < min(y1, h); y++ {
			for x := x0; x < min(x1, w); x++ {
				grid[y][x] = mcell{r: ' ', c: fg, bg: bg, bold: bold, id: id}
			}
		}
		labels := []string{it.name, humanBytes(it.bytes)}
		for k, l := range labels {
			y := y0 + k
			if y >= min(y1, h) || x1-x0 < 4 {
				break
			}
			for j, ch := range []rune(truncate(l, x1-x0-2)) {
				if x := x0 + 1 + j; x < w {
					grid[y][x].r = ch
				}
			}
		}
	}
	out := make([]string, h)
	for y := range grid {
		out[y] = cellLine(grid[y])
	}
	return out
}
