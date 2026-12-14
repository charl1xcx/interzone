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

	"charm.land/lipgloss/v2"

	"interzone/internal/deploy"
)

// roomViews are what g steps Rooms through: the list, then pictures of
// the rooms. In each a click on a room goes back to the list on it.
var roomViews = []string{"list", "bubbles", "treemap", "rings", "scatter", "waffle", "by age", "servers", "constellation"}

// roomPicture draws rooms as view, in w×h, its last line a legend.
func roomPicture(view string, rooms []deploy.Room, cursor int, self string, w, h int) []string {
	switch view {
	case "bubbles":
		return roomBubbles(rooms, cursor, w, h)
	case "treemap":
		return roomTreemap(rooms, cursor, w, h)
	case "rings":
		return roomRings(rooms, cursor, self, w, h)
	case "scatter":
		return roomScatter(rooms, cursor, w, h)
	case "waffle":
		return roomWaffle(rooms, cursor, w, h)
	case "by age":
		return roomAges(rooms, cursor, w, h)
	case "constellation":
		return roomConstellation(rooms, cursor, w, h)
	}
	return roomServers(rooms, cursor, self, w, h)
}

// heaviest is the rooms' indexes, the most on disk first.
func heaviest(rooms []deploy.Room) []int {
	order := make([]int, len(rooms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rooms[b].Bytes(), rooms[a].Bytes()) })
	return order
}

// heat is how lately r was active, bright today to faint a year ago or
// more (or never known).
func heat(r deploy.Room, now time.Time) color.Color {
	if r.Active.IsZero() {
		return shade(0.15)
	}
	days := max(0, now.Sub(r.Active).Hours()/24)
	return shade(1 - 0.85*math.Min(1, math.Log1p(days)/math.Log1p(365)))
}

func swatch(c color.Color, s string) string {
	return lipgloss.NewStyle().Foreground(c).Render("●") + sMuted.Render(" "+s)
}

func heatLegend() string {
	return swatch(shade(1), "active today  ") + swatch(shade(0.15), "a year ago or more")
}

func rowID(i int) string { return "row:" + fmt.Sprint(i) }

// roomTreemap tiles the space with a box a room, its area its disk use,
// coloured by how lately it was active; the 60 heaviest, the rest as one.
func roomTreemap(rooms []deploy.Room, cursor, w, h int) []string {
	h--
	type item struct {
		i int // -1 for the rest
		b float64
	}
	var items []item
	rest, restN := 0.0, 0
	for k, i := range heaviest(rooms) {
		switch b := float64(rooms[i].Bytes()); {
		case b <= 0:
		case k < 60:
			items = append(items, item{i, b})
		default:
			rest, restN = rest+b, restN+1
		}
	}
	if rest > 0 {
		items = append(items, item{-1, rest})
	}
	if len(items) == 0 {
		return []string{sMuted.Render("No room has anything on disk that the database could count.")}
	}
	owner := make([]int, w*h) // 1 + the item in each cell, 0 none
	text := make([]rune, w*h)
	var split func(it []item, base, x, y, cw, ch int)
	split = func(it []item, base, x, y, cw, ch int) {
		if len(it) == 0 || cw <= 0 || ch <= 0 {
			return
		}
		if len(it) == 1 {
			iw, ih := cw, ch // a column and a line of gap to the next box
			if cw > 2 {
				iw--
			}
			if ch > 1 {
				ih--
			}
			for yy := y; yy < y+ih; yy++ {
				for xx := x; xx < x+iw; xx++ {
					owner[yy*w+xx] = base + 1
				}
			}
			name := "the other " + plural(restN, "room")
			if it[0].i >= 0 {
				name = rooms[it[0].i].Title()
			}
			// shortcut: a rune a cell, so wide (CJK) names overrun their box; fine until someone has them.
			for l, s := range []string{name, humanBytes(int64(it[0].b))} {
				if l < ih && iw > 2 {
					for k, r := range []rune(truncate(s, iw-1)) {
						text[(y+l)*w+x+k] = r
					}
				}
			}
			return
		}
		total, half, k := 0.0, 0.0, 0
		for _, t := range it {
			total += t.b
		}
		for k < len(it)-1 { // the heaviest half, by weight, and the rest
			half += it[k].b
			k++
			if half >= total/2 {
				break
			}
		}
		f := half / total
		if cw >= 2*ch { // a cell is about twice as tall as wide
			a := clampInt(int(math.Round(float64(cw)*f)), min(1, cw-1), max(cw-1, 1)) // each side a cell at least
			split(it[:k], base, x, y, a, ch)
			split(it[k:], base+k, x+a, y, cw-a, ch)
		} else {
			a := clampInt(int(math.Round(float64(ch)*f)), min(1, ch-1), max(ch-1, 1))
			split(it[:k], base, x, y, cw, a)
			split(it[k:], base+k, x, y+a, cw, ch-a)
		}
	}
	split(items, 0, 0, 0, w, h)
	now := time.Now()
	lines := make([]string, 0, h+1)
	for y := range h {
		var b, seg strings.Builder
		cur := 0
		paint := func() {
			if seg.Len() == 0 {
				return
			}
			s := seg.String()
			if cur > 0 {
				it := items[cur-1]
				var bg color.Color = cFaint
				if it.i >= 0 {
					bg = heat(rooms[it.i], now)
					if it.i == cursor {
						bg = cPink
					}
				}
				s = lipgloss.NewStyle().Background(bg).Foreground(cOnAccent).Render(s)
				if it.i >= 0 {
					s = mark(rowID(it.i), s)
				}
			}
			b.WriteString(s)
			seg.Reset()
		}
		for x := range w {
			if o := owner[y*w+x]; o != cur {
				paint()
				cur = o
			}
			r := text[y*w+x]
			if r == 0 {
				r = ' '
			}
			seg.WriteRune(r)
		}
		paint()
		lines = append(lines, b.String())
	}
	return append(lines, truncateANSI(sMuted.Render("area: disk use   ")+heatLegend(), w))
}

