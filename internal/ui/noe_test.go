package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Welcome's title: the burst's cards in order, the title after them,
// glitches now and then, and every card the room's size.
func TestNoeTitle(t *testing.T) {
	demoApp(t, 100, 30)
	if c := noeAt(0); c.word != "interzone" && c.word != "INTERZONE" {
		t.Errorf("the burst opens on %q", c.word)
	}
	words := map[string]bool{}
	for f := range noeLen() {
		words[strings.ToLower(noeAt(f).word)] = true
	}
	for _, w := range []string{"matrix", "synapse", "blackout"} {
		if !words[w] {
			t.Errorf("no %q in the burst", w)
		}
	}
	if noeAt(noeLen()) != noeTitleCard() {
		t.Error("the burst doesn't land on the title")
	}
	glitched := 0
	for f := noeLen(); f < noeLen()+150*4; f++ {
		if noeAt(f) != noeTitleCard() {
			glitched++
		}
	}
	if glitched == 0 || glitched > 4*12 {
		t.Errorf("%d frames of glitch in 24 seconds", glitched)
	}
	for n := range 60 {
		c := noeCard(noeWords[n%len(noeWords)], n)
		lines := noeView(c, 70, 7)
		if len(lines) != 7 {
			t.Fatalf("card %d: %d lines", n, len(lines))
		}
		ink := false
		for _, l := range lines {
			if ansi.StringWidth(l) > 70 {
				t.Errorf("card %d (%+v): a line %d wide", n, c, ansi.StringWidth(l))
			}
			ink = ink || strings.TrimSpace(ansi.Strip(l)) != ""
		}
		if !ink {
			t.Errorf("card %d (%+v) draws nothing", n, c)
		}
	}
}

// Welcome draws the title still when nothing moves, and a key cuts the
// burst short.
func TestNoeWelcome(t *testing.T) {
	a := demoApp(t, 120, 40)
	a.step = a.index("Welcome")
	s := a.cur().(*welcomeScreen)
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "▀") || !strings.Contains(f, "Your own Matrix server") {
		t.Fatalf("no title:\n%s", f)
	}
	defer func(f int) { animFrame = f }(animFrame)
	animFrame = s.from + 3
	s.update(tea.KeyPressMsg{Code: tea.KeyDown})
	if animFrame-s.from < noeLen() {
		t.Error("a key doesn't cut the burst")
	}
	s.leave(nil)
	if s.opened {
		t.Error("leaving keeps the burst done")
	}
}

func TestNoeWordsFitFrames(t *testing.T) {
	n := 0
	for _, f := range noeFrames {
		if f > 0 {
			n++
		}
	}
	if n != len(noeWords) {
		t.Errorf("%d cards for %d words", n, len(noeWords))
	}
}
