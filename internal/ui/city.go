package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── City ───────────────────────────────────────────────────────────
//
// The Dashboard's containers as a skyline at night: a building each, as
// tall as the memory it uses, its windows lit by the CPU; the bridges to
// other networks are bridges over the river. One that died goes dark, a
// deploy puts up cranes, and the sky is the weather (weather.go).

type cityScreen struct {
	dash   *dashboardScreen // reads the server, and keeps what it read
	picked string           // the selected container
	walked bool             // picked by hand: till then it's what's wrong
	tall   map[string]*springBar
	rising bool // a building was still growing in the last frame
	narrow bool
}

func newCityScreen(d *dashboardScreen) *cityScreen {
	return &cityScreen{dash: d, tall: map[string]*springBar{}}
}

func (s *cityScreen) tool()                {}
func (s *cityScreen) name() string         { return "City" }
func (s *cityScreen) title() string        { return s.dash.cfg.Domain + " at night" }
func (s *cityScreen) typing() bool         { return false }
func (s *cityScreen) setCompact(on bool)   { s.narrow = on }
func (s *cityScreen) leave(*config.Config) { s.dash.leave(nil) }
func (s *cityScreen) keys() [][2]string {
	return [][2]string{{"←→", "walk the street"}, {"r", "refresh"}}
}

func (s *cityScreen) enter(c *config.Config) tea.Cmd {
	s.tall, s.walked = map[string]*springBar{}, false // they rise again
	return s.dash.enter(c)
}

// animating: the traffic, the stars and the rain move while it shows;
// hurried is whether they need every frame, as a rising building does.
func (s *cityScreen) animating() bool { return s.dash.st != nil }
func (s *cityScreen) hurried() bool   { return s.rising }

func (s *cityScreen) update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil // the readings are the Dashboard's
	}
	step := 0
	switch k.String() {
	case "r":
		return s.dash.update(msg)
	case "left", "h", "up", "k", "shift+tab":
		step = -1
	case "right", "l", "down", "j", "tab":
		step = 1
	}
	if lots := s.lots(); step != 0 && len(lots) > 0 {
		i := slices.IndexFunc(lots, func(l lot) bool { return l.c.Name == s.picked })
		if i < 0 && step < 0 {
			i = 0
		}
		s.picked, s.walked = lots[(i+step+len(lots))%len(lots)].c.Name, true
	}
	return nil
}

func (s *cityScreen) click(id string) (tea.Cmd, bool) {
	name, ok := strings.CutPrefix(id, "city:")
	if ok {
		s.picked, s.walked = name, true
	}
	return nil, ok
}

// lot is one container's place in the city.
type lot struct {
	c      deploy.Container
	bridge bool
	gone   bool // not running: dark
	site   bool // being deployed: scaffolding
}

// otherNetworks are the parts of a container's name that make it a bridge to
// another network, beside those of roleLine's bridges.
var otherNetworks = []string{"heisenbridge", "hookshot", "postmoogle", "meshtastic"}

func isBridge(name string) bool {
	if strings.Contains(name, "double-puppet") || strings.Contains(name, "draupnir") {
		return false // appservices that bridge nothing
	}
	line, _ := roleLine(name)
	return line == "bridges" || slices.ContainsFunc(otherNetworks, func(n string) bool { return strings.Contains(name, n) })
}

// lotName is what's on the sign: the name without what they all have.
func lotName(name string, n int) string {
	for _, p := range []string{"matrix-mautrix-", "matrix-appservice-"} {
		if s, ok := strings.CutPrefix(name, p); ok {
			return truncate(s, n)
		}
	}
	return roleLabel(name, n)
}

// lots is the city's containers by name, so each stays where it was, the
// bridges last, by the river.
func (s *cityScreen) lots() []lot {
	if s.dash.st == nil {
		return nil
	}
	var out []lot
	for _, c := range s.dash.st.Containers {
		out = append(out, lot{c: c, bridge: isBridge(c.Name), gone: c.State != "running"})
	}
	for name, c := range s.dash.gone {
		if !slices.ContainsFunc(out, func(l lot) bool { return l.c.Name == name }) {
			c.State, c.Status, c.CPU = "gone", "not running", ""
			out = append(out, lot{c: c, bridge: isBridge(name), gone: true})
		}
	}
	for i := range out {
		out[i].site = out[i].gone && s.dash.building()
	}
	slices.SortFunc(out, func(a, b lot) int {
		if a.bridge != b.bridge {
			return b2i(a.bridge) - b2i(b.bridge)
		}
		return strings.Compare(a.c.Name, b.c.Name)
	})
	return out
}

