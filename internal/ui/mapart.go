package ui

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// ── The maps' finer touches ────────────────────────────────────────
//
// Night falls on the world map where it's night now; a light runs along
// the coasts; this server's beacon beats faster the busier it is; a link
// to a server that fails flickers with lightning; one server can hold the
// focus, the rest dimmed; and left alone, the map tours the busiest.
// Whatever moves is still on the first frame, under --plain and with
// INTERZONE_MOTION=off (still()).

// sunAt is where the sun is overhead at t, in degrees: near enough for
// shading the night (no equation of time).
func sunAt(t time.Time) (lon, lat float64) {
	t = t.UTC()
	day := float64(t.YearDay()) + float64(t.Hour())/24
	lat = -23.44 * math.Cos(2*math.Pi/365*(day+10))
	lon = (12 - float64(t.Hour()) - float64(t.Minute())/60) * 15
	return lon, lat
}

// daylight is the sun's height at lon, lat over the horizon, -1 to 1: under
// 0 it's night.
func daylight(lon, lat, sunLon, sunLat float64) float64 {
	r := math.Pi / 180
	return math.Sin(lat*r)*math.Sin(sunLat*r) + math.Cos(lat*r)*math.Cos(sunLat*r)*math.Cos((lon-sunLon)*r)
}

// night darkens the land where the sun is down, dusk between.
func (c *mapCanvas) night(now time.Time) {
	sLon, sLat := sunAt(now)
	dark := map[int]int{} // a style, by the one it darkens
	for i := range c.cells {
		cell := &c.cells[i]
		if cell.bits == 0 || cell.text != "" || cell.layer > layerBorder {
			continue
		}
		lon, lat := c.unproject(float64(i%c.w*2)+1, float64(i/c.w*4)+2)
		d := daylight(lon, lat, sLon, sLat)
		band := 0 // day: a little brighter
		switch {
		case d < -0.1:
			band = 2 // night
		case d < 0.05:
			band = 1 // dusk
		}
		k := cell.style*3 + band
		st, ok := dark[k]
		if !ok {
			fg := c.palette[cell.style].GetForeground()
			col := ac{}
			if a, ok := fg.(ac); ok {
				col = a
			} else {
				col = cFaint
			}
			st = c.style([]ac{mix(col, cText, 0.25), mix(col, cAmber, 0.25), mix(col, cPanel, 0.625)}[band], false)
			dark[k] = st
		}
		cell.style = st
	}
}

// isNight says whether a dot is on the night side now.
func (c *mapCanvas) isNight(x, y float64, now time.Time) bool {
	lon, lat := c.unproject(x, y)
	sLon, sLat := sunAt(now)
	return daylight(lon, lat, sLon, sLat) < 0
}

// shimmer runs a soft light along the coasts and borders, west to east.
func (c *mapCanvas) shimmer(phase float64) {
	if still() {
		return
	}
	span := float64(c.w + 30)
	at := math.Mod(phase/14, 1)*span - 15 // a pass every 14 seconds
	for i := range c.cells {
		cell := &c.cells[i]
		if cell.text != "" || cell.bits == 0 || cell.layer != layerNeighbour && cell.layer != layerBorder {
			continue
		}
		x, y := float64(i%c.w), float64(i/c.w)
		if d := math.Abs(x - at - y*0.6); d < 4 {
			cell.style = c.style(mix(cMuted, cText, 0.55*(1-d/4)), false)
		}
	}
}

// beacon is two rings beating out from this server, quicker the busier.
func (c *mapCanvas) beacon(x, y, busy, phase float64) {
	if still() {
		return
	}
	every := 2.6 / (1 + 2*busy)
	for k := range 2 {
		t := math.Mod(phase/every+float64(k)/2, 1)
		r := 3 + 11*t
		st := c.style(mix(cPurple, cFaint, 0.6*t), t < 0.3)
		for a := 0.0; a < 2*math.Pi; a += 2 / r {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r*0.9, layerSonar, st)
		}
	}
}

// lightning flickers a jagged bolt along a failing link, a moment every
// few seconds, each server at its own time.
func (c *mapCanvas) lightning(x0, y0, x1, y1, phase float64, seed string) {
	if still() {
		return
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	off := float64(h.Sum32()%1000) / 1000 * 3
	beat := math.Floor((phase + off) / 3)
	if math.Mod(phase+off, 3) > 0.45 {
		return
	}
	d := math.Max(1, math.Hypot(x1-x0, y1-y0))
	nx, ny := -(y1-y0)/d, (x1-x0)/d
	const n = 9
	px, py := x0, y0
	st := c.style(mix(cRed, cText, 0.3), true)
	for i := 1; i <= n; i++ {
		x, y := c.arc(x0, y0, x1, y1, float64(i)/n)
		if i < n {
			h.Reset()
			_, _ = h.Write(fmt.Appendf(nil, "%s %v %d", seed, beat, i))
			j := (float64(h.Sum32()%1000)/1000 - 0.5) * 7
			x, y = x+nx*j, y+ny*j
		}
		c.line(px, py, x, y, 1, layerPulseOut, st)
		px, py = x, y
	}
}

// touring is on while the map, left alone, fills the pane and shows the
// busiest places in turn (anim.go starts it, a key ends it); tourWas is
// mapFull before.
var (
	touring bool
	tourWas string
)

const (
	tourAfter = time.Minute // of no keys
	tourEach  = 6.0         // seconds a server
)

// wave is one line of a flowing wave as tall, at each point, as the
// requests a minute were then: the last hour, oldest left, in the theme's
// ramp. Still on the first frame.
func wave(series []float64, w int, phase float64) string {
	if w < 8 || len(series) == 0 {
		return ""
	}
	top := 0.0
	for _, v := range series {
		top = math.Max(top, v)
	}
	stops := gradientStops()
	var b []string
	for cx := range w {
		var bits uint8
		for dx := range 2 {
			x := float64(cx*2 + dx)
			a := 0.15 // a flat line, breathing, when nothing comes
			if top > 0 {
				a = math.Max(a, series[min(len(series)-1, int(x)*len(series)/(2*w))]/top)
			}
			row := clampInt(int(math.Round(1.5-1.5*a*math.Sin(x*0.55-phase*5))), 0, 3)
			bits |= brailleBit[row][dx]
		}
		col := ac{Light: ramp(stops, float64(cx)/float64(w-1)), Dark: ramp(stops, float64(cx)/float64(w-1))}
		b = append(b, lipgloss.NewStyle().Foreground(col).Render(string(rune(0x2800+int(bits)))))
	}
	return strings.Join(b, "")
}
