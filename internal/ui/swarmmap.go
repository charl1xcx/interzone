package ui

import (
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"

	"interzone/internal/deploy"
	"interzone/internal/geo"
)

// ── The Host screen's swarm map ────────────────────────────────────
//
// Iran drawn in braille dots (2×4 to a cell), the hosting node and every
// peer it's connected to placed by their IPs (geo), a line to each, and
// comets running along them as bitswap moves data: in toward the node,
// out toward the peer. Peers abroad sit on the map's edge, toward their
// country. The node only knows its own connections; the faint dotted lines
// between peers are a guess (a small private swarm tends to connect every
// node to every other), and the legend says so.
//
// The big map (interzone-mirror's node, mapScene.big) adds provinces,
// cities and seas, sonar pings spreading from the node, a breathing glow, and
// ripples where peers come and go.

// The part of the world Iran is fitted into, in degrees, and its middle.
// A box of another shape shows more of the region around it.
const (
	mapLonMin, mapLonMax = 43.6, 63.7 // Iran, 44.0 to 63.3, and a little room
	mapLatMin, mapLatMax = 24.8, 40.0
	iranLon, iranLat     = 53.7, 32.4
)

var mapKx = math.Cos(32.4 * math.Pi / 180) // a degree of longitude is shorter here

// The world map (mapScene.world): every longitude, from 75°N to 56°S, a
// degree of longitude as long as one of latitude.
const worldLatMin, worldLatMax = -56.0, 75.0

// Layers: a cell takes the colour of the highest one drawn into it.
const (
	layerGrid = iota + 1 // under the land: only the sea shows it
	layerFill
	layerProvince
	layerNeighbour
	layerSonar
	layerBorder
	layerCity
	layerGuess
	layerLink
	layerLive
	layerRipple
	layerPulseIn
	layerPulseOut
	layerText
)

// peerRate is how fast bitswap moves data with a peer, bytes a second.
type peerRate struct{ in, out float64 }

// ripple is a ring spreading from where a peer came or went.
type ripple struct {
	addr  netip.Addr
	start float64 // the scene's phase when it began
	join  bool
}

const rippleSecs = 2.4

// mapScene is everything a frame of the map shows.
type mapScene struct {
	st      *deploy.HostStats
	rates   map[string]peerRate
	phase   float64 // seconds into the animation
	ripples []ripple
	big     bool               // the full-screen map: details and every animation
	home    *geo.Place         // where the user says the node is, over its address's place
	fed     string             // what the dots are when they aren't IPFS peers; no guessed links then
	fx      mapFX              // the radar effects that are on
	names   bool               // label each spot with its busiest peer's ID, not its place
	world   bool               // the whole world, not Iran and around it (big maps only)
	weight  map[string]float64 // by peer ID: what sizes its marker (users, requests); none, all alike
	sizeBy  string             // what weight is, for the legend: "users"
	fail    map[string]bool    // by peer ID: sending to it fails (lightning, an ember)
	focus   string             // a peer ID: its spot in focus, the rest dimmed
	clock   string             // a replay's time, in the corner
	cables  bool               // links follow the likeliest way over the cables, not an arc
	zoom    float64            // how far in, + and -: 1 (or 0) all of it
}

// markCell marks a map row, so a click finds its cell: mouse.go.
func markCell(row int, s string) string { return mark("mapc:"+strconv.Itoa(row), s) }

// lastMap is the map last drawn, to find what a click on it is over.
var lastMap *mapCanvas

// zoomTo scales the map up z times, with at in its middle.
func (c *mapCanvas) zoomTo(z float64, at [2]float64) {
	if z <= 1 {
		return
	}
	c.scale *= z
	c.ox = float64(c.w) - (at[0]-c.lonMin)*c.kx*c.scale
	c.oy = float64(2*c.h) - (c.latMax-at[1])*c.scale
}

// countryAt is the country under a cell, "" for the sea.
func (c *mapCanvas) countryAt(cx, cy int) string {
	lon, lat := c.unproject(float64(cx*2+1), float64(cy*4+2))
	shapes := geo.Shapes
	if c.world {
		shapes = geo.World
	}
	for _, s := range shapes {
		if inside(lon, lat, s.Ring) {
			return s.Country
		}
	}
	return ""
}

type mapCell struct {
	bits  uint8
	layer int
	style int    // index into the canvas's palette
	text  string // a marker or a label's letter, drawn instead of the dots
}

type mapCanvas struct {
	w, h               int // cells
	cells              []mapCell
	palette            []lipgloss.Style
	styles             map[string]int
	scale              float64 // dots a degree (of latitude)
	ox, oy             float64 // dot offset of lonMin, latMax
	world              bool
	lonMin, latMax, kx float64
}

func newMapCanvas(w, h int, world bool) *mapCanvas {
	c := &mapCanvas{w: w, h: h, cells: make([]mapCell, w*h), styles: map[string]int{}, world: world,
		lonMin: mapLonMin, latMax: mapLatMax, kx: mapKx}
	gw, gh := (mapLonMax-mapLonMin)*mapKx, mapLatMax-mapLatMin
	if world {
		c.lonMin, c.latMax, c.kx = -180, worldLatMax, 1
		gw, gh = 360, worldLatMax-worldLatMin
	}
	c.scale = min(float64(2*w)/gw, float64(4*h)/gh)
	c.ox = (float64(2*w) - gw*c.scale) / 2
	c.oy = (float64(4*h) - gh*c.scale) / 2
	return c
}

