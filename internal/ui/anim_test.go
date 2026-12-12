package ui

import (
	"math"
	"testing"

	"github.com/charmbracelet/harmonica"
	"github.com/charmbracelet/x/ansi"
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

// The radar moves as masses on springs: the beam swings past each bearing
// and settles on it, a swept contact rings down, a ping bursts past its
// reach and falls back.
func TestRadarSprings(t *testing.T) {
	step := sweepSecs / 8
	peak := 0.0
	for tt := 0.0; tt < step; tt += 0.01 {
		peak = max(peak, beamAngle(tt))
	}
	if peak <= math.Pi/4 || peak > math.Pi/4*1.4 {
		t.Errorf("the beam's first step peaks at %.3f, want just past %.3f", peak, math.Pi/4)
	}
	// The formula is the spring itself, stepped frame by frame after a
	// target moving a bearing each step.
	sp := harmonica.NewSpring(harmonica.FPS(springFPS), 10, 0.42)
	pos, vel := 0.0, 0.0
	for i := 1; i <= 30*springFPS; i++ {
		target := math.Floor(float64(i-1)/springFPS/step) + 1
		pos, vel = sp.Update(pos, vel, target)
		if got := beamSpring.steps(float64(i)/springFPS, step); math.Abs(got-pos) > 0.01 {
			t.Fatalf("at %.2fs the beam is %.4f steps round, Harmonica says %.4f", float64(i)/springFPS, got, pos)
		}
	}
	if beamAngle(0) != 0 || flash(0) != 1 || flash(flashSpring.secs()) != 0 {
		t.Errorf("rest: beam %v, flash %v then %v", beamAngle(0), flash(0), flash(flashSpring.secs()))
	}
	dark, again := false, false
	for tt := 0.0; tt < flashSpring.secs(); tt += 0.01 {
		if flash(tt) == 0 {
			dark = true
		} else if dark {
			again = true
		}
	}
	if !dark || !again {
		t.Errorf("a flash should go dark past its swing and glow once more: dark %v again %v", dark, again)
	}
	over := 0.0
	for tt := 0.0; tt < sonarSecs; tt += 0.01 {
		over = max(over, sonarSpring.at(tt))
	}
	if over <= 1 {
		t.Errorf("a ping never passes its reach: %.3f", over)
	}
}