// The picture's rows under the sky: the street, and two for the names.
const (
	streetRows = 3
	bridgeW    = 17
	minLot     = 5 // a building and the gap after it
	maxLot     = 11
)

// canvas is the picture as it's drawn.
type canvas struct {
	w, h  int
	cells [][]mcell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([][]mcell, h)}
	for y := range c.cells {
		c.cells[y] = make([]mcell, w)
		for x := range c.cells[y] {
			c.cells[y][x].r = ' '
		}
	}
	return c
}

func (c *canvas) put(x, y int, m mcell) {
	if x >= 0 && y >= 0 && x < c.w && y < c.h {
		c.cells[y][x] = m
	}
}

// free is whether nothing's been drawn at x, y.
func (c *canvas) free(x, y int) bool {
	return x >= 0 && y >= 0 && x < c.w && y < c.h && c.cells[y][x] == mcell{r: ' '}
}

func (c *canvas) text(x, y int, s string, m mcell) {
	for _, r := range s {
		m.r = r
		c.put(x, y, m)
		x++
	}
}

func (s *cityScreen) view(w, h int) string {
	st := s.dash.st
	if st == nil || len(s.lots()) == 0 || plain || w < 30 || h < 14 { // no room, or no colours, for a picture
		return s.dash.view(w, h)
	}
	if d := s.dash.deploy; d != nil && (d.running || d.unseen) {
		h -= 3 // the deploy's drawer, at the panel's foot
	}
	lots, now := s.lots(), time.Now()
	weather := skyNow(now)
	if i := slices.IndexFunc(lots, func(l lot) bool { return l.c.Name == s.picked }); i < 0 || !s.walked {
		s.picked = lots[0].c.Name
		for _, l := range lots { // what's wrong first
			if l.gone {
				s.picked = l.c.Name
				break
			}
		}
	}
	foot := s.about(lots[slices.IndexFunc(lots, func(l lot) bool { return l.c.Name == s.picked })], w)
	c := newCanvas(w, h-3-lipgloss.Height(foot))
	shown, xs, bw := s.plots(lots, w)
	// The sky is drawn last, where nothing stands: the buildings hide it.
	s.rising = false
	most := 0.0
	for _, l := range lots {
		if !l.bridge {
			most = max(most, l.c.MemPerc)
		}
	}
	for i, l := range shown {
		if l.bridge {
			s.drawBridge(c, l, xs[i])
		} else {
			s.drawBuilding(c, l, xs[i], bw, most)
		}
	}
	for x := range c.w { // the street, as far as the river
		if i := slices.IndexFunc(shown, func(l lot) bool { return l.bridge }); i >= 0 && x >= xs[i] {
			break
		}
		if c.free(x, c.h-streetRows) {
			c.put(x, c.h-streetRows, mcell{r: '▔', c: cFaint})
		}
	}
	for i, l := range shown { // the signs, on two rows so each has room
		width := bw + 1
		if l.bridge {
			width = bridgeW
		}
		name := lotName(l.c.Name, 2*width-2)
		x := min(max(0, xs[i]+(width-1-len([]rune(name)))/2), max(0, c.w-len([]rune(name))))
		ink := mcell{c: cMuted, id: "city:" + l.c.Name}
		switch {
		case l.c.Name == s.picked:
			ink.c, ink.bold = cText, true
		case l.gone && !l.site:
			ink.c = cRed
		}
		c.text(x, c.h-2+i%2, name, ink)
	}
	s.drawSky(c, weather, shown, xs, bw)

	lines := []string{s.headline(lots, weather), ""}
	if len(shown) < len(lots) {
		lines[1] = sFaint.Render(fmt.Sprintf("%d of %d in view: ←→ walks on", len(shown), len(lots)))
	}
	for _, row := range c.cells {
		lines = append(lines, cellLine(row))
	}
	return strings.Join(append(lines, "", foot), "\n")
}