// style is the palette index of a colour, bold or not.
func (c *mapCanvas) style(col ac, bold bool) int {
	key := fmt.Sprint(col.Light, col.Dark, bold)
	if i, ok := c.styles[key]; ok {
		return i
	}
	c.palette = append(c.palette, lipgloss.NewStyle().Foreground(col).Bold(bold))
	c.styles[key] = len(c.palette) - 1
	return len(c.palette) - 1
}

type mixKey struct {
	a, b ac
	t    float64
}

var mixed = map[mixKey]ac{} // blending is slow, and a frame asks for the same few thousands of times

// mix is a between a and b: t 0 is a, 1 is b, in both of a theme's shades.
func mix(a, b ac, t float64) ac {
	t = math.Round(math.Max(0, math.Min(1, t))*8) / 8 // 9 steps, so the palette stays small
	k := mixKey{a, b, t}
	if m, ok := mixed[k]; ok {
		return m
	}
	blend := func(x, y string) string {
		cx, err1 := colorful.Hex(x)
		cy, err2 := colorful.Hex(y)
		if err1 != nil || err2 != nil {
			return x
		}
		return cx.BlendLab(cy, t).Clamped().Hex()
	}
	mixed[k] = ac{Light: blend(a.Light, b.Light), Dark: blend(a.Dark, b.Dark)}
	return mixed[k]
}

// project turns lon/lat into dot coordinates.
func (c *mapCanvas) project(lon, lat float64) (float64, float64) {
	return c.ox + (lon-c.lonMin)*c.kx*c.scale, c.oy + (c.latMax-lat)*c.scale
}

func (c *mapCanvas) unproject(x, y float64) (float64, float64) {
	return c.lonMin + (x-c.ox)/c.scale/c.kx, c.latMax - (y-c.oy)/c.scale
}

var brailleBit = [4][2]uint8{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

func (c *mapCanvas) dot(x, y, layer, style int) {
	if x < 0 || y < 0 || x >= 2*c.w || y >= 4*c.h {
		return
	}
	cell := &c.cells[(y/4)*c.w+x/2]
	cell.bits |= brailleBit[y%4][x%2]
	if layer >= cell.layer {
		cell.layer, cell.style = layer, style
	}
}

func (c *mapCanvas) dotf(x, y float64, layer, style int) {
	c.dot(int(math.Round(x)), int(math.Round(y)), layer, style)
}

// arc is the point t of the way along a link, bowed northward like a
// flight path (a little, on Iran's map), the same both ways.
func (c *mapCanvas) arc(x0, y0, x1, y1, t float64) (float64, float64) {
	x, y := x0+(x1-x0)*t, y0+(y1-y0)*t
	dx, dy := x1-x0, y1-y0
	nx, ny := -dy, dx // perpendicular, as long as the link
	if ny > 0 || ny == 0 && nx < 0 {
		nx, ny = -nx, -ny
	}
	bend := 0.18 // like a flight path
	if !c.world {
		bend = 0.08 // close up, a gentler bow
	}
	bow := bend * 4 * t * (1 - t) // most in the middle
	return x + nx*bow, y + ny*bow
}

// thickCurve draws a link thick dots wide: copies of the curve beside it.
func (c *mapCanvas) thickCurve(x0, y0, x1, y1 float64, thick, layer, style int) {
	d := math.Max(1, math.Hypot(x1-x0, y1-y0))
	nx, ny := -(y1-y0)/d, (x1-x0)/d
	for i := range thick {
		o := float64(i) - float64(thick-1)/2
		c.curve(x0+nx*o, y0+ny*o, x1+nx*o, y1+ny*o, layer, style)
	}
}

// arrows marks which way a link's traffic mostly goes: an arrowhead near
// the end it goes to, mint coming to this server, pink leaving it, one
// at each end when it goes both ways about as much.
func (c *mapCanvas) arrows(sx, sy, nx, ny float64, r peerRate) {
	if math.Hypot(nx-sx, ny-sy) < 16 { // too short to show one
		return
	}
	head := func(fromX, fromY, toX, toY float64, col ac) {
		x, y := c.arc(fromX, fromY, toX, toY, 0.78)
		bx, by := c.arc(fromX, fromY, toX, toY, 0.74)
		glyphs := []string{"→", "↘", "↓", "↙", "←", "↖", "↑", "↗"}
		i := int(math.Round(math.Atan2(y-by, x-bx)/(math.Pi/4)+8)) % 8
		c.put(int(x)/2, int(y)/4, glyphs[i], layerLive, c.style(col, true))
	}
	if r.in > 0 && r.in >= r.out/2 {
		head(nx, ny, sx, sy, cMint)
	}
	if r.out > 0 && r.out >= r.in/2 {
		head(sx, sy, nx, ny, cPink)
	}
}

// curve draws a link along arc, every dot of it.
func (c *mapCanvas) curve(x0, y0, x1, y1 float64, layer, style int) {
	n := int(1.3*math.Hypot(x1-x0, y1-y0)) + 1
	for i := 0; i <= n; i++ {
		x, y := c.arc(x0, y0, x1, y1, float64(i)/float64(n))
		c.dotf(x, y, layer, style)
	}
}

// line draws from one dot to another, every step'th dot of it.
func (c *mapCanvas) line(x0, y0, x1, y1 float64, step, layer, style int) {
	n := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0)))
	for i := 0; i <= n; i += step {
		t := 0.0
		if n > 0 {
			t = float64(i) / float64(n)
		}
		c.dotf(x0+(x1-x0)*t, y0+(y1-y0)*t, layer, style)
	}
}

