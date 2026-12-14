package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/harmonica"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

func TestAnimTicksOnlyWhereSomethingMoves(t *testing.T) {
	a := demoApp(t, 100, 30)
	a.step, a.animOn = a.index("Welcome"), false
	if a.animate() == nil {
		t.Fatal("Welcome's logo should tick")
	}
	if a.animate() != nil {
		t.Error("a second tick while one is on its way")
	}
	a.animOn = false
	t.Setenv("INTERZONE_MOTION", "off")
	if a.animate() != nil {
		t.Error("INTERZONE_MOTION=off still ticks")
	}
	t.Setenv("INTERZONE_MOTION", "")
	a.step = a.index("Manage")
	if a.animate() != nil {
		t.Error("Manage doesn't move, yet it ticks")
	}
}

func TestFlowBar(t *testing.T) {
	defer func(f int) { animFrame = f }(animFrame)
	animFrame = 0
	still := flowBar(0.5, 20, true)
	if still != flowBar(0.5, 20, false) {
		t.Error("frame 0 should be the still picture")
	}
	animFrame = 8
	if flowBar(0.5, 20, true) == still {
		t.Error("the bar doesn't shimmer while running")
	}
	if w := ansi.StringWidth(flowBar(0.3, 17, true)); w != 17 {
		t.Errorf("bar is %d wide, want 17", w)
	}
}

// The spring every motion rides goes 0 to 1 without going back, and
// cycles join up.
func TestEase(t *testing.T) {
	if ease(0) != 0 || ease(1) != 1 || cycle(0, 3) != 0 || swing(0, 3) != 0 || swing(1.5, 3) != 1 {
		t.Fatalf("ends: %v %v %v %v %v", ease(0), ease(1), cycle(0, 3), swing(0, 3), swing(1.5, 3))
	}
	prev := 0.0
	for i := 1; i <= 100; i++ {
		e := ease(float64(i) / 100)
		if e < prev {
			t.Fatalf("goes back at %d: %v < %v", i, e, prev)
		}
		prev = e
	}
}

// The radar moves on critically damped springs: the beam matches a
// Harmonica spring stepped frame by frame after its target, never turns
// back, and once going turns at one steady speed; nothing overshoots.
func TestRadarSprings(t *testing.T) {
	sp := harmonica.NewSpring(harmonica.FPS(springFPS), 4, 1)
	every := sweepSecs / fine
	pos, vel := 0.0, 0.0
	for i := 1; i <= 30*springFPS; i++ {
		pos, vel = sp.Update(pos, vel, math.Floor(float64(i-1)/springFPS/every+1e-9)+1)
		if got := followSpring.steps(float64(i)/springFPS, every); math.Abs(got-pos) > 0.01 {
			t.Fatalf("at %.2fs the beam is %.4f steps round, Harmonica says %.4f", float64(i)/springFPS, got, pos)
		}
	}
	want := 2 * math.Pi / sweepSecs * 0.1 // radians each 0.1s frame
	prev := beamAngle(0)
	for f := 1; f <= 600; f++ {
		a := beamAngle(float64(f) * 0.1)
		if a < prev {
			t.Fatalf("the beam turned back at frame %d", f)
		}
		if f > 30 && math.Abs(a-prev-want) > want*0.03 {
			t.Fatalf("frame %d moved %.4f, want a steady %.4f", f, a-prev, want)
		}
		prev = a
	}
	for _, s := range []spring{followSpring, flashSpring, sonarSpring, snapSpring, rippleSpring} {
		if slices.Max(s) > 1 {
			t.Errorf("a radar spring overshoots: %.3f", slices.Max(s))
		}
	}
	if beamAngle(0) != 0 || flash(0) != 1 || flash(flashSpring.secs()) != 0 {
		t.Errorf("rest: beam %v, flash %v then %v", beamAngle(0), flash(0), flash(flashSpring.secs()))
	}
}

// Host's map moves on the app's frames, at the pace of the other maps.
func TestHostMapTicks(t *testing.T) {
	a := demoApp(t, 120, 36)
	openHostMap(a)
	defer localMirror.Store(false)
	a.animOn = false
	if a.animate() == nil {
		t.Error("Host's map doesn't ask for frames")
	}
}

// ctrl+a calms everything: no ticks until it's pressed again, and it's
// remembered.
func TestCalm(t *testing.T) {
	a := demoApp(t, 100, 30)
	a.step, a.animOn = a.index("Welcome"), false
	a.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	a.animOn = false
	if !calm() || a.animate() != nil || !strings.Contains(ansi.Strip(a.status), "calm") {
		t.Fatalf("ctrl+a didn't calm it: %q", a.status)
	}
	a.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	a.animOn = false
	if calm() || a.animate() == nil {
		t.Error("ctrl+a again didn't move it")
	}
}

