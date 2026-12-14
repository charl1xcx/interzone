package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"interzone/internal/config"
)

// ── Radar effects on the maps ──────────────────────────────────────
//
// Four, each switched on and off with its number on every map (Host,
// Federations, the user map), remembered in map-fx:
//
//	1 sweep   a thin beam turning steadily around this server, a short
//	          afterglow; what it passes over lights up and fades
//	2 sonar   a ring gliding out from this server
//	3 blips   brackets closing onto new and busy contacts, and a ping
//	          ripple where they appear
//	4 grid    faint range rings around this server
//
// Only blips is on until they're switched: the others draw over the map.
//
// Every one moves on a critically damped Harmonica spring (anim.go), in
// real seconds: it starts from rest and comes to rest without
// overshooting, so nothing wobbles.

type mapFX uint8

const (
	fxSweep mapFX = 1 << iota
	fxSonar
	fxBlips
	fxGrid
	fxRings
	fxAll = fxSweep | fxSonar | fxBlips | fxGrid | fxRings
)

var fxNames = []string{"sweep", "sonar", "blips", "grid", "ping"}

var fxState struct {
	loaded bool
	on     mapFX
}

func fxFile() string { return filepath.Join(config.Dir(), "map-fx") }

// mapEffects is which effects are on: blips, until they're switched.
func mapEffects() mapFX {
	if !fxState.loaded {
		fxState.loaded, fxState.on = true, fxBlips
		if b, err := os.ReadFile(fxFile()); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				fxState.on = mapFX(n) & fxAll
			}
		}
	}
	return fxState.on
}

// fxKey switches an effect for a key 1 to 5, and says whether it did.
func fxKey(k string) bool {
	if len(k) != 1 || k[0] < '1' || k[0] > '5' {
		return false
	}
	fxState.on = mapEffects() ^ 1<<(k[0]-'1')
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = os.WriteFile(fxFile(), []byte(strconv.Itoa(int(fxState.on))+"\n"), 0o600)
	return true
}

// worldMaps is which screens show the world map rather than Iran's,
// remembered in map-world, a name a line.
var worldMaps map[string]bool

func worldFile() string { return filepath.Join(config.Dir(), "map-world") }

func mapWorld(screen string) bool {
	if worldMaps == nil {
		worldMaps = map[string]bool{}
		b, _ := os.ReadFile(worldFile())
		for _, n := range strings.Fields(string(b)) {
			worldMaps[n] = true
		}
	}
	return worldMaps[screen]
}

// worldKey switches a screen's map between Iran and the world.
func worldKey(screen string) {
	worldMaps[screen] = !mapWorld(screen)
	var on []string
	for n, w := range worldMaps {
		if w {
			on = append(on, n)
		}
	}
	slices.Sort(on)
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = os.WriteFile(worldFile(), []byte(strings.Join(on, "\n")+"\n"), 0o600)
}

// worldHeight is the rows a world map w wide needs, with its legend, up
// to half of h.
func worldHeight(w, h int) int {
	return clampInt(int(float64(w)*(worldLatMax-worldLatMin)/720)+3, 9, max(9, h/2))
}

// worldLabel is what w switches to.
func worldLabel(screen string) string {
	if mapWorld(screen) {
		return "Iran map"
	}
	return "world map"
}

// fxChips is the switches, the ones on lit, and the world map's.
func fxChips(screen string) string {
	on := mapEffects()
	var out []string
	for i, n := range fxNames {
		st := sFaint
		if on&(1<<i) != 0 {
			st = sAccent
		}
		k := strconv.Itoa(i + 1)
		out = append(out, mark("key:"+k, keyChip(k)+" "+st.Render(n)))
	}
	out = append(out, mark("key:w", keyChip("w")+" "+sMuted.Render(worldLabel(screen))))
	return strings.Join(out, "  ")
}

// fxKeys are the switches for a screen's key list.
func fxKeys(screen string) [][2]string {
	next := mapLayoutNames[(mapLayout(screen)+1)%len(mapLayoutNames)]
	return [][2]string{{"w", worldLabel(screen)}, {"m", "layout: " + next}, {"f", "full screen"}, {"1-5", "radar effects"}, {"+/-", "zoom"}}
}