// plots is the lots that fit across w around the picked one, each one's
// left edge, and how wide a building is.
func (s *cityScreen) plots(lots []lot, w int) (shown []lot, xs []int, bw int) {
	houses := 0
	for _, l := range lots {
		houses += b2i(!l.bridge)
	}
	pitch := maxLot
	if houses > 0 {
		pitch = min(maxLot, max(minLot, (w-bridgeW*(len(lots)-houses))/houses))
	}
	width := func(l lot) int {
		if l.bridge {
			return bridgeW
		}
		return pitch
	}
	from := max(0, slices.IndexFunc(lots, func(l lot) bool { return l.c.Name == s.picked }))
	to, used := from+1, width(lots[from])
	for more := true; more; { // out from the picked one, both ways
		more = false
		if to < len(lots) && used+width(lots[to]) <= w {
			used, to, more = used+width(lots[to]), to+1, true
		}
		if from > 0 && used+width(lots[from-1]) <= w {
			used, from, more = used+width(lots[from-1]), from-1, true
		}
	}
	x := (w - used) / 2
	for _, l := range lots[from:to] {
		xs = append(xs, x)
		x += width(l)
	}
	return lots[from:to], xs, pitch - 1
}

// drawBuilding puts l's building on the street at x0.
func (s *cityScreen) drawBuilding(c *canvas, l lot, x0, bw int, most float64) {
	id := "city:" + l.c.Name
	seed := int(noeRand([]int{len(l.c.Name), int(l.c.Name[len(l.c.Name)-1]), int(l.c.Name[len(l.c.Name)/2])}...) % 1e6)
	base := c.h - streetRows - 1
	room := float64(max(3, base-5)) // the roofs and the sky above
	aim := 3.0
	if most > 0 { // the root: one that uses ten times the memory isn't ten times as tall
		aim = max(3, room*math.Sqrt(l.c.MemPerc/most))
	}
	b := s.tall[l.c.Name]
	if b == nil {
		b = &springBar{frame: animFrame}
		s.tall[l.c.Name] = b
	}
	up := int(math.Round(b.ease(aim)))
	s.rising = s.rising || b.moving()
	if up < 1 {
		return
	}
	on := l.c.Name == s.picked
	tint := color.Color([]ac{cPurple, cPink, cMint, mix(cPurple, cMint, 0.5), cAmber, mix(cPurple, cPink, 0.5)}[seed%6])
	wall, side, unlit := dimTo(tint, 0.76), dimTo(tint, 0.84), dimTo(tint, 0.62)
	if on {
		wall, side, unlit = dimTo(tint, 0.62), dimTo(tint, 0.72), dimTo(tint, 0.45)
	}
	if l.gone {
		wall, side = dimTo(cFaint, 0.62), dimTo(cFaint, 0.72)
	}
	load := min(1, math.Sqrt(l.c.CPUPerc()/100)) // of a core: most services idle near nothing
	t := int(animT())
	for r := range up {
		y := base - r
		for x := range bw {
			m := mcell{r: ' ', bg: wall, id: id}
			if x == bw-1 && bw > 4 {
				m.bg = side
			}
			switch {
			case l.site: // scaffolding
				m = mcell{r: []rune("╫┼╪")[(x+r)%3], c: dimTo(cAmber, 0.45), id: id}
			case x%2 == 1 && x < bw-b2i(bw > 4) && r > 0 && (r < up-1 || up < 4):
				m.r, m.c = '▪', unlit
				if l.gone {
					m.c = dimTo(cFaint, 0.45)
					break
				}
				// Each window has its own moment to light up and go out.
				turn := int(noeRand(seed, x, r, 3) % 600)
				if rank := noeRand(seed, x, r, (t+turn)/600) % 1000; float64(rank) < 1000*(0.10+0.85*load) || x == 1 && r == 1 { // someone's always in while it runs
					m.c = cAmber
					if l.c.Health == "unhealthy" {
						m.c = cRed
					}
				}
			}
			c.put(x0+x, y, m)
		}
	}
	// The roof.
	top, mid := base-up, x0+bw/2
	switch roof := seed / 6 % 4; {
	case l.site:
	case roof == 0 || l.c.Health == "unhealthy": // a mast, its light blinking
		light := mcell{r: '•', c: dimTo(cRed, 0.5), id: id}
		if t/8%3 == 0 && !l.gone {
			light.c = cRed
		}
		c.put(mid, top, mcell{r: '│', c: cFaint, id: id})
		c.put(mid, top-1, light)
	case roof == 1: // set back
		for x := 1; x < bw-1; x++ {
			c.put(x0+x, top, mcell{r: '▄', c: wall, id: id})
		}
	case roof == 2 && bw > 4: // a water tank
		c.put(x0+1, top, mcell{r: '▟', c: wall, id: id})
		c.put(x0+2, top, mcell{r: '▙', c: wall, id: id})
	}
	if s.dash.building() && (l.site || seed%4 == 0 || lotName(l.c.Name, 40) == s.dash.working()) {
		drawCrane(c, x0+bw-1, top, t)
	}
}

