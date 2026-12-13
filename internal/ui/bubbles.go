package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"interzone/internal/deploy"
)

// roomBubbles draws each room as a circle, its area its disk use, its
// colour how lately it was active (bright today, faint after a year), the
// biggest in the middle; a click on one picks it in the list.
func roomBubbles(rooms []deploy.Room, cursor, w, h int) []string {
	p := newPlot(w, h-1)
	W, H := float64(2*w), float64(4*(h-1)) // dots, which are square on screen
	order := make([]int, len(rooms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return int(min(1, max(-1, rooms[b].Bytes()-rooms[a].Bytes()))) })
	order = order[:min(len(order), 200)] // shortcut: the 200 biggest, enough for a screen
	radii := bubbleRadii(rooms, order, W, H)
	type circle struct{ x, y, r float64 }
	var placed []circle
	fits := func(c circle) bool {
		if c.x-c.r < 0 || c.x+c.r > W-1 || c.y-c.r < 0 || c.y+c.r > H-1 {
			return false
		}
		for _, o := range placed {
			if math.Hypot(c.x-o.x, c.y-o.y) < c.r+o.r+1.5 {
				return false
			}
		}
		return true
	}
	now := time.Now()
	for k, i := range order {
		r := rooms[i]
		rad := radii[k]
		var at *circle
		for d := 0.0; d < math.Max(W, H) && at == nil; d += 1 {
			n := max(1, int(2*math.Pi*d/1.5))
			for a := range n {
				t := 2 * math.Pi * float64(a) / float64(n)
				c := circle{W/2 + d*math.Cos(t), H/2 + d*math.Sin(t), rad}
				if fits(c) {
					at = &c
					break
				}
			}
		}
		if at == nil {
			continue // no room left on screen
		}
		placed = append(placed, *at)
		c := shade(0.15)
		if !r.Active.IsZero() {
			days := max(0, now.Sub(r.Active).Hours()/24)
			c = shade(1 - 0.85*math.Min(1, math.Log1p(days)/math.Log1p(365)))
		}
		if i == cursor {
			c = cPink
		}
		p.disc(at.x, at.y, at.r, c, "row:"+fmt.Sprint(i))
		if name := r.Title(); at.r >= 4 { // name the ones big enough to hold it
			name = truncate(name, int(at.r))
			p.label(int(at.x/2)-len([]rune(name))/2, int(at.y/4), name, cText)
		}
	}
	dot := func(c color.Color, s string) string {
		return lipgloss.NewStyle().Foreground(c).Render("●") + sMuted.Render(" "+s)
	}
	legend := sMuted.Render("size: disk use, log scale   ") + dot(shade(1), "active today  ") + dot(shade(0.15), "a year ago or more") + sMuted.Render(fmt.Sprintf("   %d of %d shown · click one to pick it", len(placed), len(rooms)))
	return append(strings.Split(p.String(), "\n"), truncateANSI(legend, w))
}

// bubbleRadii is each ordered room's radius in dots, on a log scale of its
// disk use, so a heavier room is always visibly bigger: 1.5 dots for an
// empty room, up to as big as lets them all fit for the heaviest.
func bubbleRadii(rooms []deploy.Room, order []int, W, H float64) []float64 {
	const rmin = 1.5
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, i := range order {
		if b := float64(rooms[i].Bytes()); b > 0 {
			lo, hi = math.Min(lo, math.Log(b)), math.Max(hi, math.Log(b))
		}
	}
	radii := make([]float64, len(order))
	for rmax := math.Min(W, H)/2 - 1; ; rmax *= 0.92 {
		area := 0.0
		for k, i := range order {
			radii[k] = rmin
			if b := float64(rooms[i].Bytes()); b > 0 {
				t := 1.0 // one size of room: all as big as they can be
				if hi > lo {
					t = 0.2 + 0.8*(math.Log(b)-lo)/(hi-lo) // the lightest still bigger than an empty room
				}
				radii[k] = rmin + t*(max(rmin, rmax)-rmin)
			}
			area += math.Pi * (radii[k] + 1) * (radii[k] + 1)
		}
		if area < 0.4*W*H || rmax < rmin+3 { // packing circles fills well under half
			return radii
		}
	}
}