// roomRings is a ring of rooms around this server, each as wide as its
// share of the disk, and around it what that is: history or media.
func roomRings(rooms []deploy.Room, cursor int, self string, w, h int) []string {
	h--
	p := newPlot(w, h)
	W, H := float64(2*w), float64(4*h)
	cx, cy := W/2, H/2
	R := math.Max(8, math.Min(H/2-1, W/2-36)) // labels outside take up to 18 cells a side
	r0, r1 := R*0.35, R*0.7
	type sector struct {
		i          int // -1 for the rest
		start, end float64
		hist       float64 // the history's share of it
	}
	var secs []sector
	total := 0.0
	for _, r := range rooms {
		total += float64(r.Bytes())
	}
	if total <= 0 {
		return []string{sMuted.Render("No room has anything on disk that the database could count.")}
	}
	at, restB, restH := 0.0, 0.0, 0.0
	for k, i := range heaviest(rooms) {
		r := rooms[i]
		b := float64(r.Bytes())
		if b <= 0 {
			continue
		}
		if k >= 24 || b/total < 0.005 {
			restB, restH = restB+b, restH+float64(max(0, r.DataBytes))
			continue
		}
		secs = append(secs, sector{i, at, at + b/total, float64(max(0, r.DataBytes)) / b})
		at += b / total
	}
	if restB > 0 {
		secs = append(secs, sector{-1, at, 1, restH / restB})
	}
	now := time.Now()
	for y := 0; y < int(H); y++ {
		for x := 0; x < int(W); x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			if d < r0 || d > R {
				continue
			}
			f := math.Atan2(dx, -dy) / (2 * math.Pi) // from the top, clockwise
			if f < 0 {
				f++
			}
			for _, s := range secs {
				if f < s.start || f >= s.end {
					continue
				}
				if (f-s.start)*2*math.Pi*d < 1 || d > r1-1.5 && d < r1 { // gaps between them
					break
				}
				var c color.Color = cFaint
				switch {
				case d >= r1 && f < s.start+(s.end-s.start)*s.hist:
					c = cPurple
				case d >= r1:
					c = cAmber
				case s.i == cursor:
					c = cPink
				case s.i >= 0:
					c = heat(rooms[s.i], now)
				}
				p.dot(x, y, c)
				if s.i >= 0 {
					p.id[(y/4)*w+x/2] = rowID(s.i)
				}
				break
			}
		}
	}
	p.label(int(cx/2)-len([]rune(self))/2, int(cy/4), truncate(self, int(r0)), cText)
	for _, s := range secs {
		if s.i < 0 || s.end-s.start < 0.03 && s.i != cursor {
			continue
		}
		a := (s.start + s.end) * math.Pi
		lx, ly := int((cx+(R+3)*math.Sin(a))/2), int((cy-(R+3)*math.Cos(a))/4)
		name := truncate(rooms[s.i].Title(), 16)
		if math.Sin(a) < 0 {
			lx -= len([]rune(name))
		}
		c := cMuted
		if s.i == cursor {
			c = cPink
		}
		p.label(lx, ly, name, c)
	}
	legend := sMuted.Render("inner ring: rooms by disk use, ") + heatLegend() + sMuted.Render("   outer: ") +
		swatch(cPurple, "history  ") + swatch(cAmber, "media")
	return append(strings.Split(p.String(), "\n"), truncateANSI(legend, w))
}

