package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"interzone/internal/deploy"
)

// roomBubbles draws each room as a circle, its area its disk use, its
// colour how lately it was active (bright today, faint after a year), the
// biggest in the middle; a click on one picks it in the list.
func roomBubbles(rooms []deploy.Room, cursor, w, h int) []string {
	p := newPlot(w, h-1)
	W, H := float64(2*w), float64(4*(h-1)) // dots, which are square on screen
	order := heaviest(rooms)
	order = order[:min(len(order), 200)] // shortcut: the 200 biggest, enough for a screen
	radii := bubbleRadii(rooms, order, W, H)
	key := fmt.Sprint(w, h, radii) // the layout is only these
	if bubbleMemo.key != key {
		bubbleMemo.key, bubbleMemo.at = key, bubbleLayout(order, radii, W, H)
	}
	now := time.Now()
	shown := 0
	for k, i := range order {
		at := bubbleMemo.at[k]
		if at.r == 0 {
			continue // no room left on screen
		}
		shown++
		r := rooms[i]
		c := heat(r, now)
		if i == cursor {
			c = cPink
		}
		p.disc(at.x, at.y, at.r, c, "row:"+fmt.Sprint(i))
		if name := r.Title(); at.r >= 4 { // name the ones big enough to hold it
			name = truncate(name, int(at.r))
			p.label(int(at.x/2)-len([]rune(name))/2, int(at.y/4), name, cText)
		}
	}
	legend := sMuted.Render("size: disk use, log scale   ") + heatLegend() + sMuted.Render(fmt.Sprintf("   %d of %d shown · click one to pick it", shown, len(rooms)))
	return append(strings.Split(p.String(), "\n"), truncateANSI(legend, w))
}

type circle struct{ x, y, r float64 }

// bubbleMemo is the last layout, so moving the cursor doesn't redo it.
var bubbleMemo struct {
	key string
	at  []circle
}

// bubbleLayout packs circles of radii, biggest first, as near the middle
// of W×H as they fit; r 0 for one that doesn't.
func bubbleLayout(order []int, radii []float64, W, H float64) []circle {
	out := make([]circle, len(order))
	var placed []circle
	// gap is, at each dot, how far the nearest bubble's edge is (exact
	// within reach of the biggest), so most spots are turned down at a look.
	gw, gh := int(W)+1, int(H)+1
	gap := make([]float64, gw*gh)
	for i := range gap {
		gap[i] = math.Inf(1)
	}
	reach := 3.0
	if len(radii) > 0 {
		reach += radii[0]
	}
	fits := func(c circle) bool {
		if c.x-c.r < 0 || c.x+c.r > W-1 || c.y-c.r < 0 || c.y+c.r > H-1 {
			return false
		}
		if gap[int(c.y+0.5)*gw+int(c.x+0.5)] < c.r+1.5-0.71 { // a dot's half-diagonal off at most
			return false
		}
		for _, o := range placed {
			if math.Hypot(c.x-o.x, c.y-o.y) < c.r+o.r+1.5 {
				return false
			}
		}
		return true
	}
	failed := math.Inf(1) // the smallest radius that found no place: none as big will
	for k := range order {
		rad := radii[k]
		if rad >= failed {
			continue
		}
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
			failed = rad
			continue
		}
		placed = append(placed, *at)
		out[k] = *at
		for y := max(0, int(at.y-at.r-reach)); y < min(gh, int(at.y+at.r+reach)+1); y++ {
			for x := max(0, int(at.x-at.r-reach)); x < min(gw, int(at.x+at.r+reach)+1); x++ {
				gap[y*gw+x] = math.Min(gap[y*gw+x], math.Hypot(float64(x)-at.x, float64(y)-at.y)-at.r)
			}
		}
	}
	return out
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
