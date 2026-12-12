package ui

import (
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
//	1 sweep   a beam turning around this server, its afterglow fading;
//	          what it passes over lights up
//	2 sonar   rings spreading from this server
//	3 blips   brackets snapping onto new and busy contacts, and a ping
//	          ripple where they appear
//	4 grid    range rings and bearings around this server, and a
//	          scanline drifting down the map

type mapFX uint8

const (
	fxSweep mapFX = 1 << iota
	fxSonar
	fxBlips
	fxGrid
	fxAll = fxSweep | fxSonar | fxBlips | fxGrid
)

var fxNames = []string{"sweep", "sonar", "blips", "grid"}

var fxState struct {
	loaded bool
	on     mapFX
}

func fxFile() string { return filepath.Join(config.Dir(), "map-fx") }

// mapEffects is which effects are on: all, until some are switched off.
func mapEffects() mapFX {
	if !fxState.loaded {
		fxState.loaded, fxState.on = true, fxAll
		if b, err := os.ReadFile(fxFile()); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				fxState.on = mapFX(n) & fxAll
			}
		}
	}
	return fxState.on
}

// fxKey switches an effect for a key 1 to 4, and says whether it did.
func fxKey(k string) bool {
	if len(k) != 1 || k[0] < '1' || k[0] > '4' {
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
	return [][2]string{{"w", worldLabel(screen)}, {"1-4", "radar effects"}}
}

const sweepSecs = 6.0 // one turn of the beam

// radarGrid draws range rings and bearings around x, y, and the scanline.
func (c *mapCanvas) radarGrid(x, y, phase float64) {
	ring := c.style(mix(cPurple, cFaint, 0.75), false)
	step := math.Max(12, float64(min(2*c.w, 4*c.h))/5)
	reach := math.Hypot(float64(2*c.w), float64(4*c.h))
	for r := step; r < reach; r += step {
		for a := 0.0; a < 2*math.Pi; a += 5 / r {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerGrid, ring)
		}
	}
	for i := range 8 {
		a := float64(i) * math.Pi / 4
		for r := step / 2; r < reach; r += 4 {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerGrid, ring)
		}
	}
	// The scanline, a bright row and a fainter one above it.
	rows := float64(4 * c.h)
	sy := math.Mod(phase*rows/8, rows) // down the map every 8 seconds
	for i, col := range []ac{mix(cMint, cFaint, 0.55), mix(cMint, cFaint, 0.8)} {
		st := c.style(col, false)
		for sx := 0; sx < 2*c.w; sx += 2 {
			c.dot(sx, int(sy)-i*2, layerSonar, st)
		}
	}
}

// radarSweep draws the beam from x, y, and lights the nodes it has just
// passed over.
func (c *mapCanvas) radarSweep(x, y, phase float64, nodes []*mapNode) {
	ang := math.Mod(phase/sweepSecs, 1) * 2 * math.Pi
	reach := math.Hypot(float64(2*c.w), float64(4*c.h))
	const trail = 16
	for k := trail - 1; k >= 0; k-- { // the faint end first, so the beam is on top
		a := ang - float64(k)*0.045
		st := c.style(mix(cMint, cFaint, float64(k)/trail), k == 0)
		gap := 1.0 + float64(k)*0.4 // the afterglow thins out
		for r := 2.0; r < reach; r += gap {
			c.dotf(x+math.Cos(a)*r, y+math.Sin(a)*r, layerSonar, st)
		}
	}
	for _, n := range nodes {
		behind := math.Mod(ang-math.Atan2(n.y-y, n.x-x)+4*math.Pi, 2*math.Pi)
		if behind < 1.2 {
			n.lit = math.Max(n.lit, 1-behind/1.2)
		}
	}
}

// brackets locks onto a marker at cx, cy: wide when it first appears
// (age seconds ago), closing in.
func (c *mapCanvas) brackets(cx, cy int, age float64, style int) {
	d := 1
	if age >= 0 && age < 0.6 {
		d += int(math.Round(2 * (1 - age/0.6)))
	}
	c.put(cx-d, cy, "[", layerPulseOut, style)
	c.put(cx+d, cy, "]", layerPulseOut, style)
}