const (
	sweepSecs = 10.0 // one turn of the beam
	sonarSecs = 6.0  // a ping every 6 seconds
	glowStep  = 0.02
	fine      = 100 // the steps a turn or pass the beam's and scanline's targets move in, 6 spring frames each
)

var (
	followSpring = newSpring(4, 1, 1e-3)   // the beam and scanline after their targets: smooth, the target's steps lost
	flashSpring  = newSpring(1.4, 1, 1e-3) // a contact's light fading, slowly: the phosphor holds it
	sonarSpring  = newSpring(1.4, 1, 1e-3) // a ping's ring gliding out to its reach
	snapSpring   = newSpring(5, 1, 1e-3)   // brackets closing on a contact
	rippleSpring = newSpring(2, 1, 1e-3)
)

// flash is how lit a contact is since seconds after it was swept.
func flash(since float64) float64 { return max(0, 1-flashSpring.at(since)) }

// beamAngle is the beam's bearing at phase: from rest it gathers speed,
// then turns steadily.
func beamAngle(phase float64) float64 {
	return followSpring.steps(phase, sweepSecs/fine) * 2 * math.Pi / fine
}

// radarGrid draws faint range rings around x, y, under the land.
// pingRings are rings around this server as far as a reply takes 50, 100
// and 200 ms to come back, at light's speed in fibre along a way half as
// long again as the straight one: a guess, as they're labelled.
func (c *mapCanvas) pingRings(at [2]float64) {
	ring := c.style(mix(cAmber, cFaint, 0.55), false)
	text := c.style(mix(cAmber, cFaint, 0.25), false)
	φ1, λ1 := at[1]*math.Pi/180, at[0]*math.Pi/180
	for _, ms := range []float64{50, 100, 200} {
		δ := ms * 100 / 1.5 / 6371 // 100 km a ms there and back
		top, last := [2]float64{math.Inf(1), 0}, [2]float64{-99, -99}
		for θ := 0.0; θ < 2*math.Pi; θ += 0.004 {
			φ2 := math.Asin(math.Sin(φ1)*math.Cos(δ) + math.Cos(φ1)*math.Sin(δ)*math.Cos(θ))
			λ2 := λ1 + math.Atan2(math.Sin(θ)*math.Sin(δ)*math.Cos(φ1), math.Cos(δ)-math.Sin(φ1)*math.Sin(φ2))
			lon := math.Mod(λ2*180/math.Pi+540, 360) - 180
			x, y := c.project(lon, φ2*180/math.Pi)
			if math.Hypot(x-last[0], y-last[1]) >= 3 { // dotted, evenly
				c.dotf(x, y, layerSonar, ring) // over the land too
				last = [2]float64{x, y}
			}
			if y >= 0 && y < top[0] && x >= 0 && x < float64(2*c.w) {
				top = [2]float64{y, x}
			}
		}
		if !math.IsInf(top[0], 1) {
			c.put(int(top[1])/2, int(top[0])/4, fmt.Sprintf("~%.0f ms", ms), layerText, text)
		}
	}
}

func (c *mapCanvas) radarGrid(x, y, _ float64) {
	ring := c.style(mix(cPurple, cFaint, 0.85), false)
	step := math.Max(16, float64(min(2*c.w, 4*c.h))/3)
	reach := math.Hypot(float64(2*c.w), float64(4*c.h))
	for r := step; r < reach; r += step {
		for a := 0.0; a < 2*math.Pi; a += 6 / r {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerGrid, ring)
		}
	}
}

// radarSweep draws the beam from x, y, its afterglow where it was over
// the last second, and lights the nodes it has crossed.
func (c *mapCanvas) radarSweep(x, y, phase float64, nodes []*mapNode) {
	reach := math.Hypot(float64(2*c.w), float64(4*c.h))
	const trail, every = 12, 0.06     // a phosphor's afterglow, like an old radar screen
	for k := trail - 1; k >= 0; k-- { // the faint end first, so the beam is on top
		a := beamAngle(phase - float64(k)*every)
		st := c.style(mix(cMint, cFaint, 0.2+0.75*float64(k)/trail), k == 0)
		gap := 2.0 + 0.7*float64(k) // the afterglow thins out
		for r := 2.0; r < reach; r += gap {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerSonar, st)
		}
	}
	back := int(flashSpring.secs() / glowStep)
	angles := make([]float64, back+1) // where the beam was, newest first
	for j := range angles {
		angles[j] = beamAngle(phase - float64(j)*glowStep)
	}
	for _, n := range nodes {
		b := math.Atan2(n.y-y, n.x-x)
		side := func(a float64) bool { return math.Sin(a-b) >= 0 }
		for j := 0; j < back && phase-float64(j+1)*glowStep >= 0; j++ {
			if side(angles[j]) != side(angles[j+1]) && math.Cos(angles[j]-b) > 0 {
				n.lit = math.Max(n.lit, flash(float64(j)*glowStep))
				break
			}
		}
	}
}

