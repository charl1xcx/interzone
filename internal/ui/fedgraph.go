package ui

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"interzone/internal/deploy"
)

// fedGraph draws this server in the middle and the servers it federates
// with around it, nearer and joined by a denser line the more rooms they
// share; red when sending to them fails, amber while Synapse backs off.
// Each keeps its direction (from its name) whatever the filter, and a
// click on one picks it in the list.
func fedGraph(rows []deploy.FedServer, cursor int, self string, w, h int, life graphLife) []string {
	p := newPlot(w, h)
	for i := range w * h { // a faint field of stars behind, the same each time
		if x, y := i%w, i/w; (x*7919+y*104729)%41 == 0 {
			p.dot(2*x+y%2, 4*y+x%4, mix(cFaint, cPanel, 0.25))
		}
	}
	cx, cy := float64(w), float64(2*h) // the middle, in dots
	reach := min(cx, cy) - 3
	most := 1
	for _, r := range rows {
		most = max(most, r.Rooms)
	}
	now := time.Now()
	moving := !still()
	sx := float64(w) / float64(2*h) * 0.9 // a circle's width for its height, in dots
	orbit := c0(mix(cFaint, cPanel, 0.5))
	for _, k := range []float64{0.25, 0.625, 1} { // the orbits, faint
		d := reach * k
		for a := 0.0; a < 2*math.Pi; a += 3 / d {
			p.dot(int(cx+d*math.Cos(a)*sx), int(cy+d*math.Sin(a)), orbit)
		}
	}
	type node struct {
		x, y, angle float64
		i           int
	}
	var nodes []node
	for i, r := range rows {
		f := fnv.New32a()
		_, _ = f.Write([]byte(r.Name))
		angle := float64(f.Sum32()%3600) / 3600 * 2 * math.Pi
		near := math.Log1p(float64(r.Rooms)) / math.Log1p(float64(most)) // 1 shares the most
		if moving {                                                      // round its orbit, the inner ones quicker, as planets go
			angle += life.phase * 2 * math.Pi / (150 + 450*(1-near))
		}
		d := reach * (0.25 + 0.75*(1-near))
		x, y := cx+d*math.Cos(angle)*sx, cy+d*math.Sin(angle)
		if t := life.since / starSecs; life.fresh[r.Name] && moving && t < 1 { // a newcomer, flying in from the top right
			e := ease(t)
			fx, fy := float64(2*w), -4.0
			for k := 0; k < 14; k++ { // its tail
				tt := math.Max(0, e-float64(k)*0.012)
				p.dot(int(fx+(x-fx)*tt), int(fy+(y-fy)*tt), mix(cAmber, cFaint, float64(k)/14))
			}
			x, y = fx+(x-fx)*e, fy+(y-fy)*e
		}
		var c color.Color = cFaint
		switch r.Status(now) {
		case "failing":
			c = cRed
		case "backing off":
			c = cAmber
		}
		step := 4 - int(math.Round(2*near)) // denser the more they share
		if i == cursor {
			c, step = cPink, 1
		}
		p.line(cx, cy, x, y, step, c)
		nodes = append(nodes, node{x, y, angle, i})
	}
	// Constellations: the servers running the same software joined round
	// the sky, faintly, each software its own colour.
	bySoft := map[string][]node{}
	for _, n := range nodes {
		if s := rows[n.i].Software; s != "" {
			bySoft[s] = append(bySoft[s], n)
		}
	}
	for soft, ns := range bySoft {
		if len(ns) < 2 {
			continue
		}
		slices.SortFunc(ns, func(a, b node) int { return cmp.Compare(math.Mod(a.angle, 2*math.Pi), math.Mod(b.angle, 2*math.Pi)) })
		col := mix([]ac{cPurple, cMint, cPink, cAmber}[len(soft)%4], cPanel, 0.5)
		for k := 1; k < len(ns); k++ {
			p.line(ns[k-1].x, ns[k-1].y, ns[k].x, ns[k].y, 3, col)
		}
	}
	for _, n := range nodes { // over every line
		r := rows[n.i]
		near := math.Log1p(float64(r.Rooms)) / math.Log1p(float64(most))
		c := mix(cMuted, cMint, 0.25+0.75*near) // brighter the more it shares
		switch r.Status(now) {
		case "failing":
			c = cRed
		case "backing off":
			c = cAmber
		}
		size := 1.0 + 1.5*math.Log1p(float64(r.Rooms))/math.Log1p(float64(most))
		if rpm := life.rpm[r.Name]; rpm > 0 && moving { // twinkling, quicker the more it sends
			c = mix(c, cText, 0.625*swing(life.phase+float64(n.i)*0.37, 2.5/(1+math.Min(rpm, 60)/15)))
		}
		if n.i == cursor {
			c = cPink
		}
		p.disc(n.x, n.y, size, c, "row:"+fmt.Sprint(n.i))
	}
	p.disc(cx, cy, 3, cPurple, "")
	p.label(int(cx/2)-len(self)/2, int(cy/4)+1, self, cText)
	// Names of the nearest and of the picked one, where they don't cover others.
	for k, n := range nodes {
		if k >= 12 && n.i != cursor {
			continue
		}
		name := rows[n.i].Name
		lx, ly := int(n.x/2)+2, int(n.y/4)
		if lx+len(name) > w {
			lx = int(n.x/2) - 1 - len(name)
		}
		free := true
		for j := range len(name) {
			if i := ly*w + lx + j; lx+j < 0 || lx+j >= w || ly < 0 || ly >= h || p.text[i] != 0 {
				free = false
			}
		}
		c := cMuted
		if life.fresh[rows[n.i].Name] {
			name, c = "✦ "+name, cAmber // new today
		}
		if n.i == cursor {
			c = cPink
		}
		if free || n.i == cursor {
			p.label(lx, ly, name, c)
		}
	}
	legend := sMuted.Render("nearer: more rooms shared  ")
	if len(bySoft) > 0 {
		legend += sFaint.Render("⠂⠂ software  ") + sWarn.Render("✦") + sMuted.Render(" new  ")
	}
	legend += sGood.Render("●") + sMuted.Render(" working  ") +
		sWarn.Render("●") + sMuted.Render(" backing off  ") + sBad.Render("●") + sMuted.Render(" failing")
	return append(strings.Split(p.String(), "\n")[:h-1], truncateANSI(legend, w))
}

// graphLife is what moves the graph: the animation's phase, each server's
// requests a minute (twinkling), the servers new today and how long the
// screen has shown (their flight in).
type graphLife struct {
	phase float64
	rpm   map[string]float64
	fresh map[string]bool
	since float64
}

const starSecs = 2.5 // a newcomer's flight in

// c0 is a colour as plot takes it.
func c0(c ac) color.Color { return c }

// fedNewcomers are the servers first seen federating in the last day, by
// a list of every server seen and when, kept per server; none the first
// time, when every one is new to it.
func fedNewcomers(servers []deploy.FedServer, now time.Time) map[string]bool {
	seen, _, had := loadCache[map[string]time.Time]("fed-seen")
	if seen == nil {
		seen = map[string]time.Time{}
	}
	out, changed := map[string]bool{}, false
	for _, s := range servers {
		at, ok := seen[s.Name]
		if !ok {
			if had {
				at = now
			} // else the first list: all of them old friends, none new
			seen[s.Name], changed = at, true
		}
		if had && now.Sub(at) < 24*time.Hour {
			out[s.Name] = true
		}
	}
	if changed {
		saveCache("fed-seen", seen)
	}
	return out
}
