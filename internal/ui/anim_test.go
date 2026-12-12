package ui

import (
	"testing"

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
