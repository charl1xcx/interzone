package ui

import (
	"container/heap"
	"math"
	"net/netip"
	"slices"
	"sync"

	"interzone/internal/geo"
)

// landLinks are Iran's ways out over land and to its cable landings, from
// Tehran: approximate, as no open map of the fibres exists, so drawn
// dashed. Lon, lat.
var landLinks = [][][2]float64{
	{{51.39, 35.69}, {46.29, 38.08}, {44.39, 39.39}, {41.27, 39.90}, {32.85, 39.93}, {28.98, 41.01}}, // Turkey, by Bazargan
	{{46.29, 38.08}, {46.25, 38.87}, {44.51, 40.18}, {44.79, 41.72}, {41.67, 42.15}},                 // Armenia and Georgia to the Black Sea
	{{51.39, 35.69}, {48.87, 38.43}, {49.87, 40.41}},                                                 // Azerbaijan, by Astara
	{{51.39, 35.69}, {59.60, 36.30}, {61.17, 36.52}, {58.38, 37.95}},                                 // Turkmenistan, by Sarakhs
	{{59.60, 36.30}, {62.20, 34.35}},                                                                 // Afghanistan, to Herat
	{{51.39, 35.69}, {47.07, 34.31}, {45.49, 34.47}, {44.36, 33.31}},                                 // Iraq, to Baghdad
	{{51.39, 35.69}, {58.36, 29.10}, {60.86, 29.50}, {61.23, 28.81}, {66.99, 30.18}, {67.00, 24.86}}, // Pakistan, by Taftan to Karachi
	{{51.39, 35.69}, {51.67, 32.65}, {52.53, 29.59}, {56.27, 27.18}, {57.77, 25.64}, {60.64, 25.29}}, // the south: Bandar Abbas, Jask, Chabahar
	{{52.53, 29.59}, {50.84, 28.97}, {50.52, 29.57}, {50.32, 29.24}},                                 // Bushehr, Ganaveh, Kharg
}

const (
	overLand = 1.3 // a land link costs this much more than a cable as long
	offNet   = 2.0 // and a hop off the network, from a city to it, this
)

type cableEdge struct {
	to   int
	km   float64
	land bool
	name string // the cable's
}

// cableNet is the cables and land links as a graph, built once.
type cableNet struct {
	pts    [][2]float64
	adj    [][]cableEdge
	access []int // where a city can join: the ends of cables and land links' towns
}

var (
	cablesOnce sync.Once
	cables     cableNet
	routes     = map[[4]float64][]routePt{}
	fromSrc    = map[[2]float64]*cableTree{}
	cutCables  = map[string]bool{} // cut, by name: routes go around them
)

// cutCable cuts a cable, or with "" mends them all; routes are worked out
// again.
func cutCable(name string) {
	if name == "" {
		clear(cutCables)
	} else {
		cutCables[name] = true
	}
	clear(routes)
	clear(fromSrc)
}

// routeKm is a route's length, and the cables it takes in order.
func routeKm(r []routePt) (float64, []string) {
	d, names := 0.0, []string(nil)
	for i := 1; i < len(r); i++ {
		d += km(r[i-1].p, r[i].p)
		if c := r[i].cable; c != "" && !slices.Contains(names, c) {
			names = append(names, c)
		}
	}
	return d, names
}

func km(a, b [2]float64) float64 {
	la, lb := a[1]*math.Pi/180, b[1]*math.Pi/180
	dl := (b[0] - a[0]) * math.Pi / 180
	h := math.Sin((lb-la)/2)*math.Sin((lb-la)/2) + math.Cos(la)*math.Cos(lb)*math.Sin(dl/2)*math.Sin(dl/2)
	return 12742 * math.Asin(math.Sqrt(math.Min(1, h)))
}

// warmMaps reads the places and builds the cables' graph behind the
// start, both once: the first visit to Federations spent 80ms on them.
func warmMaps() {
	geo.Locate(netip.AddrFrom4([4]byte{1, 1, 1, 1}))
	cableGraph()
}