// roomScatter puts each room by its members (across) and its disk use
// (up), both on log scales, coloured by how lately it was active.
func roomScatter(rooms []deploy.Room, cursor, w, h int) []string {
	const axis = 9
	cw, ch := max(10, w-axis), max(3, h-2)
	p := newPlot(cw, ch)
	maxM, lo, hi := 1, math.Inf(1), math.Inf(-1)
	for _, r := range rooms {
		maxM = max(maxM, r.Members)
		if b := float64(r.Bytes()); b > 0 {
			lo, hi = math.Min(lo, math.Log(b)), math.Max(hi, math.Log(b))
		}
	}
	if hi <= lo {
		hi = lo + 1
	}
	X := func(r deploy.Room) float64 {
		return 1 + float64(2*cw-3)*math.Log1p(float64(r.Members))/math.Log1p(float64(maxM))
	}
	Y := func(r deploy.Room) float64 {
		t := 0.0
		if b := float64(r.Bytes()); b > 0 {
			t = (math.Log(b) - lo) / (hi - lo)
		}
		return 1 + float64(4*ch-3)*(1-t)
	}
	now := time.Now()
	order := heaviest(rooms)
	slices.Reverse(order) // the heaviest drawn last, on top
	for _, i := range order {
		if i != cursor {
			p.disc(X(rooms[i]), Y(rooms[i]), 1.2, heat(rooms[i], now), rowID(i))
		}
	}
	if cursor >= 0 && cursor < len(rooms) {
		p.disc(X(rooms[cursor]), Y(rooms[cursor]), 1.6, cPink, rowID(cursor))
	}
	slices.Reverse(order)
	for k, i := range order { // names of the heaviest and the picked one, where free
		if k >= 8 && i != cursor {
			continue
		}
		name := truncate(rooms[i].Title(), 18)
		lx, ly := int(X(rooms[i])/2)+2, int(Y(rooms[i])/4)
		if lx+len([]rune(name)) > cw {
			lx = int(X(rooms[i])/2) - 2 - len([]rune(name))
		}
		c := cMuted
		if i == cursor {
			c = cPink
		}
		if p.free(lx, ly, len([]rune(name))) || i == cursor {
			p.label(lx, ly, name, c)
		}
	}
	lines := strings.Split(p.String(), "\n")
	for y := range lines {
		label := ""
		switch y {
		case 0:
			label = humanBytes(int64(math.Exp(hi)))
		case ch - 1:
			label = humanBytes(int64(math.Exp(lo)))
		}
		lines[y] = sFaint.Render(fmt.Sprintf("%*s ", axis-1, label)) + lines[y]
	}
	most := fmt.Sprint(maxM)
	lines = append(lines, sFaint.Render(strings.Repeat(" ", axis)+"0 members"+strings.Repeat(" ", max(1, cw-9-len(most)))+most))
	legend := sMuted.Render("up: disk use, across: members, both log scales   ") + heatLegend()
	return append(lines, truncateANSI(legend, w))
}