// free says whether text can go in a cell: nothing written there, and
// nothing above layer drawn.
func (c *mapCanvas) free(cx, cy, layer int) bool {
	if cx < 0 || cy < 0 || cx >= c.w || cy >= c.h {
		return false
	}
	cell := c.cells[cy*c.w+cx]
	return cell.text == "" && cell.layer <= layer
}

// put writes text from a cell rightwards, over anything up to layer.
func (c *mapCanvas) put(cx, cy int, s string, layer, style int) bool {
	r := []rune(s)
	cx = clampInt(cx, 0, c.w-len(r))
	if cy < 0 || cy >= c.h || cx < 0 {
		return false
	}
	for i := range r {
		if !c.free(cx+i, cy, layer) {
			return false
		}
	}
	for i, ch := range r {
		c.cells[cy*c.w+cx+i] = mapCell{layer: layerText, style: style, text: string(ch)}
	}
	return true
}

// label puts text beside a cell: right of it, else left, else below.
func (c *mapCanvas) label(cx, cy int, s string, layer, style int) bool {
	n := len([]rune(s))
	return c.put(cx+1, cy, s, layer, style) || c.put(cx-n, cy, s, layer, style) || c.put(cx-n/2, cy+1, s, layer, style)
}

func (c *mapCanvas) render() []string {
	// Each style's codes, from rendering a stand-in once: Render per run is slow.
	wrap := make([][2]string, len(c.palette))
	for i, st := range c.palette {
		before, after, _ := strings.Cut(st.Render("\x00"), "\x00")
		wrap[i] = [2]string{before, after}
	}
	rows := make([]string, c.h)
	for y := range c.h {
		var b, run strings.Builder
		runStyle := -1
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if runStyle < 0 {
				b.WriteString(run.String())
			} else {
				b.WriteString(wrap[runStyle][0] + run.String() + wrap[runStyle][1])
			}
			run.Reset()
		}
		for x := range c.w {
			cell := c.cells[y*c.w+x]
			ch, st := " ", -1
			switch {
			case cell.text != "":
				ch, st = cell.text, cell.style
			case cell.bits != 0:
				ch, st = string(rune(0x2800+int(cell.bits))), cell.style
			}
			if st != runStyle {
				flush()
				runStyle = st
			}
			run.WriteString(ch)
		}
		flush()
		rows[y] = b.String()
	}
	return rows
}

