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
//	1 sweep   a beam turning steadily around this server, its afterglow
//	          fading; what it passes over lights up and fades
//	2 sonar   rings gliding out from this server
//	3 blips   brackets closing onto new and busy contacts, and a ping
//	          ripple where they appear
//	4 grid    range rings and bearings around this server, and a
//	          scanline drifting down the map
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

const (
	sweepSecs = 10.0 // one turn of the beam
	scanSecs  = 10.0 // the scanline down the map
	sonarSecs = 6.0  // a ping every 6 seconds
	glowStep  = 0.02
	fine      = 100 // the steps a turn or pass the beam's and scanline's targets move in, 6 spring frames each
)

var (
	followSpring = newSpring(4, 1, 1e-3)   // the beam and scanline after their targets: smooth, the target's steps lost
	flashSpring  = newSpring(2.5, 1, 1e-3) // a contact's light fading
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
	sy := math.Mod(followSpring.steps(phase, scanSecs/fine)*rows/fine, rows)
	for i, col := range []ac{mix(cMint, cFaint, 0.55), mix(cMint, cFaint, 0.8)} {
		st := c.style(col, false)
		for sx := 0; sx < 2*c.w; sx += 2 {
			c.dot(sx, int(sy)-i*2, layerSonar, st)
		}
	}
}

// radarSweep draws the beam from x, y, its afterglow where it was over
// the last second, and lights the nodes it has crossed.
func (c *mapCanvas) radarSweep(x, y, phase float64, nodes []*mapNode) {
	reach := math.Hypot(float64(2*c.w), float64(4*c.h))
	const trail, every = 20, 0.05
	for k := trail - 1; k >= 0; k-- { // the faint end first, so the beam is on top
		a := beamAngle(phase - float64(k)*every)
		st := c.style(mix(cMint, cFaint, float64(k)/trail), k == 0)
		gap := 1.0 + float64(k)*0.3 // the afterglow thins out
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
	for i, lag := range []float64{0, 0.15, 0.4} { // the ping, and fainter echoes behind it
		r := reach * sonarSpring.at(age-lag)
		if r <= 1 {
			continue
		}
		col := c.style(mix(cPurple, cFaint, min(1, age/sonarSecs*0.9+float64(i)*0.15)), i == 0 && age < 1.2)
		for a := 0.0; a < 2*math.Pi; a += 0.8 / r {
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
