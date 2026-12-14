package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Welcome's title: the burst's cards in order, the title after them, and
// glitches now and then.
func TestNoeTitle(t *testing.T) {
	demoApp(t, 100, 30)
	words := map[string]bool{}
	for f := range noeLen() {
		words[strings.ToLower(noeAt(f).word)] = true
	}
	for _, w := range noeBurst {
		if !words[strings.ToLower(w)] {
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
}

// Every shape and every effect draws the word, exactly the room's size.
func TestNoeShapesAndEffects(t *testing.T) {
	demoApp(t, 100, 30)
	check := func(what string, c noeShot) {
		t.Helper()
		lines := noeView(c, 71, 7)
		ink := false
		for _, l := range lines {
			if ansi.StringWidth(l) != 71 {
				t.Errorf("%s: a line %d wide, not 71", what, ansi.StringWidth(l))
			}
			ink = ink || strings.TrimSpace(ansi.Strip(l)) != ""
		}
		if len(lines) != 7 || !ink {
			t.Errorf("%s: %d lines, ink %v", what, len(lines), ink)
		}
	}
	for sh := range shapes {
		c := noeCard("matrix", 5)
		c.shape, c.fx, c.size = sh, 0, 1
		check("shape "+string(rune('a'+sh)), c)
	}
	for fx := range effects {
		c := noeCard("deployed", 9)
		c.shape, c.fx, c.age = shBraille, 1<<fx, 2
		p := noeCard("synapse", 8)
		c.prev = &p
		check("effect "+string(rune('a'+fx)), c)
	}
	for n := range 400 {
		c := noeCard(noeBurst[n%len(noeBurst)], n)
		c.age = n % 4
		check(fmt.Sprint("card ", n), c)
	}
}

// The text under the title stays where it is through the burst.
func TestNoeTextStill(t *testing.T) {
	a := demoApp(t, 120, 40)
	a.step = a.index("Welcome")
	a.frame()
	s := a.cur().(*welcomeScreen)
	defer func(f int) { animFrame = f }(animFrame)
	where := ""
	for f := range noeLen() + 5 {
		animFrame = s.from + f + 1
		a.sameView = false
		lines := strings.Split(ansi.Strip(a.frame()), "\n")
		for i, l := range lines {
			if c := strings.Index(l, "Your own Matrix server"); c >= 0 {
				at := strings.Repeat(".", i) + strings.Repeat(" ", ansi.StringWidth(l[:c]))
				if where != "" && at != where {
					t.Fatalf("frame %d: the tagline moved", f)
				}
				where = at
			}
		}
	}
	if where == "" {
		t.Fatal("no tagline")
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