// inside says whether a point is inside a ring (even-odd).
func inside(x, y float64, ring [][2]float64) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		xi, yi, xj, yj := ring[i][0], ring[i][1], ring[j][0], ring[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

// mapNode is a spot on the map: the hosting node, or the peers in one town
// or one country abroad.
type mapNode struct {
	x, y   float64 // dots
	key    string  // its group: country/town
	label  string
	abroad bool
	edge   string  // the arrow an abroad marker points with
	region string  // what's shaded for it: its country on the world map, its province in Iran
	weight float64 // its peers' weights, added up
	peers  int
	rate   peerRate
	top    string  // its busiest peer
	topAt  float64 // and that one's rate
	lit    float64 // how brightly the sonar lights it, 0 to 1
	fail   bool    // sending to one of its peers fails
	focus  bool    // in focus (mapScene.focus)
	lonLat [2]float64
	known  bool // lonLat is where it is
}

// edgePoint is where the line from Iran's middle toward x, y leaves the
// map, a little inside it, and which way it points.
func (c *mapCanvas) edgePoint(x, y float64) (float64, float64, string) {
	cx, cy := c.project(iranLon, iranLat)
	dx, dy := x-cx, y-cy
	if dx == 0 && dy == 0 {
		dx = 1
	}
	maxX, maxY := float64(2*c.w-3), float64(4*c.h-5)
	t := math.Inf(1)
	for _, s := range []float64{(2 - cx) / dx, (maxX - cx) / dx, (4 - cy) / dy, (maxY - cy) / dy} {
		if s > 0 && s < t {
			t = s
		}
	}
	ex, ey := cx+dx*t, cy+dy*t
	arrow := "▸"
	switch {
	case math.Abs(ex-2) < 1:
		arrow = "◂"
	case math.Abs(ey-4) < 1:
		arrow = "▴"
	case math.Abs(ey-maxY) < 1:
		arrow = "▾"
	}
	return ex, ey, arrow
}

// place puts a located address on the map: in Iran at its town, abroad on
// the edge toward its country.
func (c *mapCanvas) place(p geo.Place, label string) (n *mapNode) {
	defer func() { n.lonLat, n.known = [2]float64{p.Lon, p.Lat}, true }()
	x, y := c.project(p.Lon, p.Lat)
	if c.world && p.Country != "IR" { // abroad, at its country's middle
		if label == "" {
			label = p.Country
		}
		return &mapNode{x: x, y: y, label: label}
	}
	if p.Country == "IR" {
		x, y = math.Round(x/2)*2+0.5, math.Round(y/4)*4+1.5 // the middle of its cell
		if label == "" {
			label = p.Town
		}
		return &mapNode{x: x, y: y, label: label}
	}
	ex, ey, arrow := c.edgePoint(x, y)
	if label == "" {
		label = p.Country
	} else {
		label += " (" + p.Country + ")"
	}
	return &mapNode{x: ex, y: ey, label: label, abroad: true, edge: arrow}
}

// placeAddr is where an address goes, "?" on the bottom edge if nowhere,
// and the key of its group.
func (c *mapCanvas) placeAddr(a netip.Addr) (*mapNode, string) {
	if p, ok := geo.Locate(a); ok {
		n := c.place(p, "")
		switch {
		case c.world:
			n.region = p.Country
		case !n.abroad:
			n.region = p.Province
		}
		return n, p.Country + "/" + p.Town
	}
	x, y, arrow := c.edgePoint(c.project(iranLon, mapLatMin-10))
	return &mapNode{x: x, y: y, abroad: true, edge: arrow, label: "?"}, "?"
}

var land struct {
	key string
	c   *mapCanvas
}

// landCanvas is a canvas with the land drawn, which doesn't move: it is
// drawn once for a size and theme and copied for each frame.
func landCanvas(w, h int, big, world, cables bool, zoom float64, at [2]float64) *mapCanvas {
	key := fmt.Sprint(w, h, big, world, cables, zoom, at, cutCables, cFaint, cMuted, cPurple, cPink, cMint, cAmber, cPanel)
	if land.key != key {
		land.key, land.c = key, drawLand(w, h, big, world, zoom, at)
		if cables {
			land.c.drawCables()
		}
	}
	b := *land.c
	b.cells, b.palette, b.styles = slices.Clone(b.cells), slices.Clone(b.palette), maps.Clone(b.styles)
	return &b
}

func drawLand(w, h int, big, world bool, zoom float64, mid [2]float64) *mapCanvas {
	c := newMapCanvas(w, h, world)
	c.zoomTo(zoom, mid)
	// The land: an even, soft fill with a brighter coast, worked out per
	// dot, so countries inside a continent don't each draw a border; then
	// Iran's provinces and its border coloured along the theme's ramp.
	shapes, iran := geo.Shapes, []geo.Shape(nil)
	if world {
		shapes = geo.World
	}
	for _, s := range geo.Shapes {
		if s.Country == "IR" {
			iran = append(iran, s)
		}
	}
	dw, dh := 2*w, 4*h
	onLand, inIR := landMask(c, shapes), landMask(c, iran)
	// Off the canvas counts as land, so land cut off by its edge has no coast there.
	at := func(m []bool, x, y int) bool { return x < 0 || y < 0 || x >= dw || y >= dh || m[y*dw+x] }
	fill, home := c.style(mix(cFaint, cMuted, 0.1), false), c.style(mix(cFaint, cPurple, 0.3), false)
	coast := c.style(mix(cFaint, cMuted, 0.55), false)
	// Close up, Iran's relief: lakes, mountain ridges and desert sand.
	detail := big && !world
	var lake, ridge, sand []bool
	if detail {
		lake, ridge, sand = landMask(c, geo.Lakes), landMask(c, geo.Ranges), landMask(c, geo.Deserts)
	}
	water, shore := c.style(mix(cMint, cPurple, 0.5), false), c.style(mix(cMint, cFaint, 0.3), false)
	peak, dune := c.style(mix(mix(cAmber, cPink, 0.5), cFaint, 0.35), false), c.style(mix(cAmber, cFaint, 0.5), false)
	for y := range dh {
		for x := range dw {
			i := y*dw + x
			switch {
			case !onLand[i]:
			case !at(onLand, x-1, y) || !at(onLand, x+1, y) || !at(onLand, x, y-1) || !at(onLand, x, y+1):
				c.dot(x, y, layerNeighbour, coast)
			case detail && lake[i]:
				if !at(lake, x-1, y) || !at(lake, x+1, y) || !at(lake, x, y-1) || !at(lake, x, y+1) {
					c.dot(x, y, layerNeighbour, shore)
				} else if (x+2*y)%3 == 0 {
					c.dot(x, y, layerFill, water)
				}
			case detail && inIR[i] && ridge[i] && chevron(x, y):
				c.dot(x, y, layerFill, peak)
			case detail && inIR[i] && sand[i]:
				if (x*7+y*13+x*y)%11 == 0 { // sand, scattered
					c.dot(x, y, layerFill, dune)
				}
			case x%2 != 0 || y%4 != 0: // one dot a cell at most: an even, quiet texture
			case inIR[y*dw+x] && (world || (x/2+y/4)%2 == 0): // close up, every other cell
				c.dot(x, y, layerFill, home)
			case !inIR[y*dw+x] && world: // close up, the neighbours are only their coast
				c.dot(x, y, layerFill, fill)
			}
		}
	}
	ring := func(r [][2]float64, step, layer int, col func(t float64) int) {
		for i := range r {
			a, b := r[i], r[(i+1)%len(r)]
			x0, y0 := c.project(a[0], a[1])
			x1, y1 := c.project(b[0], b[1])
			c.line(x0, y0, x1, y1, step, layer, col(float64(i)/float64(len(r))))
		}
	}
	if detail {
		prov := c.style(mix(mix(cFaint, cPurple, 0.35), cMuted, 0.3), false) // clear, but under the border
		for _, p := range geo.Provinces {
			ring(p.Ring, 2, layerProvince, func(float64) int { return prov })
		}
		river := c.style(mix(cMint, cPurple, 0.35), false)
		for _, r := range geo.Rivers { // lines, not rings: no closing segment
			for i := 1; i < len(r.Ring); i++ {
				x0, y0 := c.project(r.Ring[i-1][0], r.Ring[i-1][1])
				x1, y1 := c.project(r.Ring[i][0], r.Ring[i][1])
				n := int(max(math.Abs(x1-x0), math.Abs(y1-y0)))
				for k := 0; k <= n; k++ { // Iran's stretch only: abroad they'd read as borders
					t := float64(k) / float64(max(1, n))
					if x, y := int(x0+(x1-x0)*t+0.5), int(y0+(y1-y0)*t+0.5); x >= 0 && y >= 0 && x < dw && y < dh && inIR[y*dw+x] {
						c.dot(x, y, layerProvince, river)
					}
				}
			}
		}
	}
	for _, s := range iran {
		// The ramp goes there and back, so it has no seam.
		ring(s.Ring, 1, layerBorder, func(t float64) int {
			t = 1 - math.Abs(2*t-1)
			if t < 0.5 {
				return c.style(mix(cPurple, cPink, t*2), false)
			}
			return c.style(mix(cPink, cMint, t*2-1), false)
		})
	}
	return c
}

// landMask is which of c's dots are inside any of shapes.
func landMask(c *mapCanvas, shapes []geo.Shape) []bool {
	dw, dh := 2*c.w, 4*c.h
	m := make([]bool, dw*dh)
	for _, s := range shapes {
		// Only the dots in the ring's box are tested.
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, p := range s.Ring {
			x, y := c.project(p[0], p[1])
			x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
		}
		for y := max(0, int(y0)); y <= min(dh-1, int(y1)); y++ {
			for x := max(0, int(x0)); x <= min(dw-1, int(x1)); x++ {
				if lon, lat := c.unproject(float64(x)+0.5, float64(y)+0.5); !m[y*dw+x] && inside(lon, lat, s.Ring) {
					m[y*dw+x] = true
				}
			}
		}
	}
	return m
}

// swarmMap draws a scene in w×h cells: the map, then two rows of legend.
func swarmMap(sc mapScene, w, h int) []string {
	h -= 2
	if !sc.big {
		// As wide as the map needs at this height, if the width allows.
		gw, gh := (mapLonMax-mapLonMin)*mapKx, mapLatMax-mapLatMin
		w = min(w, int(math.Ceil(float64(4*h)*gw/gh/2)))
	}
	st := sc.st
	at := [2]float64{iranLon, iranLat} // zoomed in, the middle: this node
	if sc.home != nil {
		at = [2]float64{sc.home.Lon, sc.home.Lat}
	} else if len(st.Self) > 0 {
		if p, ok := locate(st.Self[0]); ok {
			at = [2]float64{p.Lon, p.Lat}
		}
	}
	c := landCanvas(w, h, sc.big, sc.world && sc.big, sc.cables, max(1, sc.zoom), at)
	lastMap = c
	breath := swing(sc.phase, 3) // 0 to 1 and back, every 3 seconds

	// Where the node is, and its peers, grouped by town or country.
	var self *mapNode
	if sc.home != nil {
		self = c.place(*sc.home, "you")
	}
	for _, a := range st.Self {
		if self != nil {
			break
		}
		if p, ok := geo.Locate(a); ok {
			self = c.place(p, "you")
			break
		}
	}
	if self == nil {
		x, y := c.project(iranLon, iranLat)
		self = &mapNode{x: x, y: y, label: "you (place unknown)", lonLat: [2]float64{iranLon, iranLat}, known: true}
	}
	groups := map[string]*mapNode{}
	var nodes []*mapNode
	for _, p := range st.PeerList {
		n0, key := c.placeAddr(p.Addr)
		n := groups[key]
		if n == nil {
			n = n0
			n.key = key
			groups[key] = n
			nodes = append(nodes, n)
		}
		n.peers++
		n.weight += sc.weight[p.ID]
		r := sc.rates[p.ID]
		if n.top == "" || r.in+r.out > n.topAt {
			n.top, n.topAt = p.ID, r.in+r.out
		}
		n.rate.in += r.in
		n.rate.out += r.out
		n.fail = n.fail || sc.fail[p.ID]
		n.focus = n.focus || p.ID == sc.focus && sc.focus != ""
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].peers > nodes[j].peers })
	focusing := slices.ContainsFunc(nodes, func(n *mapNode) bool { return n.focus })
	now := time.Now()
	// One marker a cell: a spot that lands on a taken cell moves to the
	// nearest free one, the busiest first.
	used := map[[2]int]bool{{int(self.x) / 2, int(self.y) / 4}: true}
	for _, n := range nodes {
		cx, cy := int(n.x)/2, int(n.y)/4
	search:
		for d := 0; d < 6; d++ {
			for dy := -d; dy <= d; dy++ {
				for dx := -d * 2; dx <= d*2; dx += 2 { // two apart sideways leaves room between
					at := [2]int{cx + dx, cy + dy}
					if (d == 0 || max(abs(dx)/2, abs(dy)) == d) && at[0] >= 0 && at[0] < w && at[1] >= 0 && at[1] < h && !used[at] {
						used[at] = true
						n.x, n.y = float64(at[0]*2)+0.5, float64(at[1]*4)+1.5
						break search
					}
				}
			}
		}
	}

	c.shade(nodes)
	if c.world {
		c.night(now)
	}
	if sc.fx&fxGrid != 0 {
		c.radarGrid(self.x, self.y, sc.phase)
	}
	if sc.fx&fxRings != 0 && self.known {
		c.pingRings(self.lonLat)
	}
	// Halos breathing around the busy spots, wider the busier.
	for _, n := range nodes {
		if rate := n.rate.in + n.rate.out; rate > 0 && sc.big {
			busy := math.Min(1, math.Max(0, math.Log10(rate/1e3))/3)
			rad := 5 + (2+4*busy)*swing(sc.phase+n.x/40, 2.5)
			halo := c.style(mix(cMint, cFaint, 0.3+0.3*(1-busy)), false)
			for a := 0.0; a < 2*math.Pi; a += 1.5 / rad {
				c.dotf(n.x+math.Cos(a)*rad, n.y+math.Sin(a)*rad*0.9, layerSonar, halo)
			}
		}
	}
	if sc.fx&fxSweep != 0 {
		c.radarSweep(self.x, self.y, sc.phase, nodes)
	}
	// The sonar: every 4 seconds a ping bursts from the node; a peer
	// flashes as the ring reaches it.
	if sc.big && sc.fx&fxSonar != 0 {
		c.sonar(self.x, self.y, sc.phase, math.Hypot(float64(2*w), float64(4*h))*0.6, nodes)
	}

	// Cities, faint, under everything that matters.
	if sc.big && !c.world {
		city := c.style(cMuted, false)
		for _, l := range geo.Cities {
			x, y := c.project(l.Lon, l.Lat)
			c.dotf(x, y, layerCity, city)
		}
	}

	// Guessed links between peers: all of them in a small swarm, else each
	// to its two nearest.
	guess := c.style(mix(cAmber, cFaint, 0.25), false)
	for i, a := range nodes {
		if sc.fed != "" {
			break
		}
		var near []*mapNode
		for j, b := range nodes {
			if j != i && (len(nodes) <= 12 && j > i || len(nodes) > 12) {
				near = append(near, b)
			}
		}
		if len(nodes) > 12 {
			sort.Slice(near, func(x, y int) bool {
				return math.Hypot(near[x].x-a.x, near[x].y-a.y) < math.Hypot(near[y].x-a.x, near[y].y-a.y)
			})
			near = near[:min(2, len(near))]
		}
		for _, b := range near {
			c.line(a.x, a.y, b.x, b.y, 3, layerGuess, guess)
		}
	}

	// The node's own links: a faint thread when quiet; with traffic
	// brighter toward white and up to three dots thick, shimmering a
	// little; and comets along them as data moves, more, longer and
	// faster with more traffic, their tails fading.
	link := c.style(mix(cPurple, cFaint, 0.55), false)
	total := 0.0
	for _, n := range nodes {
		total += n.rate.in + n.rate.out
		layer, style, thick := layerLink, link, 1
		if rate := n.rate.in + n.rate.out; rate > 0 {
			busy := math.Min(1, math.Max(0, math.Log10(rate/1e3))/3)
			shine := busy * (0.6 + 0.4*swing(sc.phase+n.x/28, math.Pi/2))
			layer, style, thick = layerLive, c.style(mix(mix(cPurple, cFaint, 0.3), cText, shine), shine > 0.5), 1+int(busy*2.5)
		}
		if n.fail {
			style = c.style(mix(cRed, cFaint, 0.45), false)
		}
		// along is the point f of the way from this node to n: on the arc,
		// or on the cables.
		along, length := func(f float64) (float64, float64) { return c.arc(self.x, self.y, n.x, n.y, f) }, math.Max(1, math.Hypot(n.x-self.x, n.y-self.y))
		var route *trace
		if sc.cables && n.known && self.known {
			route = c.trace(cableRoute(self.lonLat, n.lonLat))
			along, length = route.point, math.Max(1, route.length)
		}
		switch {
		case n.focus:
			layer, style, thick = layerLive, c.style(cPink, true), max(2, thick)
		case focusing && route != nil:
			c.drawTrace(route, 1, layerLink, c.style(mix(cFaint, cPanel, 0.4), false))
			continue
		case focusing:
			c.curve(self.x, self.y, n.x, n.y, layerLink, c.style(mix(cFaint, cPanel, 0.4), false))
			continue // dimmed: no arrows nor comets
		}
		if route != nil {
			if layer == layerLink && !n.fail {
				style = c.style(mix(cPurple, cText, 0.25), false) // brighter than the cables under it
			}
			c.drawTrace(route, thick, layer, style) // its own way: no arrows nor lightning, the comets show which way
		} else {
			c.thickCurve(self.x, self.y, n.x, n.y, thick, layer, style)
			if n.fail {
				c.lightning(self.x, self.y, n.x, n.y, sc.phase, n.key)
			}
			c.arrows(self.x, self.y, n.x, n.y, n.rate)
		}
		comets := func(rate float64, in bool, layer int, col ac) {
			if rate <= 0 {
				return
			}
			size := math.Max(0, math.Log10(rate/1e3)) // 0 at 1 kB/s, 3 at 1 MB/s
			k := int(math.Min(4, 1+size))
			tail := 2 + int(math.Min(8, size*2.5))
			speed := 18 + 8*size // dots a second
			for i := range k {
				t := cycle(sc.phase*speed/length+float64(i)/float64(k), 1)
				for j := tail; j >= 0; j-- {
					tt := t - float64(j)/length
					if tt < 0 {
						continue
					}
					style := c.style(mix(col, cFaint, float64(j)/float64(tail+1)), j == 0)
					if in {
						tt = 1 - tt
					}
					x, y := along(tt)
					c.dotf(x, y, layer, style)
					if j == 0 && size >= 1.5 { // a storm of packets: sparks fly off the head
						bx, by := along(math.Max(0, tt-0.02))
						d := math.Max(0.1, math.Hypot(x-bx, y-by))
						spark := c.style(mix(col, cText, 0.5), true)
						for s := range 3 {
							off := 2.5 * math.Sin(sc.phase*23+float64(i*7+s*13))
							c.dotf(x-(y-by)/d*off-(x-bx)/d*float64(s), y+(x-bx)/d*off-(y-by)/d*float64(s), layer, spark)
						}
					}
				}
			}
		}
		comets(n.rate.in, true, layerPulseIn, cMint)
		comets(n.rate.out, false, layerPulseOut, cPink)
	}
	if sc.big {
		c.outageWeather(nodes, sc.phase)
		c.beacon(self.x, self.y, math.Min(1, math.Max(0, math.Log10(math.Max(total, 1)/1e3))/3), sc.phase)
	}

	// Ripples where peers came (mint) or went (red): two rings, fading.
	lockedAt := map[string]float64{} // when each group last had a newcomer
	for _, r := range sc.ripples {
		age := sc.phase - r.start
		if sc.fx&fxBlips == 0 || age < 0 || age > rippleSecs {
			continue
		}
		n, key := c.placeAddr(r.addr)
		if r.join {
			lockedAt[key] = math.Max(lockedAt[key], r.start)
		}
		col := cMint
		if !r.join {
			col = cRed
		}
		for ring := range 2 {
			rad := 16 * rippleSpring.at(age-float64(ring)*0.5) // dots
			if rad <= 0 {
				continue
			}
			style := c.style(mix(col, cFaint, age/rippleSecs+float64(ring)*0.2), false)
			for a := 0.0; a < 2*math.Pi; a += 1 / rad {
				c.dotf(n.x+math.Cos(a)*rad, n.y+math.Sin(a)*rad, layerRipple, style)
			}
		}
	}

	// Markers, then labels where they fit: the peers', the node's, then
	// the cities' and seas' around them.
	mark := func(n *mapNode, glyph string, style int) (int, int) {
		cx, cy := clampInt(int(n.x)/2, 0, w-1), clampInt(int(n.y)/4, 0, h-1)
		c.cells[cy*w+cx] = mapCell{layer: layerText, style: style, text: glyph}
		return cx, cy
	}
	glow := 0.0
	if sc.big {
		glow = 0.5 * (1 - breath)
	}
	me := c.style(mix(cPurple, cFaint, glow), true)
	sx, sy := mark(self, "◆", me)
	label := c.style(cMuted, false)
	heaviest := 0.0
	for _, n := range nodes {
		heaviest = math.Max(heaviest, n.weight)
	}
	for _, n := range nodes {
		glyph, col, bold := markerFor(n.weight, heaviest), mix(cMuted, cFaint, 0.2), false
		if n.rate.in+n.rate.out > 0 {
			col, bold = mix(cMint, cFaint, glow), true
		}
		if n.lit > 0 {
			col, bold = mix(cText, col, 1-n.lit), true
		}
		if c.world && c.isNight(n.x, n.y, now) {
			col = mix(col, cAmber, 0.375) // lamps on, the night side
		}
		if n.fail {
			col, bold = mix(cRed, cAmber, swing(sc.phase, 1.6)*0.6), true // an ember
		}
		switch {
		case n.focus:
			col, bold = cPink, true
		case focusing:
			col = mix(col, cFaint, 0.75)
		}
		if n.abroad {
			glyph = n.edge
		}
		cx, cy := mark(n, glyph, c.style(col, bold))
		if sc.fx&fxBlips != 0 {
			at, fresh := lockedAt[n.key]
			if fresh || n.rate.in+n.rate.out > 0 {
				age := -1.0
				if fresh {
					age = sc.phase - at
				}
				c.brackets(cx, cy, age, c.style(mix(cMint, cFaint, glow), true))
			}
		}
		text := n.label
		if sc.names {
			text = n.top
		}
		if n.peers > 1 {
			text += fmt.Sprintf(" ×%d", n.peers)
		}
		if n.focus { // a little card by its marker
			card := c.style(cText, true)
			if !c.label(cx, cy, n.top+" ", layerText, card) {
				c.label(cx, cy, text, layerPulseOut, label)
			}
			more := n.label
			if sc.sizeBy != "" && n.weight > 0 {
				more += fmt.Sprintf(" · %.0f %s", n.weight, sc.sizeBy)
			}
			c.put(cx+1, cy+1, more, layerText, c.style(cMuted, false))
			continue
		}
		c.label(cx, cy, text, layerPulseOut, label)
	}
	c.label(sx, sy, self.label, layerPulseOut, me)
	if sc.clock != "" {
		c.put(w-len([]rune(sc.clock))-1, 0, sc.clock, layerText, c.style(cPurple, true))
	}
	if sc.big && !c.world {
		cityText := c.style(mix(cMuted, cFaint, 0.4), false)
		for _, l := range geo.Cities {
			x, y := c.project(l.Lon, l.Lat)
			c.put(int(x)/2+1, int(y)/4, l.Name, layerGuess, cityText)
		}
		c.relief()
		sea := c.style(mix(cPurple, cFaint, 0.5), false)
		for _, l := range geo.Seas {
			x, y := c.project(l.Lon, l.Lat)
			cx, cy := int(x)/2-len([]rune(l.Name))/2, int(y)/4
			// The Persian Gulf is narrow: if the coast or a town is in the way, the nearest spot that's free.
		near:
			for _, dy := range []int{0, 1, -1, 2, -2} {
				for _, dx := range []int{0, 2, -2, 4, -4, 6, -6} {
					if c.put(cx+dx, cy+dy, l.Name, layerSonar, sea) {
						break near
					}
				}
			}
		}
	}

	rows := c.render()
	for i := range rows {
		rows[i] = markCell(i, rows[i])
	}
	key := func(col ac, glyph, what string) string {
		return lipgloss.NewStyle().Foreground(col).Bold(true).Render(glyph) + sFaint.Render(" "+what)
	}
	legend := key(cPurple, "◆", "this node") + "  " + key(cMuted, "●", "peer") + "  " + key(cMint, "⠒", "coming in") + "  " +
		key(cPink, "⠒", "going out") + "  " + key(cAmber, "⠂⠂", "guessed links")
	if sc.fed != "" {
		legend = key(cPurple, "◆", "this server") + "  " + key(cMuted, "●", sc.fed) + "  " + key(cMint, "⠒", "requests to it")
		if sc.sizeBy != "" {
			legend += "  " + key(cMuted, "•●◉", "more "+sc.sizeBy)
		}
	}
	credit := geo.Credit + " · borders by Natural Earth"
	if sc.cables {
		legend += "  " + key(cPurple, "⠒", "cable") + "  " + key(cAmber, "⠂⠂", "over land, guessed")
		credit += " · cables by TeleGeography, CC BY-NC-SA"
	}
	rows = append(rows, truncate(legend, w), truncate(sFaint.Render(credit), w))
	for _, i := range []int{len(rows) - 2, len(rows) - 1} {
		rows[i] += strings.Repeat(" ", max(0, w-ansi.StringWidth(rows[i])))
	}
	return rows
}

