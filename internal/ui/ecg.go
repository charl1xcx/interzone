package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"time"

	"interzone/internal/deploy"
)

// ── Heartbeat ──────────────────────────────────────────────────────
//
// The Dashboard draws the server's health checks, one a minute, as a
// monitor's trace: a beat for each answer, taller the slower it came,
// a flat red stretch for each that got none. A sweep runs across it as on
// a ward's screen; behind it the trace is bright, ahead it fades.

type pulse struct {
	took time.Duration
	up   bool
}

// pulses are the last health checks, oldest first, for the Dashboard.
var pulses []pulse

const pulsesKept = 60

func notePulse(h *deploy.Health) {
	if h == nil {
		return
	}
	pulses = append(pulses, pulse{h.Took, h.Up})
	pulses = pulses[max(0, len(pulses)-pulsesKept):]
}

// beatW is a beat's width in dots; ecgRows its height in cells.
const (
	beatW   = 10
	ecgRows = 4
	sweepOf = 6 * time.Second // the sweep's time across
)

// ecgTrace is the last checks as a trace w cells wide; still, it has no
// sweep.
func ecgTrace(ps []pulse, w int, still bool) string {
	p := newPlot(w, ecgRows)
	dw, dh := 2*w, 4*ecgRows
	base := float64(dh - 3)
	n := min(len(ps), dw/beatW)
	ps = ps[len(ps)-n:]
	var top time.Duration = 1
	for _, b := range ps {
		top = max(top, b.took)
	}
	sweep := -1.0
	if !still {
		sweep = math.Mod(animT()/10/sweepOf.Seconds(), 1) * float64(dw)
	}
	ink := func(x float64, c ac) color.Color { // bright behind the sweep, faded ahead of it
		if sweep < 0 || x <= sweep {
			return c
		}
		return mix(c, cPanel, 0.5)
	}
	type pt struct{ x, y float64 }
	var trace []pt
	var colors []ac
	add := func(x, y float64, c ac) { trace, colors = append(trace, pt{x, y}), append(colors, c) }
	start := float64(dw - n*beatW) // the newest beat at the right
	add(0, base, cFaint)
	add(start, base, cFaint)
	for i, b := range ps {
		x0 := start + float64(i*beatW)
		if !b.up {
			add(x0+beatW, base, cRed)
			continue
		}
		a := base/2 + (base/2-1)*float64(b.took)/float64(top) // taller, slower
		c := cMint
		if b.took > 800*time.Millisecond {
			c = cAmber
		}
		for _, d := range [][2]float64{{1, 0}, {2, -1}, {3, 0}, {4, 1}, {5, -a}, {6, 2}, {7, 0}, {8, -1}, {10, 0}} {
			add(x0+d[0], base+d[1], c)
		}
	}
	for i := 1; i < len(trace); i++ {
		from, to := trace[i-1], trace[i]
		if sweep >= 0 && to.x > sweep && to.x < sweep+3 { // the sweep's gap
			continue
		}
		p.line(from.x, from.y, to.x, to.y, 1, ink(to.x, colors[i]))
	}
	return p.String()
}

// heartCard is the Dashboard's heartbeat card, "" before two checks.
func heartCard(w int, still bool) string {
	if len(pulses) < 2 {
		return ""
	}
	last := pulses[len(pulses)-1]
	missed := 0
	for _, b := range pulses {
		if !b.up {
			missed++
		}
	}
	note := sMuted.Render(fmt.Sprintf("a beat a minute, the last %d", len(pulses)))
	if last.up {
		note += sMuted.Render(" · now ") + sTitle.Render(fmt.Sprintf("%dms", last.took.Milliseconds()))
	} else {
		note += sMuted.Render(" · now ") + sBad.Render("no answer")
	}
	if missed > 0 {
		note += sMuted.Render(" · ") + sBad.Render(fmt.Sprintf("%d missed", missed))
	}
	ms := make([]int64, 0, len(pulses))
	for _, b := range pulses {
		if b.up {
			ms = append(ms, b.took.Milliseconds())
		}
	}
	if len(ms) > 0 {
		note += sFaint.Render(fmt.Sprintf(" · fastest %dms, slowest %dms", slices.Min(ms), slices.Max(ms)))
	}
	border := color.Color(cFaint)
	if !last.up {
		border = cRed
	}
	return card("Heartbeat", []string{ecgTrace(pulses, w-4, still), note}, w, 0, border)
}
