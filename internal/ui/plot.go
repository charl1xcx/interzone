package ui

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

// plot is a w×h-cell braille canvas, 2×4 dots a cell, for charts and
// diagrams: each cell takes the colour of what was drawn in it last,
// text can go over the dots, and a cell can carry a click id.
type plot struct {
	w, h  int
	bits  []uint8
	color []color.Color
	text  []rune
	id    []string
}

func newPlot(w, h int) *plot {
	w, h = max(1, w), max(1, h)
	return &plot{w: w, h: h, bits: make([]uint8, w*h), color: make([]color.Color, w*h), text: make([]rune, w*h), id: make([]string, w*h)}
}

// dot sets the dot at x, y (in dots, 2w×4h).
func (p *plot) dot(x, y int, c color.Color) {
	if x < 0 || y < 0 || x >= 2*p.w || y >= 4*p.h {
		return
	}
	i := (y/4)*p.w + x/2
	p.bits[i] |= brailleBit[y%4][x%2]
	p.color[i] = c
}

// line draws between two dots, every step'th dot.
func (p *plot) line(x0, y0, x1, y1 float64, step int, c color.Color) {
	n := int(max(math.Abs(x1-x0), math.Abs(y1-y0)))
	for i := 0; i <= n; i += max(1, step) {
		t := 0.0
		if n > 0 {
			t = float64(i) / float64(n)
		}
		p.dot(int(x0+(x1-x0)*t+0.5), int(y0+(y1-y0)*t+0.5), c)
	}
}

// disc fills a circle of r dots around cx, cy, its cells clicking as id.
func (p *plot) disc(cx, cy, r float64, c color.Color, id string) {
	for y := int(cy - r); y <= int(cy+r); y++ {
		for x := int(cx - r); x <= int(cx+r); x++ {
			if dx, dy := float64(x)-cx, float64(y)-cy; dx*dx+dy*dy <= r*r {
				p.dot(x, y, c)
				if x >= 0 && y >= 0 && x < 2*p.w && y < 4*p.h && id != "" {
					p.id[(y/4)*p.w+x/2] = id
				}
			}
		}
	}
}

// label writes s from cell cx, cy, cut at the edge.
func (p *plot) label(cx, cy int, s string, c color.Color) {
	if cy < 0 || cy >= p.h {
		return
	}
	for _, r := range s {
		if cx >= 0 && cx < p.w {
			p.text[cy*p.w+cx], p.color[cy*p.w+cx] = r, c
		}
		cx++
	}
}

func (p *plot) String() string {
	lines := make([]string, p.h)
	for y := range p.h {
		var b, run, seg strings.Builder
		runID := ""
		var segColor color.Color
		paint := func() { // one colour run in one style, so a name stays one piece for visualRTL
			if seg.Len() > 0 {
				run.WriteString(lipgloss.NewStyle().Foreground(segColor).Render(seg.String()))
				seg.Reset()
			}
		}
		flush := func() {
			paint()
			if runID != "" {
				b.WriteString(mark(runID, run.String()))
			} else {
				b.WriteString(run.String())
			}
			run.Reset()
		}
		for x := range p.w {
			i := y*p.w + x
			if p.id[i] != runID {
				flush()
				runID = p.id[i]
			}
			ch := rune(0x2800 + int(p.bits[i]))
			if p.text[i] != 0 {
				ch = p.text[i]
			}
			if ch == 0x2800 {
				paint()
				run.WriteRune(' ')
				continue
			}
			if segColor != p.color[i] {
				paint()
				segColor = p.color[i]
			}
			seg.WriteRune(ch)
		}
		flush()
		lines[y] = b.String()
	}
	return strings.Join(lines, "\n")
}