// sonar draws the latest ping's ring and its echoes from x, y out to
// reach, and flashes the nodes the ring has reached.
func (c *mapCanvas) sonar(x, y, phase, reach float64, nodes []*mapNode) {
	age := phase - math.Floor(phase/sonarSecs)*sonarSecs
	for i, lag := range []float64{0} { // the ping alone; echoes cluttered the map
		r := reach * sonarSpring.at(age-lag)
		if r <= 1 {
			continue
		}
		col := c.style(mix(cPurple, cFaint, min(1, age/sonarSecs*0.9+float64(i)*0.15)), i == 0 && age < 1.2)
		for a := 0.0; a < 2*math.Pi; a += 2 / r {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerSonar, col)
		}
	}
	for _, n := range nodes {
		d := math.Hypot(n.x-x, n.y-y)
		for t := 0.0; t <= age; t += glowStep { // when the ring first reached it
			if reach*sonarSpring.at(t) >= d {
				n.lit = math.Max(n.lit, flash(age-t))
				break
			}
		}
	}
}

// brackets locks onto a marker at cx, cy: wide when it first appears
// (age seconds ago), closing in.
func (c *mapCanvas) brackets(cx, cy int, age float64, style int) {
	d := 1
	if age >= 0 {
		d = max(1, 1+int(math.Round(3*(1-snapSpring.at(age)))))
	}
	c.put(cx-d, cy, "[", layerPulseOut, style)
	c.put(cx+d, cy, "]", layerPulseOut, style)
}

// mapLayouts is how each map screen places its map against its list:
// mapLayoutNames' index, remembered in map-layout as "screen n" lines.
var mapLayouts map[string]int

var mapLayoutNames = []string{"auto", "side by side", "map on top"}

func mapLayoutFile() string { return filepath.Join(config.Dir(), "map-layout") }

func mapLayout(screen string) int {
	if mapLayouts == nil {
		mapLayouts = map[string]int{}
		b, _ := os.ReadFile(mapLayoutFile())
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) == 2 {
				if n, err := strconv.Atoi(f[1]); err == nil && n >= 0 && n < len(mapLayoutNames) {
					mapLayouts[f[0]] = n
				}
			}
		}
	}
	return mapLayouts[screen]
}

// mapBeside is whether the list goes beside the map: auto, as the screen
// would, unless m chose otherwise.
func mapBeside(screen string, auto bool) bool {
	switch mapLayoutNames[mapLayout(screen)] {
	case "side by side":
		return true
	case "map on top":
		return false
	}
	return auto
}

// mapZooms are how far in each screen's map is, + and -: 0 all of it,
// each step half as much again.
var mapZooms = map[string]int{}

func mapZoom(screen string) float64 { return math.Pow(1.6, float64(mapZooms[screen])) }

// mapFull is the screen whose map fills the terminal, f's, "" for none.
var mapFull string

// mapKey handles the keys every map screen shares: w, m, f, 1-5, + and -.
func mapKey(screen, k string) bool {
	switch k {
	case "w":
		worldKey(screen)
	case "f":
		mapFull = map[bool]string{true: screen}[mapFull != screen]
	case "+", "=":
		mapZooms[screen] = min(5, mapZooms[screen]+1)
	case "-":
		mapZooms[screen] = max(0, mapZooms[screen]-1)
	case "m":
		mapLayouts[screen] = (mapLayout(screen) + 1) % len(mapLayoutNames)
		var lines []string
		for n, v := range mapLayouts {
			lines = append(lines, n+" "+strconv.Itoa(v))
		}
		slices.Sort(lines)
		_ = os.MkdirAll(config.Dir(), 0o700)
		_ = os.WriteFile(mapLayoutFile(), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	default:
		return fxKey(k)
	}
	return true
}