// roomConstellation is the spaces as bright stars round the middle, each
// joined to its rooms around it, and the rooms in no space scattered as a
// faint field, each where its ID puts it, so they stay put.
func roomConstellation(rooms []deploy.Room, cursor, w, h int) []string {
	cw, ch := max(10, w), max(3, h-1)
	p := newPlot(cw, ch)
	at := map[string]int{}
	var spaces []int
	for i, r := range rooms {
		at[r.ID] = i
		if r.Space() {
			spaces = append(spaces, i)
		}
	}
	W, H := float64(2*cw), float64(4*ch)
	pos := make([][2]float64, len(rooms))
	placed := make([]bool, len(rooms))
	reach := math.Min(W, H) * 0.16
	for k, i := range spaces {
		a := 2 * math.Pi * float64(k) / float64(len(spaces))
		sx, sy := W/2, H/2
		if len(spaces) > 1 {
			sx, sy = W/2+math.Cos(a)*W*0.3, H/2+math.Sin(a)*H*0.3
		}
		pos[i], placed[i] = [2]float64{sx, sy}, true
		kids := rooms[i].Children
		for j, id := range kids {
			c, ok := at[id]
			if !ok || placed[c] {
				continue
			}
			b := 2*math.Pi*float64(j)/float64(len(kids)) + a
			pos[c], placed[c] = [2]float64{sx + math.Cos(b)*reach*2, sy + math.Sin(b)*reach}, true
			p.line(sx, sy, pos[c][0], pos[c][1], 2, mix(cPurple, cFaint, 0.6))
		}
	}
	var loose []int // the rooms in no space: the 300 most lately active drawn, like bubbles' 200
	for i := range rooms {
		if !placed[i] {
			loose = append(loose, i)
		}
	}
	slices.SortStableFunc(loose, func(a, b int) int { return rooms[b].Active.Compare(rooms[a].Active) })
	drawn := make([]bool, len(rooms))
	copy(drawn, placed)
	for _, i := range loose[:min(len(loose), 300)] {
		drawn[i] = true
	}
	if cursor >= 0 && cursor < len(rooms) {
		drawn[cursor] = true
	}
	seed := make([]uint32, len(rooms))
	for i, r := range rooms {
		hsh := fnv.New32a()
		hsh.Write([]byte(r.ID))
		seed[i] = hsh.Sum32()
		if !placed[i] {
			v := seed[i]
			pos[i] = [2]float64{2 + float64(v%1000)/1000*(W-4), 2 + float64(v/1000%1000)/1000*(H-4)}
		}
	}
	now := time.Now()
	for i, r := range rooms {
		if !drawn[i] {
			continue
		}
		size := 0.8 + 0.25*math.Log1p(float64(r.Members))
		if r.Space() {
			size += 0.6
		}
		c := heat(r, now)
		if r.Week > 0 && !still() { // it twinkles, the faster the more was said this week
			t := animT()/10*(0.6+0.5*math.Log1p(float64(r.Week))) + float64(seed[i]%628)/100
			if tw := math.Sin(t); tw > 0.7 {
				c, size = cText, size+0.5*(tw-0.7)/0.3
			}
		}
		if i == cursor {
			c, size = cPink, size+0.4
		}
		p.disc(pos[i][0], pos[i][1], math.Min(size, 2.4), c, rowID(i))
	}
	for _, i := range append(spaces, cursor) {
		if i < 0 || i >= len(rooms) {
			continue
		}
		name := truncate(rooms[i].Title(), 20)
		lx, ly := int(pos[i][0]/2)+2, int(pos[i][1]/4)
		c := cText
		if i == cursor {
			c = cPink
		}
		if p.free(lx, ly, len([]rune(name))) || i == cursor {
			p.label(min(lx, cw-len([]rune(name))), ly, name, c)
		}
	}
	lines := strings.Split(p.String(), "\n")
	legend := sMuted.Render("spaces joined to their rooms, the rest a field of stars, sized by members, twinkling with this week's talk   ") + heatLegend()
	return append(lines, truncateANSI(legend, w))
}

// free is whether n cells from cx, cy are in the canvas with no text yet.
func (p *plot) free(cx, cy, n int) bool {
	if cy < 0 || cy >= p.h || cx < 0 || cx+n > p.w {
		return false
	}
	for x := cx; x < cx+n; x++ {
		if p.text[cy*p.w+x] != 0 {
			return false
		}
	}
	return true
}

