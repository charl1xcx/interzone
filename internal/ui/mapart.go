package ui

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"interzone/internal/geo"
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

// chevron is whether a dot is on the little peaks drawn over mountains: a
// ^ three dots wide in two of three tiles of 6×6, scattered in its tile
// so they don't line up.
func chevron(x, y int) bool {
	h := uint32(x/6*73856093) ^ uint32(y/6*19349663)
	h ^= h >> 13
	if h%3 == 0 {
		return false
	}
	u, v := x%6-int(h>>4%3), y%6-int(h>>8%4)
	return v == 0 && u == 1 || v == 1 && (u == 0 || u == 2)
}

// relief names what's on Iran's map close up, where there's room, after
// the cities: its peaks with their heights, smaller towns, and its
// mountain ranges and deserts, spaced out.
func (c *mapCanvas) relief() {
	var iran [][][2]float64
	for _, s := range geo.Shapes {
		if s.Country == "IR" {
			iran = append(iran, s.Ring)
		}
	}
	inIran := func(lon, lat float64) bool {
		return slices.ContainsFunc(iran, func(r [][2]float64) bool { return inside(lon, lat, r) })
	}
	peak := c.style(mix(cAmber, cPink, 0.4), false)
	high := c.style(mix(cAmber, cFaint, 0.45), false)
	n := 0
	for _, p := range geo.Peaks {
		if n == 6 || !inIran(p.Lon, p.Lat) {
			continue
		}
		x, y := c.project(p.Lon, p.Lat)
		cx, cy := int(x)/2, int(y)/4
		if c.put(cx, cy, "▲", layerGuess, peak) {
			n++
			name := fmt.Sprintf("%s %d", strings.TrimPrefix(p.Name, "Kuh-e "), p.M)
			_ = c.put(cx+1, cy, name, layerGuess, high) || c.put(cx-len(name), cy, name, layerGuess, high) || c.put(cx-len(name)/2, cy+1, name, layerGuess, high)
		}
	}
	town, townText := c.style(mix(cMuted, cFaint, 0.5), false), c.style(mix(cFaint, cPanel, 0.1), false)
	for _, t := range geo.Towns {
		if slices.ContainsFunc(geo.Cities, func(l geo.Label) bool { return math.Hypot(l.Lat-t.Lat, l.Lon-t.Lon) < 0.35 }) {
			continue // a city's already named there
		}
		x, y := c.project(t.Lon, t.Lat)
		if cx, cy := int(x)/2, int(y)/4; c.free(cx, cy, layerProvince) && c.put(cx+1, cy, t.Name, layerProvince, townText) {
			c.dotf(x, y, layerCity, town)
		}
	}
	area := c.style(mix(mix(cAmber, cPink, 0.3), cFaint, 0.55), false)
	done := map[string]bool{}
	for _, s := range append(slices.Clone(geo.Ranges), geo.Deserts...) {
		if done[s.Country] {
			continue
		}
		done[s.Country] = true
		var lon, lat float64
		for _, p := range s.Ring {
			lon, lat = lon+p[0]/float64(len(s.Ring)), lat+p[1]/float64(len(s.Ring))
		}
		if !inIran(lon, lat) {
			continue
		}
		name := strings.Join(strings.Split(strings.ToUpper(s.Country), ""), " ")
		x, y := c.project(lon, lat)
		for _, dy := range []int{0, 1, -1, 2, -2} {
			if c.put(int(x)/2-len(name)/2, int(y)/4+dy, name, layerProvince, area) {
				break
			}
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
