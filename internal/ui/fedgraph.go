package ui

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"image/color"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"interzone/internal/deploy"
)

// fedGraph draws the servers this one federates with as a night sky round
// it, this server the sun in the middle:
//   - each country has its slice of the sky, named at its edge, and its
//     servers keep their place in it (from their name) whatever the filter;
//   - nearer the more rooms they share, bigger the more of their people
//     are in them, warmer and brighter the nearer;
//   - the line to each is denser the more rooms, dashed and flickering
//     amber while Synapse backs off, red and broken when sending fails;
//   - requests flow in along the lines as sparks, and a server flares as
//     one arrives;
//   - a ring round the edge shares the sky out by software, and the
//     servers on the same one are joined in faint constellations.
//
// A click on one picks it in the list; the picked one glows, and so do
// those of its country or software.
func fedGraph(rows []deploy.FedServer, cursor int, self string, w, h int, life graphLife) []string {
	p := newPlot(w, h)
	fedCountry := fedCountry
	if life.region != nil {
		fedCountry = life.region
	}
	life.noun = cmp.Or(life.noun, "servers")
	if life.label == nil {
		life.label = func(r deploy.FedServer) string { return r.Name }
	}
	moving := !still()
	now := time.Now()
	cx, cy := float64(w), float64(2*h) // the middle, in dots
	reach := min(cx, cy) - 4
	sx := float64(w) / float64(2*h) * 0.9 // a circle's width for its height, in dots
	turn := 0.0
	if moving {
		turn = life.phase * 2 * math.Pi / 300 // the whole sky turns, once in five minutes
	}
	tc, ts := math.Cos(-0.25), math.Sin(-0.25) // the galaxy's tilt
	at := func(d, a float64) (float64, float64) {
		ex, ey := d*math.Cos(a), d*math.Sin(a)*0.8
		return cx + (ex*tc-ey*ts)*sx, cy + ex*ts + ey*tc
	}
	grow := 1.0 // the intro: everything spreads out from the sun
	if moving {
		grow = ease(min(1, life.since/introSecs))
	}

	// The nebula, a faint haze drifting, each quarter its own tint, and
	// the stars behind it, the far ones small and cold, the near warm.
	tints := []ac{cPurple, cPink, cMint, cAmber}
	for y := 0; y < 4*h; y++ {
		for x := 0; x < 2*w; x++ {
			f := math.Sin(float64(x)*0.045+life.phase*0.02) + math.Cos(float64(y)*0.08-life.phase*0.015) + math.Sin(float64(x+y)*0.03)
			if f > 1.2 && (x*31+y*17+x*y)%(9+int(12*(2.4-f))) == 0 { // thinning out to its edge
				q := map[bool]int{true: 1}[float64(x) > cx] + map[bool]int{true: 2}[float64(y) > cy]
				p.dot(x, y, mix(tints[q], cPanel, 0.8))
			}
		}
	}
	for i := range w * h {
		x, y := i%w, i/w
		if k := (x*7919 + y*104729) % 97; k < 3 {
			far := k < 2
			c := map[bool]ac{true: mix(cPurple, cPanel, 0.625), false: mix(cAmber, cPanel, 0.375)}[far]
			if moving && (x+y)%5 == 0 {
				c = mix(c, cPanel, 0.75*swing(life.phase+float64(i)*0.13, 4))
			}
			p.dot(2*x+y%2, 4*y+x%4, c)
			if !far {
				p.dot(2*x+y%2+1, 4*y+x%4, c)
			}
		}
	}

	// Countries share the sky by how many servers each has.
	byCountry := map[string]int{}
	for _, r := range rows {
		byCountry[fedCountry(r)]++
	}
	countries := slices.Collect(maps.Keys(byCountry))
	slices.SortFunc(countries, func(a, b string) int {
		return cmp.Or(cmp.Compare(byCountry[b], byCountry[a]), cmp.Compare(a, b))
	})
	slice := map[string][2]float64{} // its start and width, in radians
	var names []func()               // the countries' names, written last over every dot
	start := -math.Pi / 2
	for _, c := range countries {
		wd := 2 * math.Pi * float64(byCountry[c]) / float64(max(1, len(rows)))
		slice[c] = [2]float64{start, wd}
		if c != "?" && len(countries) > 1 {
			lx, ly := at((reach+5)*grow, start+wd/2+turn)
			names = append(names, func() {
				if x, y := int(lx/2)-len(c)/2, int(ly/4); p.free(x-1, y, len(c)+2) { // crowded slices keep quiet
					p.label(x, y, c, mix(cMuted, cPanel, 0.25))
				}
			})
			for k := 0.0; k < 3; k++ { // a tick where it starts
				tx, ty := at((reach+k)*grow, start+turn)
				p.dot(int(tx), int(ty), mix(cFaint, cPanel, 0.25))
			}
		}
		start += wd
	}

	// The software ring round the edge, its share of the servers each.
	bySoft := map[string]int{}
	for _, r := range rows {
		bySoft[r.Software]++
	}
	softs := slices.Collect(maps.Keys(bySoft))
	slices.SortFunc(softs, func(a, b string) int { return cmp.Or(cmp.Compare(bySoft[b], bySoft[a]), cmp.Compare(a, b)) })
	if len(rows) > 0 {
		a := -math.Pi / 2
		d := (reach + 2) * grow
		for _, s := range softs {
			wd := 2 * math.Pi * float64(bySoft[s]) / float64(len(rows))
			for t := a + 0.04; t < a+wd-0.04; t += 1.5 / d {
				x, y := at(d, t)
				p.dot(int(x), int(y), softColour(s))
			}
			a += wd
		}
	}
	// faint orbits
	for _, k := range []float64{0.3, 0.65, 1} {
		d := reach * k * grow
		for a := 0.0; a < 2*math.Pi; a += 4 / max(d, 1) {
			x, y := at(d, a)
			p.dot(int(x), int(y), mix(cFaint, cPanel, 0.6))
		}
	}

	most, mostUsers := 1, 1
	for _, r := range rows {
		most, mostUsers = max(most, r.Rooms), max(mostUsers, r.Users)
	}
	byUsers := make([]int, len(rows))
	for i := range byUsers {
		byUsers[i] = i
	}
	slices.SortStableFunc(byUsers, func(a, b int) int { return cmp.Compare(rows[b].Users, rows[a].Users) })
	big := map[int]bool{} // the busiest few, carded
	for _, i := range byUsers[:min(4, len(byUsers))] {
		big[i] = rows[i].Users > 0
	}
	var picked deploy.FedServer
	if cursor >= 0 && cursor < len(rows) {
		picked = rows[cursor]
	}
	kin := func(r deploy.FedServer) bool { // of the picked one's country or software
		return picked.Name != "" && r.Name != picked.Name && (fedCountry(r) == fedCountry(picked) && fedCountry(r) != "?" || r.Software != "" && r.Software == picked.Software)
	}

	type node struct {
		x, y, angle, size float64
		i                 int
		c                 ac
	}
	var nodes []node
	total := 0.0
	for i, r := range rows {
		f := fnv.New32a()
		_, _ = f.Write([]byte(r.Name))
		sl := slice[fedCountry(r)]
		angle := sl[0] + sl[1]*(0.1+0.8*float64(f.Sum32()%1000)/1000) + turn
		near := math.Log1p(float64(r.Rooms)) / math.Log1p(float64(most)) // 1 shares the most
		d := reach * (0.3 + 0.7*(1-near)) * grow
		x, y := at(d, angle)
		if t := life.since / starSecs; life.fresh[r.Name] && moving && t < 1 { // a newcomer, flying in from the top right
			e := ease(t)
			fx, fy := float64(2*w), -4.0
			for k := 0; k < 14; k++ { // its tail
				tt := math.Max(0, e-float64(k)*0.012)
				p.dot(int(fx+(x-fx)*tt), int(fy+(y-fy)*tt), mix(cAmber, cFaint, float64(k)/14))
			}
			x, y = fx+(x-fx)*e, fy+(y-fy)*e
		}
		c := mix(mix(cPurple, cFaint, 0.375), mix(cMint, cAmber, 0.25), near) // far cold, near warm
		status := r.Status(now)
		switch status {
		case "failing":
			c = cRed
		case "backing off":
			c = cAmber
		}
		if moving { // a short trail behind it as the sky turns
			for k := 1.0; k <= 5; k++ {
				tx, ty := at(d, angle-k*0.025)
				p.dot(int(tx), int(ty), mix(c, cPanel, 0.45+0.1*k))
			}
		}
		// Its line in: denser the more rooms; dashed and flickering while
		// backing off; broken in the middle while failing.
		lc, step := mix(c, cPanel, 0.55), 4-int(math.Round(2*near))
		n := int(max(math.Abs(x-cx), math.Abs(y-cy)))
		flick := !moving || math.Mod(life.phase*3+float64(f.Sum32()%100)/100, 1) > 0.15
		for k := 0; k <= n; k += max(1, step) {
			t := float64(k) / float64(max(1, n))
			switch {
			case status == "backing off" && ((k/4)%2 == 1 || !flick):
				continue
			case status == "failing" && t > 0.4 && t < 0.6:
				continue
			}
			p.dot(int(cx+(x-cx)*t+0.5), int(cy+(y-cy)*t+0.5), lc)
		}
		rpm := life.rpm[r.Name]
		total += rpm
		if rpm > 0 && moving { // sparks flowing in, more and quicker the busier
			sparks, every := 1+int(min(3, rpm/10)), 4/(1+rpm/20)
			for j := range sparks {
				t := math.Mod(life.phase/every+float64(j)/float64(sparks), 1)
				for k := 0.0; k < 3; k++ {
					tt := min(1, t+k*0.02)
					p.dot(int(x+(cx-x)*tt), int(y+(cy-y)*tt), mix(cMint, cPanel, k*0.3))
				}
			}
		}
		size := 1 + 2*math.Log1p(float64(r.Users))/math.Log1p(float64(mostUsers))
		if rpm > 0 && moving { // twinkling, quicker the more it sends
			c = mix(c, cText, 0.5*swing(life.phase+float64(i)*0.37, 2.5/(1+math.Min(rpm, 60)/15)))
		}
		if kin(r) {
			c = mix(c, cPink, 0.4)
		}
		nodes = append(nodes, node{x, y, angle, size, i, c})
	}
	if picked.Name != "" && cursor < len(nodes) { // the picked one's line glows
		n := nodes[cursor]
		p.line(cx, cy, n.x, n.y, 1, cPink)
		p.line(cx+1, cy, n.x+1, n.y, 2, mix(cPink, cPanel, 0.4))
	}

	// Constellations: the servers on the same software joined round the sky.
	group := map[string][]node{}
	for _, n := range nodes {
		if s := rows[n.i].Software; s != "" {
			group[s] = append(group[s], n)
		}
	}
	for soft, ns := range group {
		slices.SortFunc(ns, func(a, b node) int { return cmp.Compare(math.Mod(a.angle, 2*math.Pi), math.Mod(b.angle, 2*math.Pi)) })
		for k := 1; k < len(ns); k++ {
			p.line(ns[k-1].x, ns[k-1].y, ns[k].x, ns[k].y, 3, mix(softColour(soft), cPanel, 0.5))
		}
	}

	circle := func(x, y, r float64, c ac, gap float64) {
		for a := 0.0; a < 2*math.Pi; a += gap / max(r, 1) {
			p.dot(int(x+r*math.Cos(a)), int(y+r*math.Sin(a)), c)
		}
	}
	for _, n := range nodes { // over every line
		r := rows[n.i]
		c, size := n.c, n.size
		if big[n.i] { // a halo round the biggest
			circle(n.x, n.y, size+1.5, mix(c, cPanel, 0.6), 2)
		}
		switch r.Status(now) {
		case "backing off":
			circle(n.x, n.y, size+2, cAmber, 1.5)
		case "failing": // a slow red pulse
			t := 0.0
			if moving {
				t = math.Mod(life.phase/2, 1)
			}
			circle(n.x, n.y, size+1.5+2.5*t, mix(cRed, cPanel, 0.2+0.6*t), 1.5)
		}
		if at, ok := life.last[r.Name]; ok && moving { // a flare as a request arrives
			if age := now.Sub(at).Seconds(); age >= 0 && age < flareSecs {
				k := age / flareSecs
				size += 1.5 * (1 - k)
				c = mix(cText, c, k)
				circle(n.x, n.y, size+1+4*k, mix(cMint, cPanel, k), 1.5)
			}
		}
		if n.i == cursor {
			c = cPink
		}
		p.disc(n.x, n.y, size, c, "row:"+fmt.Sprint(n.i))
	}

	// The sun: this server, its corona beating quicker the busier it is.
	pulse := 0.0
	if moving {
		pulse = swing(life.phase, 3/(1+min(total, 100)/25))
	}
	circle(cx, cy, 6+1.5*pulse+min(total, 100)/50, mix(cAmber, cPanel, 0.3+0.4*pulse), 1.2)
	circle(cx, cy, 4.5, mix(cAmber, cPink, 0.5), 1)
	p.disc(cx, cy, 3.5, mix(cPurple, cText, 0.25), "")
	for _, f := range names {
		f()
	}
	sub := fmt.Sprintf("%d %s", len(rows), life.noun)
	if total > 0 {
		sub += fmt.Sprintf(" · %.0f/min", total)
	}
	p.label(int(cx/2)-len(self)/2, int(cy/4)+2, self, cText)
	p.label(int(cx/2)-len(sub)/2, int(cy/4)+3, sub, cMuted)

	// Names: a card for the busiest and the picked one, a name for the
	// nearest others and those of the picked one's kind, where they fit.
	place := func(n node, line1, line2 string, c1, c2 ac) {
		lx, ly := int(n.x/2)+2, int(n.y/4)
		wide := max(utf8.RuneCountInString(line1), utf8.RuneCountInString(line2))
		if lx+wide > w {
			lx = int(n.x/2) - 1 - wide
		}
		if n.i != cursor && (!p.free(lx, ly, utf8.RuneCountInString(line1)) || line2 != "" && !p.free(lx, ly+1, utf8.RuneCountInString(line2))) {
			return
		}
		p.label(lx, ly, line1, c1)
		if line2 != "" {
			p.label(lx, ly+1, line2, c2)
		}
	}
	order := slices.Clone(nodes)
	slices.SortStableFunc(order, func(a, b node) int { // the picked one first, then the carded, then the nearest
		rank := func(n node) int {
			switch {
			case n.i == cursor:
				return 0
			case big[n.i]:
				return 1
			case kin(rows[n.i]):
				return 2
			}
			return 3
		}
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(rows[b.i].Rooms, rows[a.i].Rooms))
	})
	kinNamed := 0
	for k, n := range order {
		r := rows[n.i]
		name, c := life.label(r), cMuted
		if life.fresh[r.Name] {
			name, c = "✦ "+name, cAmber // new today
		}
		switch {
		case n.i == cursor || big[n.i]:
			if n.i == cursor {
				c = cPink
			} else if c == cMuted {
				c = cText
			}
			var stats string
			if life.stats != nil {
				stats = life.stats(r)
			} else {
				stats = fmt.Sprintf("%d users · %d rooms", r.Users, r.Rooms)
				if rpm := life.rpm[r.Name]; rpm >= 1 {
					stats += fmt.Sprintf(" · %.0f/min", rpm)
				}
				if cc := fedCountry(r); cc != "?" {
					stats += " · " + cc
				}
			}
			place(n, name, stats, c, cMuted)
		case kin(r) && kinNamed < 4: // a few of its kind, not all
			kinNamed++
			place(n, name, "", mix(cPink, cMuted, 0.5), cMuted)
		case k < 12 && len(rows) <= 40: // a crowded sky keeps to the cards
			place(n, name, "", c, cMuted)
		}
	}

	legend := sGood.Render("●") + sMuted.Render(" ok ") + sWarn.Render("●") + sMuted.Render(" backing off ") +
		sBad.Render("●") + sMuted.Render(" failing  big: users · near: rooms  ") + sWarn.Render("✦") + sMuted.Render(" new")
	if len(group) > 0 {
		legend += sFaint.Render("  ⠂⠂ same software")
	}
	if life.legend != "" {
		legend = life.legend
	}
	return append(strings.Split(p.String(), "\n")[:h-1], truncateANSI(legend, w))
}