// Deploy's stations: a stop a step, solid track as far as it's come, and
// a car rolling into the step running.
func TestStations(t *testing.T) {
	s := &deployScreen{running: true, plan: []deploy.Step{deploy.StepAnsible, deploy.StepPlaybook, deploy.StepInstall},
		states: map[deploy.Step]stepState{deploy.StepAnsible: done, deploy.StepPlaybook: active}}
	defer func(f int) { animFrame = f }(animFrame)
	animFrame = 0
	if got := ansi.Strip(s.stations(21)); got != "●▸────────◉─────────○" {
		t.Errorf("stations %q", got)
	}
	s.states[deploy.StepPlaybook], s.states[deploy.StepInstall] = done, failed
	if got := ansi.Strip(s.stations(21)); got != "●━━━━━━━━━●━━━━━━━━━✗" {
		t.Errorf("stations %q", got)
	}
}

// Started for real, the boot screen shows a moment, its lines coming up,
// and a key goes straight in.
func TestBoot(t *testing.T) {
	a := demoApp(t, 100, 30)
	a.Init()
	if f := ansi.Strip(a.frame()); strings.Contains(f, "▸ config") {
		t.Fatalf("the tube didn't come on first:\n%s", f)
	}
	a.bootAt = time.Now().Add(-crtFor - decodeFor)
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "▸ config") || strings.Contains(f, "▸ menu") {
		t.Fatalf("no boot screen, or all of it at once:\n%s", f)
	}
	a.bootAt = time.Now().Add(-bootFor * 5 / 6)
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "▸ menu") {
		t.Errorf("the lines didn't come:\n%s", f)
	}
	// The lines stay where they are while they come and the cards flash.
	where := map[string]string{}
	for ms := crtFor + time.Second; ms < bootFor-crtOffFor; ms += 40 * time.Millisecond {
		a.bootAt = time.Now().Add(-ms)
		for i, l := range strings.Split(ansi.Strip(a.frame()), "\n") {
			for _, w := range []string{"▸ config", "▸ menu"} {
				if c := strings.Index(l, w); c >= 0 {
					at := fmt.Sprint(i, ansi.StringWidth(l[:c]))
					if where[w] != "" && where[w] != at {
						t.Fatalf("%s moved at %v", w, ms)
					}
					where[w] = at
				}
			}
		}
	}
	if len(where) != 2 {
		t.Errorf("lines missing: %v", where)
	}
	a.bootAt = time.Now().Add(-bootFor + crtOffFor/2)
	if f := ansi.Strip(a.frame()); strings.Contains(f, "▸ config") && !a.waiting() {
		t.Error("the tube doesn't go off into the app")
	}
	a.Update(runes("j"))
	if f := ansi.Strip(a.frame()); strings.Contains(f, "▸ config") {
		t.Error("a key didn't go in")
	}
	b := demoApp(t, 100, 30)
	t.Setenv("INTERZONE_MOTION", "off")
	b.Init()
	if b.booting() {
		t.Error("boots with motion off")
	}
}

// A run shows how long that kind usually takes on this server, from the
// last ones, and about how long is left.
func TestRunETA(t *testing.T) {
	demoApp(t, 140, 40)
	s := &deployScreen{opts: deploy.Options{Action: deploy.ActionInstall}, running: true}
	if s.eta() != "" {
		t.Error("an estimate with no run before")
	}
	for _, d := range []time.Duration{5 * time.Minute, 7 * time.Minute, 6 * time.Minute} {
		noteRunTime(s.runKey(), d)
	}
	s.elapsed = 2 * time.Minute
	if got := ansi.Strip(s.eta()); !strings.Contains(got, "usually 6m 00s here · about 4 min left") {
		t.Errorf("eta %q", got)
	}
	s.elapsed = 9 * time.Minute
	if got := ansi.Strip(s.eta()); !strings.Contains(got, "longer than usual") {
		t.Errorf("eta %q", got)
	}
}

// The boot screen comes on as a tube does: a line from the middle, then
// the picture opening out from it, and all of it by the end.
func TestCRTOn(t *testing.T) {
	lines := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	start := crtOn(lines, 20, 0.15)
	if !strings.Contains(start[4], "━") || strings.Join(start[:4], "")+strings.Join(start[5:], "") != "" {
		t.Errorf("start: %q", start)
	}
	if mid := strings.Join(crtOn(lines, 20, 0.65), ""); !strings.Contains(mid, "e") || strings.Contains(mid, "a") {
		t.Errorf("halfway shows the middle and not the top: %q", mid)
	}
	if end := crtOn(lines, 20, 0.999); end[0] != "a" && end[1] != "b" {
		t.Errorf("the end isn't the whole picture: %q", end)
	}
}
