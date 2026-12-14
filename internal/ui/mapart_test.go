package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sun is overhead near Greenwich at noon UTC and on the other side at
// midnight; at the June solstice it's north.
func TestDaylight(t *testing.T) {
	noon := time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)
	lon, lat := sunAt(noon)
	if lon > 1 || lon < -1 || lat < 22 {
		t.Fatalf("noon: %v %v", lon, lat)
	}
	if daylight(0, 51, lon, lat) <= 0 || daylight(180, 0, lon, lat) >= 0 {
		t.Error("London isn't lit or the Pacific is, at noon")
	}
}

// The wave is as wide as asked and moves with the phase.
func TestWave(t *testing.T) {
	s := []float64{1, 5, 20, 3}
	a, b := wave(s, 30, 0), wave(s, 30, 0.7)
	if ansi.StringWidth(a) != 30 || a == b {
		t.Errorf("%q / %q", ansi.Strip(a), ansi.Strip(b))
	}
	if wave(nil, 30, 0) != "" {
		t.Error("a wave of nothing")
	}
}

// F puts the selected server in focus, and a click on it again takes it
// out; a key ends the idle tour and gives the map back as it was.
func TestFocusAndTour(t *testing.T) {
	a := demoApp(t, 140, 40)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	a.Update(runes("F"))
	if !fs.focus {
		t.Fatal("F didn't focus")
	}
	if cmd, ok := fs.click("row:" + itoa(fs.cursor)); !ok || fs.focus {
		t.Errorf("a click on the selected one kept the focus (%v)", cmd)
	}
	touring, tourWas, mapFull = true, "", "Federations"
	t.Cleanup(func() { touring, mapFull = false, "" })
	a.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if touring || mapFull != "" || fs.cursor != 0 {
		t.Errorf("after a key: touring %v, full %q, cursor %d", touring, mapFull, fs.cursor)
	}
}

// A click on the replay's timeline moves it there, paused.
func TestReplayScrub(t *testing.T) {
	l := &live{replay: &replay{totals: make([]float64, 144), playing: true}}
	if !l.replayClick("rp:100") || l.replay.at != 100 || l.replay.playing {
		t.Errorf("at %d playing %v", l.replay.at, l.replay.playing)
	}
	if l.replayClick("row:3") {
		t.Error("took a row's click")
	}
	if !strings.HasPrefix(l.clock(), "◷ ") {
		t.Errorf("clock %q", l.clock())
	}
}

// Close up, Iran's map names its peaks and smaller towns.
func TestRelief(t *testing.T) {
	a := demoApp(t, 150, 48)
	a.Update(gotoMsg("Live"))
	got := ansi.Strip(a.frame())
	for _, want := range []string{"▲", "Dinar 4409", "Kashan"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q on the map:\n%s", want, got)
		}
	}
}

// g on Live goes map, graph, charts; the graph counts people under the sun.
func TestLiveGraph(t *testing.T) {
	a := demoApp(t, 150, 48)
	a.Update(gotoMsg("Live"))
	ls := a.cur().(*liveScreen)
	a.Update(runes("g"))
	if f := ansi.Strip(a.frame()); fedPics[ls.pic] != "graph" || !strings.Contains(f, "people") || !strings.Contains(f, "near: busy this hour") {
		t.Fatalf("no graph (%s):\n%s", fedPics[ls.pic], f)
	}
	a.Update(runes("g"))
	if fedPics[ls.pic] != "charts" {
		t.Errorf("then %s", fedPics[ls.pic])
	}
}