// markerFor is a spot's marker, bigger the more of the heaviest's weight
// it has, on a log scale so a few big ones don't shrink the rest to dots.
func markerFor(w, heaviest float64) string {
	if heaviest <= 0 {
		return "●"
	}
	switch f := math.Log1p(w) / math.Log1p(heaviest); {
	case f < 0.34:
		return "•"
	case f < 0.7:
		return "●"
	}
	return "◉"
}

var regionMasks = map[string][]int32{} // each region's fill dots, by map size

// shade tints the countries (on the world map) or Iran's provinces that
// have spots in them, deeper the more peers they hold.
func (c *mapCanvas) shade(nodes []*mapNode) {
	count, most := map[string]int{}, 0
	for _, n := range nodes {
		if n.region != "" {
			count[n.region] += n.peers
			most = max(most, count[n.region])
		}
	}
	if len(regionMasks) > 200 {
		clear(regionMasks)
	}
	dw := 2 * c.w
	for region, k := range count {
		key := fmt.Sprint(c.w, c.h, c.world, region)
		m, ok := regionMasks[key]
		if !ok {
			var shapes []geo.Shape
			for _, s := range map[bool][]geo.Shape{true: geo.World, false: geo.Provinces}[c.world] {
				if s.Country == region {
					shapes = append(shapes, s)
				}
			}
			for i, on := range landMask(c, shapes) {
				if x, y := i%dw, i/dw; on && x%2 == 0 && y%4 == 0 { // the fill's own dots, recoloured: no more of them
					m = append(m, int32(i))
				}
			}
			regionMasks[key] = m
		}
		t := 0.3 + 0.4*math.Log1p(float64(k))/math.Log1p(float64(most))
		st := c.style(mix(cFaint, cMint, t), false)
		for _, i := range m {
			c.dot(int(i)%dw, int(i)/dw, layerFill, st)
		}
	}
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

func abs(v int) int { return max(v, -v) }
