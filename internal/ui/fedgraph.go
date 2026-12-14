package ui

import (
	"fmt"
	"hash/fnv"
	"image/color"
	"math"
	"strings"
	"time"

	"interzone/internal/deploy"
)

// fedGraph draws this server in the middle and the servers it federates
// with around it, nearer and joined by a denser line the more rooms they
// share; red when sending to them fails, amber while Synapse backs off.
// Each keeps its direction (from its name) whatever the filter, and a
// click on one picks it in the list.
func fedGraph(rows []deploy.FedServer, cursor int, self string, w, h int) []string {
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
	type node struct {
		x, y float64
		i    int
	}
	var nodes []node
	for i, r := range rows {
		f := fnv.New32a()
		_, _ = f.Write([]byte(r.Name))
		angle := float64(f.Sum32()%3600) / 3600 * 2 * math.Pi
		near := math.Log1p(float64(r.Rooms)) / math.Log1p(float64(most)) // 1 shares the most
		d := reach * (0.25 + 0.75*(1-near))
		x, y := cx+d*math.Cos(angle)*float64(w)/float64(2*h)*0.9, cy+d*math.Sin(angle)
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
		nodes = append(nodes, node{x, y, i})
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
		if n.i == cursor {
			c = cPink
		}
		if free || n.i == cursor {
			p.label(lx, ly, name, c)
		}
	}
	legend := sMuted.Render("nearer, brighter: more rooms shared  ") + sGood.Render("●") + sMuted.Render(" working  ") +
		sWarn.Render("●") + sMuted.Render(" backing off  ") + sBad.Render("●") + sMuted.Render(" failing")
	return append(strings.Split(p.String(), "\n")[:h-1], truncateANSI(legend, w))
}
