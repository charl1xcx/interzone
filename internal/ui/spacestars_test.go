package ui

import (
	"slices"
	"strings"
	"testing"
)

// Spaces' constellation gathers each space's rooms round it, and the
// stars of rooms talked in this week twinkle.
func TestSpacesStars(t *testing.T) {
	a := demoApp(t, 140, 40)
	openSpaces(a)
	s := a.cur().(*roomsScreen)
	s.shape = slices.Index(roomViews, "constellation")
	got := s.pictured()
	if len(got) != len(s.list)+2 || got[len(got)-1].Space() {
		t.Fatalf("pictured %d for %d spaces and their 2 rooms", len(got), len(s.list))
	}
	if !s.animating() {
		t.Error("the stars stand still")
	}
	for i := range got {
		got[i].Week = 500
	}
	frames := map[string]bool{}
	for f := 1; f <= 40; f++ {
		animFrame = f * 3
		frames[strings.Join(roomConstellation(got, -1, 100, 20), "\n")] = true
	}
	animFrame = 0
	if len(frames) < 2 {
		t.Error("no star twinkles")
	}
}