// roomWaffle is a hundred squares, each a hundredth of the rooms' disk
// use, coloured by room: the nine heaviest, then the rest.
func roomWaffle(rooms []deploy.Room, cursor, w, h int) []string {
	total := 0.0
	for _, r := range rooms {
		total += float64(r.Bytes())
	}
	if total <= 0 {
		return []string{sMuted.Render("No room has anything on disk that the database could count.")}
	}
	var top []int
	for _, i := range heaviest(rooms) {
		if len(top) < 9 && rooms[i].Bytes() > 0 {
			top = append(top, i)
		}
	}
	// Squares by largest remainder, so they add up to 100.
	n := make([]int, len(top)+1)
	type rem struct {
		k int
		f float64
	}
	var rems []rem
	left := 100
	for k := range n {
		b := total
		if k < len(top) {
			b = float64(rooms[top[k]].Bytes())
		} else {
			for _, i := range top {
				b -= float64(rooms[i].Bytes())
			}
		}
		exact := 100 * b / total
		n[k] = int(exact)
		left -= n[k]
		rems = append(rems, rem{k, exact - float64(n[k])})
	}
	slices.SortStableFunc(rems, func(a, b rem) int { return cmp.Compare(b.f, a.f) })
	for j := 0; j < left; j++ {
		n[rems[j%len(rems)].k]++
	}
	colorOf := func(k int) color.Color {
		if k >= len(top) {
			return cFaint
		}
		if top[k] == cursor {
			return cPink
		}
		return lipgloss.Color(ramp(gradientStops(), float64(k)/8))
	}
	rows := 10
	if h-2 < 10 {
		rows = 5
	}
	cols := 100 / rows
	var squares []int // the room (k) of each square, in order
	for k, c := range n {
		for range c {
			squares = append(squares, k)
		}
	}
	var legend []string
	for k := range n {
		name, b := "the rest", total
		if k < len(top) {
			name, b = rooms[top[k]].Title(), float64(rooms[top[k]].Bytes())
		} else {
			for _, i := range top {
				b -= float64(rooms[i].Bytes())
			}
			if n[k] == 0 && b <= 0 {
				continue
			}
		}
		pct := fmt.Sprintf(" %3d%% ", n[k])
		if n[k] == 0 {
			pct = "  <1% "
		}
		line := lipgloss.NewStyle().Foreground(colorOf(k)).Render("■") + sTitle.Render(pct) +
			sMuted.Render(truncate(name, 28)+"  "+humanBytes(int64(b)))
		if k < len(top) {
			line = mark(rowID(top[k]), line)
		}
		legend = append(legend, line)
	}
	var lines []string
	for y := range max(rows, len(legend)) {
		var b strings.Builder
		if y < rows {
			for x := range cols {
				k := squares[y*cols+x]
				sq := lipgloss.NewStyle().Foreground(colorOf(k)).Render("■")
				if k < len(top) {
					sq = mark(rowID(top[k]), sq)
				}
				b.WriteString(sq + " ")
			}
		} else {
			b.WriteString(strings.Repeat(" ", 2*cols))
		}
		if y < len(legend) {
			b.WriteString("   " + legend[y])
		}
		lines = append(lines, truncateANSI(b.String(), w))
	}
	return append(lines, "", sMuted.Render("each square: 1% of what the rooms take on disk"))
}

// roomAges lists the rooms by when they were last active, the longest
// quiet first, each with a bar as long as its disk use: the big rooms
// nobody uses come together at the top.
func roomAges(rooms []deploy.Room, cursor, w, h int) []string {
	order := heaviest(rooms)
	slices.SortStableFunc(order, func(a, b int) int { return rooms[a].Active.Compare(rooms[b].Active) })
	most := int64(1)
	for _, r := range rooms {
		most = max(most, r.Bytes())
	}
	nameW := min(24, w/4)
	barW := max(4, w-10-nameW-12)
	now := time.Now()
	var lines []string
	for k, i := range order {
		if k == h-2 && len(order) > h-1 { // shortcut: the quietest that fit; the newest are in the list
			lines = append(lines, sFaint.Render(fmt.Sprintf("… and %s active more lately", plural(len(order)-k, "room"))))
			break
		}
		r := rooms[i]
		n := int(math.Round(float64(barW) * float64(r.Bytes()) / float64(most)))
		if r.Bytes() > 0 {
			n = max(1, n)
		}
		c := heat(r, now)
		st := lipgloss.NewStyle().Foreground(cText).Width(nameW)
		if i == cursor {
			c, st = cPink, st.Foreground(cPink)
		}
		name := st.Render(truncate(r.Title(), nameW))
		when := "never"
		if !r.Active.IsZero() {
			when = ago(r.Active)
		}
		line := sFaint.Render(fmt.Sprintf("%-10s", truncate(when, 10))) + name + " " +
			lipgloss.NewStyle().Foreground(c).Render(strings.Repeat("█", n)) + sMuted.Render(strings.Repeat(" ", barW-n)+" "+humanBytes(r.Bytes()))
		lines = append(lines, mark(rowID(i), line))
	}
	return append(lines, truncateANSI(sMuted.Render("last active, quietest first; bars: disk use   ")+heatLegend(), w))
}