func cableGraph() *cableNet {
	cablesOnce.Do(func() {
		n := &cables
		at := map[[2]int]int{}
		node := func(p [2]float64) int {
			k := [2]int{int(math.Round(p[0] * 10)), int(math.Round(p[1] * 10))} // the same landing, a little apart
			if i, ok := at[k]; ok {
				return i
			}
			at[k] = len(n.pts)
			n.pts = append(n.pts, p)
			n.adj = append(n.adj, nil)
			return at[k]
		}
		link := func(a, b int, land bool, name string) {
			d := km(n.pts[a], n.pts[b])
			n.adj[a] = append(n.adj[a], cableEdge{b, d, land, name})
			n.adj[b] = append(n.adj[b], cableEdge{a, d, land, name})
		}
		ends := map[int]bool{}
		add := func(line [][2]float64, land bool, name string) {
			prev := node(line[0])
			ends[prev] = true
			for _, p := range line[1:] {
				i := node(p)
				link(prev, i, land, name)
				prev = i
				if land {
					ends[i] = true
				}
			}
			ends[prev] = true
		}
		for _, s := range geo.Cables {
			add(s.Ring, false, s.Country)
		}
		for _, l := range landLinks {
			add(l, true, "")
		}
		for i := range ends {
			n.access = append(n.access, i)
		}
		// Landings in the same city or close by join over land.
		for x, a := range n.access {
			for _, b := range n.access[x+1:] {
				if math.Abs(n.pts[a][1]-n.pts[b][1]) < 1.4 && km(n.pts[a], n.pts[b]) < 150 { // 150 km is 1.35° north or south
					link(a, b, true, "")
				}
			}
		}
	})
	return &cables
}

// cableTree is the cheapest way from one place to every point of the net.
type cableTree struct {
	cost []float64
	prev []int // -1: joined from the place itself
	land []bool
	via  []string // the cable to each point, "" over land
}

type qItem struct {
	i int
	d float64
}

type pq []qItem

func (q pq) Len() int           { return len(q) }
func (q pq) Less(a, b int) bool { return q[a].d < q[b].d }
func (q pq) Swap(a, b int)      { q[a], q[b] = q[b], q[a] }
func (q *pq) Push(x any)        { *q = append(*q, x.(qItem)) }
func (q *pq) Pop() any          { o := *q; x := o[len(o)-1]; *q = o[:len(o)-1]; return x }

func treeFrom(src [2]float64) *cableTree {
	if t, ok := fromSrc[src]; ok {
		return t
	}
	n := cableGraph()
	t := &cableTree{cost: make([]float64, len(n.pts)), prev: make([]int, len(n.pts)), land: make([]bool, len(n.pts)), via: make([]string, len(n.pts))}
	q := &pq{}
	for i := range t.cost {
		t.cost[i], t.prev[i] = math.Inf(1), -1
	}
	for _, i := range n.access {
		t.cost[i], t.land[i] = offNet*km(src, n.pts[i]), true
		heap.Push(q, qItem{i, t.cost[i]})
	}
	for q.Len() > 0 {
		x := heap.Pop(q).(qItem)
		if x.d > t.cost[x.i] {
			continue
		}
		for _, e := range n.adj[x.i] {
			if !e.land && cutCables[e.name] {
				continue
			}
			d := x.d + e.km
			if e.land {
				d = x.d + e.km*overLand
			}
			if d < t.cost[e.to] {
				t.cost[e.to], t.prev[e.to], t.land[e.to], t.via[e.to] = d, x.i, e.land, e.name
				heap.Push(q, qItem{e.to, d})
			}
		}
	}
	if len(fromSrc) > 8 {
		clear(fromSrc)
	}
	fromSrc[src] = t
	return t
}

// routePt is a point of a route; land: the way to it is over land, a guess.
type routePt struct {
	p     [2]float64
	land  bool
	cable string // its name, "" over land
}