// drawCrane puts a crane on the roof at x, its load going up and down.
func drawCrane(c *canvas, x, top, t int) {
	ink := mcell{c: cAmber}
	for i := range 4 {
		ink.r = '┃'
		c.put(x, top-i, ink)
	}
	c.text(x-1, top-4, "╾╋━━━━╸", ink)
	drop := 1 + (t/6+x)%3
	for i := range drop {
		c.put(x+4, top-3+i, mcell{r: '│', c: cFaint})
	}
	c.put(x+4, top-3+drop, mcell{r: '▪', c: cMuted})
}

// drawBridge hangs l's bridge over the river at x0: two towers, the cables
// between them, and what it carries crossing as lights.
func (s *cityScreen) drawBridge(c *canvas, l lot, x0 int) {
	id := "city:" + l.c.Name
	water := c.h - streetRows
	deck, t := water-2, animT()
	steel, road := dimTo(cPink, 0.25), dimTo(cPink, 0.5)
	if l.c.Name == s.picked {
		steel, road = cPink, dimTo(cPink, 0.25)
	}
	if l.c.Health == "unhealthy" {
		steel = cAmber
	}
	if l.gone {
		steel, road = dimTo(cFaint, 0.3), dimTo(cFaint, 0.3)
	}
	const rows, left, right = 5, 4, bridgeW - 5
	// The cables, in dots: up to each tower, and sagging between them.
	p := newPlot(bridgeW, rows)
	height := func(x float64) float64 { // dots down from the towers' tops
		l, r := 2*left+1.0, 2*right+1.0
		switch {
		case x < l:
			return (l - x) / l * (4*rows - 2)
		case x > r:
			return (x - r) / (2*bridgeW - r) * (4*rows - 2)
		}
		d := (x - (l+r)/2) / ((r - l) / 2)
		return (1 - d*d) * (4*rows - 5)
	}
	for x := 1; x < 2*bridgeW; x++ {
		p.line(float64(x-1), height(float64(x-1)), float64(x), height(float64(x)), 1, steel)
	}
	broken := func(x int) bool { return l.gone && !l.site && x > left+2 && x < right-2 }
	for y := range rows {
		for x := range bridgeW {
			if bits := p.bits[y*bridgeW+x]; bits != 0 && !broken(x) {
				c.put(x0+x, deck-rows+y, mcell{r: 0x2800 + rune(bits), c: steel, id: id})
			}
		}
	}
	for x := range bridgeW {
		if !broken(x) {
			c.put(x0+x, deck, mcell{r: '━', c: road, id: id})
		}
		for i := range 2 { // the river, its waves drifting
			wave := mcell{r: ' ', id: id}
			if noeRand(x0+x+int(t/9)*(1-2*i), i)%3 == 0 {
				wave = mcell{r: '~', c: dimTo(cPurple, 0.6), id: id}
			}
			c.put(x0+x, deck+1+i, wave)
		}
	}
	for _, x := range []int{left, right} {
		for y := deck - rows; y <= deck+1; y++ {
			c.put(x0+x, y, mcell{r: '┃', c: steel, id: id})
		}
	}
	if l.gone {
		return
	}
	cars := 1 + int(5*min(1, math.Sqrt(l.c.CPUPerc()/100)))
	for i := range cars {
		x := math.Mod(t*0.35+float64(i*bridgeW)/float64(cars), bridgeW)
		ink := color.Color(cAmber)
		if i%2 == 1 { // the other way, seen from behind
			x, ink = bridgeW-1-x, cRed
		}
		c.put(x0+int(x), deck, mcell{r: '•', c: ink, id: id})
	}
}

