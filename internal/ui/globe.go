package ui

import (
	"math"
	"time"

	"interzone/internal/deploy"
	"interzone/internal/geo"
)

// globeSpin is how far the globe was turned by hand, in degrees.
var globeSpin float64

// globe is the world turning, 6° a second, the servers on it and arcs to
// them from here: Federations' g picture after the charts.
func (s *fedScreen) globe(rows []deploy.FedServer, w, h int) []string {
	c := newMapCanvas(w, h, true)
	r := math.Min(float64(2*w), float64(4*h))/2 - 2
	cx, cy := float64(w), float64(2*h)
	λ0, φ0 := (globeSpin+livePhase()*6)*math.Pi/180, 25*math.Pi/180
	// at is where a place is on the globe, and whether it faces us.
	at := func(lon, lat float64) (float64, float64, bool) {
		λ, φ := lon*math.Pi/180-λ0, lat*math.Pi/180
		front := math.Sin(φ0)*math.Sin(φ)+math.Cos(φ0)*math.Cos(φ)*math.Cos(λ) > 0
		return cx + r*math.Cos(φ)*math.Sin(λ), cy - r*(math.Cos(φ0)*math.Sin(φ)-math.Sin(φ0)*math.Cos(φ)*math.Cos(λ)), front
	}
	path := func(pts [][2]float64, step, layer, style int) {
		for i := 1; i < len(pts); i++ {
			x0, y0, f0 := at(pts[i-1][0], pts[i-1][1])
			x1, y1, f1 := at(pts[i][0], pts[i][1])
			if f0 && f1 {
				c.line(x0, y0, x1, y1, step, layer, style)
			}
		}
	}
	rim, grid := c.style(mix(cPurple, cFaint, 0.5), false), c.style(mix(cPurple, cFaint, 0.85), false)
	for a := 0.0; a < 2*math.Pi; a += 2 / r {
		c.dotf(cx+r*math.Cos(a), cy+r*math.Sin(a), layerBorder, rim)
	}
	for lon := -180.0; lon < 180; lon += 30 {
		path([][2]float64{{lon, -80}, {lon, -40}, {lon, 0}, {lon, 40}, {lon, 80}}, 4, layerGrid, grid)
	}
	land := c.style(mix(cMuted, cFaint, 0.3), false)
	for _, sh := range geo.World {
		path(sh.Ring, 1, layerFill, land)
	}
	home := [2]float64{iranLon, iranLat}
	if s.place != nil {
		home = [2]float64{s.place.Lon, s.place.Lat}
	} else if p, ok := locate(s.fed.Self); ok {
		home = [2]float64{p.Lon, p.Lat}
	}
	if x, y, front := at(home[0], home[1]); front { // first: a place's label can't cover it
		c.put(int(x)/2, int(y)/4, "◆you", layerText, c.style(cPurple, true))
	}
	good, bad := c.style(cMint, false), c.style(cRed, false)
	for _, row := range rows {
		p, ok := locate(row.Addr)
		if !ok {
			continue
		}
		st := good
		if row.Status(time.Now()) == "failing" {
			st = bad
		}
		path(arc(home, [2]float64{p.Lon, p.Lat}, 24), 1, layerLink, st)
		if x, y, front := at(p.Lon, p.Lat); front {
			c.put(int(x)/2, int(y)/4, "•"+p.Country, layerText, c.style(cText, false))
		}
	}
	return c.render()
}

// arc is the great circle from a to b, in n pieces.
func arc(a, b [2]float64, n int) [][2]float64 {
	vec := func(p [2]float64) [3]float64 {
		λ, φ := p[0]*math.Pi/180, p[1]*math.Pi/180
		return [3]float64{math.Cos(φ) * math.Cos(λ), math.Cos(φ) * math.Sin(λ), math.Sin(φ)}
	}
	va, vb := vec(a), vec(b)
	out := make([][2]float64, 0, n+1)
	for i := range n + 1 {
		t := float64(i) / float64(n)
		var v [3]float64
		for k := range v {
			v[k] = va[k]*(1-t) + vb[k]*t // straight through the earth, then back up to it
		}
		l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		out = append(out, [2]float64{math.Atan2(v[1], v[0]) * 180 / math.Pi, math.Asin(v[2]/l) * 180 / math.Pi})
	}
	return out
}