// softColour is a software's colour, the same each time.
func softColour(s string) ac {
	if s == "" {
		return mix(cFaint, cPanel, 0.3)
	}
	f := fnv.New32a()
	_, _ = f.Write([]byte(s))
	return []ac{cPurple, cMint, cPink, cAmber, mix(cPurple, cMint, 0.5), mix(cPink, cAmber, 0.5)}[f.Sum32()%6]
}

const (
	introSecs = 1.2 // the graph spreading out as it opens
	flareSecs = 3.0 // a server's flare as its request arrives
)

// graphLife is what moves the graph: the animation's phase, each server's
// requests a minute (twinkling), the servers new today and how long the
// screen has shown (their flight in).
type graphLife struct {
	phase float64
	rpm   map[string]float64
	fresh map[string]bool
	since float64
	last  map[string]time.Time // each server's latest request

	// For other skies than servers (Live's people); unset, Federations'.
	noun   string                        // what the stars are, counted under the sun
	region func(deploy.FedServer) string // its slice of the sky: its country
	label  func(deploy.FedServer) string // its name as shown
	stats  func(deploy.FedServer) string // its card's figures
	legend string
}

const starSecs = 2.5 // a newcomer's flight in

// c0 is a colour as plot takes it.
func c0(c ac) color.Color { return c }

// newcomers are the servers (or people) first seen in the last day, by a
// list in cache of every one seen and when, kept per server; none the
// first time, when every one is new to it.
func newcomers(cache string, servers []deploy.FedServer, now time.Time) map[string]bool {
	seen, _, had := loadCache[map[string]time.Time](cache)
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
		saveCache(cache, seen)
	}
	return out
}
