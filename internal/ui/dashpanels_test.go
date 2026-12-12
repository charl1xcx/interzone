package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// tab walks the panels in the order drawn, scrolling to the one focused;
// enter zooms it with what goes with it, esc shows them all again and
// stays on the Dashboard.
func TestDashboardPanels(t *testing.T) {
	a := demoApp(t, 120, 36)
	openDashboard(a)
	ds := a.cur().(*dashboardScreen)
	a.frame()
	if len(ds.drawn) < 6 || ds.drawn[0] != pCPU {
		t.Fatalf("drawn %v", ds.drawn)
	}
	key := func(k tea.KeyPressMsg) { a.Update(k); a.frame() }
	for range len(ds.drawn) - 1 {
		key(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if ds.focus != pContainers || ds.scroll == 0 {
		t.Fatalf("last panel: focus %d scroll %d", ds.focus, ds.scroll)
	}
	key(tea.KeyPressMsg{Code: tea.KeyTab})
	if ds.focus != pCPU {
		t.Fatalf("tab past the last: %d", ds.focus)
	}
	key(tea.KeyPressMsg{Code: tea.KeyEnter})
	v := ansi.Strip(a.frame())
	if !ds.zoom || !strings.Contains(v, "esc all panels") || !strings.Contains(v, "Heaviest") {
		t.Fatalf("zoomed CPU:\n%s", v)
	}
	key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if ds.zoom || a.cur().name() != "Dashboard" {
		t.Fatalf("esc: zoom %v on %s", ds.zoom, a.cur().name())
	}
	if cmd, ok := ds.click("panel:" + "4"); !ok || cmd != nil || ds.focus != pSystem || ds.zoom {
		t.Fatalf("click focuses: focus %d zoom %v", ds.focus, ds.zoom)
	}
	ds.click("panel:4")
	if !ds.zoom {
		t.Error("a click on the focused panel didn't zoom it")
	}
}

// A new reading springs the meter there over a few frames, then frames
// stop.
func TestDashboardSprings(t *testing.T) {
	a := demoApp(t, 120, 36)
	openDashboard(a)
	ds := a.cur().(*dashboardScreen)
	defer func(f int) { animFrame = f }(animFrame)
	animFrame = 1
	ds.bars = [4]springBar{}
	ds.aim()
	want := ds.cpuFrac()
	var seen []float64
	for range 60 {
		animFrame++
		a.frame() // moves every meter one frame
		seen = append(seen, ds.bars[0].pos)
		if !ds.animating() {
			break
		}
	}
	if len(seen) < 3 || seen[0] >= want || seen[len(seen)-1] < want-0.01 || ds.animating() {
		t.Errorf("want %.2f, moved %v, still animating %v", want, seen, ds.animating())
	}
}