// cableRoute is the likeliest way between two places over the cables and
// land links: the cheapest, a cable's km counting least.
func cableRoute(from, to [2]float64) []routePt {
	key := [4]float64{from[0], from[1], to[0], to[1]}
	if r, ok := routes[key]; ok {
		return r
	}
	n, t := cableGraph(), treeFrom(from)
	best, cost := -1, offNet*km(from, to) // straight there, over land
	for _, i := range n.access {
		if c := t.cost[i] + offNet*km(n.pts[i], to); c < cost {
			best, cost = i, c
		}
	}
	r := []routePt{{to, true, ""}}
	for i := best; i >= 0; i = t.prev[i] {
		r = append(r, routePt{n.pts[i], t.land[i], t.via[i]})
	}
	r = append(r, routePt{from, false, ""})
	for a, b := 0, len(r)-1; a < b; a, b = a+1, b-1 {
		r[a], r[b] = r[b], r[a]
	}
	// each point says how the way to it went: shift the flags one along
	for i := len(r) - 1; i > 0; i-- {
		r[i].land, r[i].cable = r[i-1].land, r[i-1].cable
	}
	if len(routes) > 4000 {
		clear(routes)
	}
	routes[key] = r
	return r
}

// trace is a route on the canvas, in dots, with each piece's start along it.
type trace struct {
	x, y, at   []float64
	land, skip []bool // skip: the piece crosses the date line, not drawn
	length     float64
}

func (c *mapCanvas) trace(r []routePt) *trace {
	t := &trace{}
	for i, p := range r {
		x, y := c.project(p.p[0], p.p[1])
		skip := i > 0 && math.Abs(p.p[0]-r[i-1].p[0]) > 180
		if i > 0 && !skip {
			t.length += math.Hypot(x-t.x[i-1], y-t.y[i-1])
		}
		t.x, t.y, t.at, t.land, t.skip = append(t.x, x), append(t.y, y), append(t.at, t.length), append(t.land, p.land), append(t.skip, skip)
	}
	return t
}

// point is where a share f of the way along is, 0 to 1.
func (t *trace) point(f float64) (float64, float64) {
	d := f * t.length
	for i := 1; i < len(t.x); i++ {
		if d <= t.at[i] || i == len(t.x)-1 {
			s := t.at[i] - t.at[i-1]
			k := 0.0
			if s > 0 {
				k = math.Min(1, math.Max(0, (d-t.at[i-1])/s))
			}
			return t.x[i-1] + (t.x[i]-t.x[i-1])*k, t.y[i-1] + (t.y[i]-t.y[i-1])*k
		}
	}
	return t.x[0], t.y[0]
}

// drawTrace draws the route thick dots wide: cables solid, land dashed.
func (c *mapCanvas) drawTrace(t *trace, thick, layer, style int) {
	for i := 1; i < len(t.x); i++ {
		if t.skip[i] {
			continue
		}
		step := 1
		if t.land[i] {
			step = 2
		}
		x0, y0, x1, y1 := t.x[i-1], t.y[i-1], t.x[i], t.y[i]
		d := math.Max(1, math.Hypot(x1-x0, y1-y0))
		nx, ny := -(y1-y0)/d, (x1-x0)/d
		for j := range thick {
			o := float64(j) - float64(thick-1)/2
			c.line(x0+nx*o, y0+ny*o, x1+nx*o, y1+ny*o, step, layer, style)
		}
	}
}

// drawCables draws every cable faintly, and the land links dashed.
func (c *mapCanvas) drawCables() {
	sea, land := c.style(mix(cPurple, cPanel, 0.55), false), c.style(mix(cAmber, cPanel, 0.6), false)
	cut := c.style(mix(cRed, cPanel, 0.2), true)
	for _, s := range geo.Cables {
		st, layer := sea, layerNeighbour
		if cutCables[s.Country] {
			st, layer = cut, layerLink // cut: red, over what's around it
		}
		for i := 1; i < len(s.Ring); i++ {
			a, b := s.Ring[i-1], s.Ring[i]
			if math.Abs(a[0]-b[0]) > 180 {
				continue
			}
			x0, y0 := c.project(a[0], a[1])
			x1, y1 := c.project(b[0], b[1])
			c.line(x0, y0, x1, y1, 2, layer, st)
		}
	}
	for _, l := range landLinks {
		for i := 1; i < len(l); i++ {
			x0, y0 := c.project(l[i-1][0], l[i-1][1])
			x1, y1 := c.project(l[i][0], l[i][1])
			c.line(x0, y0, x1, y1, 4, layerNeighbour, land)
		}
	}
}