// drawSky fills what nothing stands in: stars and a moon, clouds, rain.
func (s *cityScreen) drawSky(c *canvas, weather sky, shown []lot, xs []int, bw int) {
	ground, t := c.h-streetRows, animT()
	sky := func(x, y int, m mcell) {
		if y < ground && c.free(x, y) {
			c.put(x, y, m)
		}
	}
	if weather >= skyCloud {
		cloud := mcell{c: dimTo(cMuted, 0.55)}
		for i, art := range [][]string{{"   ▄▟██▙▄▖  ", " ▗▟████████▙▖"}, {"  ▗▟█▙▄ ", "▗▟█████▙▖"}, {"    ▄▟█▙▄▟█▙▖   ", " ▄▟███████████▙▄"}} {
			x0 := (i*c.w*2/5+int(t*(0.10+0.04*float64(i)))+c.w/6)%(c.w+20) - 18
			for dy, l := range art {
				for dx, r := range []rune(l) {
					if r != ' ' {
						cloud.r = r
						sky(x0+dx, i%2+dy, cloud)
					}
				}
			}
		}
	}
	if weather == skyStorm && boltLit() { // down on the one that died
		for i, l := range shown {
			if !l.gone {
				continue
			}
			mid := xs[i] + bw/2
			if l.bridge {
				mid = xs[i] + bridgeW/2
			}
			end, _ := bolt(0, ground)
			for y := 2; y < ground; y++ { // its wander, pulled in so it ends there
				x, r := bolt(0, y)
				sky(mid+x-end*y/ground, y, mcell{r: r, c: cAmber, bold: true})
			}
			break
		}
	}
	if weather >= skyRain {
		for y := range ground {
			for x := range c.w {
				if d := raindrop(x, y, ground); d != 0 {
					sky(x, y, mcell{r: d, c: rainInk()})
				}
			}
		}
		return
	}
	if weather == skyClear {
		for dy, l := range []string{" ▗▟█▀", " ██▌ ", " ▝▜█▄"} {
			for dx, r := range []rune(l) {
				if r != ' ' {
					sky(c.w-9+dx, dy, mcell{r: r, c: mix(cText, cAmber, 0.4)})
				}
			}
		}
	}
	for y := range ground * 2 / 3 {
		for x := range c.w {
			r := noeRand(x, y, 4242)
			if r%(47+uint64(weather)*80) != 0 {
				continue
			}
			star := mcell{r: []rune("··⋅✦")[r/1000%4], c: dimTo(cMuted, 0.45)}
			if (int(t)+int(r/7%90))%90 < 6 { // a twinkle now and then
				star.c = cText
			}
			sky(x, y, star)
		}
	}
}

// headline counts the city's lights and says the weather in words.
func (s *cityScreen) headline(lots []lot, weather sky) string {
	dark := 0
	for _, l := range lots {
		dark += b2i(l.gone)
	}
	out := sGood.Render("●") + sMuted.Render(fmt.Sprintf(" %d lit", len(lots)-dark))
	switch {
	case s.dash.building():
		out += sFaint.Render(" · ") + sWarn.Render("a deploy is at work")
	case dark > 0:
		out += sFaint.Render(" · ") + sBad.Render(fmt.Sprintf("%d dark", dark))
	}
	out += sFaint.Render(" · ") + sMuted.Render([]string{"a clear night", "clouds: something needs a look", "rain: overloaded, or not answering", "a storm: something just went down"}[weather])
	if s.dash.err != nil {
		out += sFaint.Render(" · ") + sBad.Render("✗ "+s.dash.err.Error())
	}
	return out
}

// about is the picked one in words, its figures on a second line where
// it's narrow.
func (s *cityScreen) about(l lot, w int) string {
	out := sAccent.Render("▌ ") + sTitle.Render(strings.TrimPrefix(l.c.Name, "matrix-"))
	state := sGood
	switch {
	case l.gone && !l.site:
		state = sBad
	case l.gone, l.c.Health == "unhealthy":
		state = sWarn
	}
	out += "  " + state.Render(l.c.Status)
	if l.gone {
		return out
	}
	if l.c.Health == "unhealthy" {
		out += state.Render(" · unhealthy")
	}
	mem, _, _ := strings.Cut(l.c.Mem, " / ")
	if mem != "" {
		if w < 70 {
			out += "\n"
		}
		out += sMuted.Render("  memory ") + lipgloss.NewStyle().Foreground(cText).Render(mem) +
			sMuted.Render("  cpu ") + lipgloss.NewStyle().Foreground(cText).Render(l.c.CPU)
	}
	if l.c.Restarts > 0 {
		out += sFaint.Render(fmt.Sprintf("  %d restarts", l.c.Restarts))
	}
	return out
}