// roomServers links the rooms with the most members to the servers their
// members are on, a line a pair, brighter the bigger that server's share.
func roomServers(rooms []deploy.Room, cursor int, self string, w, h int) []string {
	var rs []int
	for i, r := range rooms {
		if len(r.Servers) > 0 {
			rs = append(rs, i)
		}
	}
	if len(rs) == 0 {
		return []string{sMuted.Render("Which servers each room's members are on comes from the database, with the next reload (r).")}
	}
	slices.SortStableFunc(rs, func(a, b int) int { return cmp.Compare(rooms[b].Members, rooms[a].Members) })
	rows := max(2, h-1)
	rs = rs[:min(len(rs), 45)] // up to four a line: each its own row of dots
	if cursor >= 0 && cursor < len(rooms) && len(rooms[cursor].Servers) > 0 && !slices.Contains(rs, cursor) {
		rs[len(rs)-1] = cursor
	}
	totals := map[string]int{}
	for _, i := range rs {
		for s, n := range rooms[i].Servers {
			totals[s] += n
		}
	}
	var servers []string
	for s := range totals {
		servers = append(servers, s)
	}
	slices.SortFunc(servers, func(a, b string) int { return cmp.Or(cmp.Compare(totals[b], totals[a]), cmp.Compare(a, b)) })
	servers = servers[:min(len(servers), rows)]
	labW := min(22, w/5)
	mid := max(6, w-2*labW-2)
	p := newPlot(mid, rows)
	rowOf := func(k, n int) int { return (2*k + 1) * rows / (2 * n) }
	dotOf := func(k, n int) float64 { return float64((2*k + 1) * 4 * rows / (2 * n)) }
	draw := func(k, i int, c0 color.Color) {
		r := rooms[i]
		for sk, s := range servers {
			n := r.Servers[s]
			if n == 0 {
				continue
			}
			share := float64(n) / float64(max(1, r.Members))
			c := c0
			if c == nil {
				c = shade(0.2 + 0.8*share)
			}
			step := 3 - int(math.Round(2*share))
			p.line(0, dotOf(k, len(rs)), float64(2*mid-1), float64(4*rowOf(sk, len(servers))+2), step, c)
		}
	}
	for k, i := range rs {
		if i != cursor {
			draw(k, i, nil)
		}
	}
	if k := slices.Index(rs, cursor); k >= 0 {
		draw(k, cursor, cPink)
	}
	canvas := strings.Split(p.String(), "\n")
	left, right := make([]string, rows), make([]string, rows)
	named := make([]int, rows) // 1 + the room named on each line: the most members, or the picked one
	for k, i := range rs {
		if y := int(dotOf(k, len(rs))) / 4; named[y] == 0 || i == cursor {
			named[y] = i + 1
		}
	}
	shown := 0
	for y, n := range named {
		if n == 0 {
			continue
		}
		shown++
		st := lipgloss.NewStyle().Foreground(cText).Width(labW).Align(lipgloss.Right)
		if n-1 == cursor {
			st = st.Foreground(cPink)
		}
		left[y] = mark(rowID(n-1), st.Render(truncate(rooms[n-1].Title(), labW)))
	}
	for k, s := range servers {
		st := sMuted
		if s == self {
			st = sAccent
		}
		right[rowOf(k, len(servers))] = st.Render(truncate(deploy.Printable(s), labW-5)) + sFaint.Render(fmt.Sprintf(" %d", totals[s]))
	}
	var lines []string
	for y := range rows {
		lines = append(lines, lipgloss.NewStyle().Width(labW).Render(left[y])+" "+canvas[y]+" "+right[y])
	}
	what := fmt.Sprintf("the %s with the most members", plural(len(rs), "room"))
	if shown < len(rs) {
		what += fmt.Sprintf(" (%d named: a taller window names more)", shown)
	}
	legend := sMuted.Render(what+", and the servers they're on: ") +
		swatch(shade(1), "most of a room  ") + swatch(shade(0.2), "a few")
	return append(lines, truncateANSI(legend, w))
}
