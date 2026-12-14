package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	zone "github.com/lrstanley/bubblezone/v2"
	"interzone/internal/deploy"
	"slices"
	"strings"
	"testing"
	"time"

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

// F puts the selected server in focus, and a click on it again takes it
// out.
func TestFocus(t *testing.T) {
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

// Close up, Iran's map names smaller towns, and marks no peaks.
func TestRelief(t *testing.T) {
	a := demoApp(t, 150, 48)
	a.Update(gotoMsg("Live"))
	got := ansi.Strip(a.frame())
	if !strings.Contains(got, "Kashan") || strings.Contains(got, "▲") {
		t.Errorf("no town, or a peak, on the map:\n%s", got)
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

// From Tehran, a server in Mumbai is reached by the Gulf's cables, one in
// Istanbul over land, and x draws them so.
func TestCableRoute(t *testing.T) {
	tehran := [2]float64{51.39, 35.69}
	sea := cableRoute(tehran, [2]float64{72.88, 19.08})
	if len(sea) < 4 || !slices.ContainsFunc(sea, func(p routePt) bool { return !p.land && p.p[0] > 56 && p.p[0] < 70 && p.p[1] < 27 }) {
		t.Errorf("Mumbai not by sea: %v", sea)
	}
	land := cableRoute(tehran, [2]float64{28.98, 41.01})
	if slices.ContainsFunc(land, func(p routePt) bool { return p.p[1] < 30 }) {
		t.Errorf("Istanbul by sea: %v", land)
	}
	a := demoApp(t, 150, 48)
	openFederations(a)
	a.cur().update(runes("x"))
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "cables by Tele") || !strings.Contains(got, "x arcs") {
		t.Errorf("x didn't switch to cables:\n%s", got)
	}
}

// l on Federations picks where the server is; Live then has it too, and
// enter with nothing typed goes back to its address's place.
func TestServerPlace(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	for _, k := range []string{"l", "B", "u", "s", "h", "e", "h", "r"} {
		a.Update(runes(k))
	}
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "Where is example.org?") || !strings.Contains(got, "Bushehr") {
		t.Fatalf("no picker:\n%s", got)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	fs := a.cur().(*fedScreen)
	if fs.picker.on || fs.place == nil || fs.place.Town != "Bushehr" {
		t.Fatalf("picked %+v, still picking %v", fs.place, fs.picker.on)
	}
	a.Update(gotoMsg("Live"))
	ls := a.cur().(*liveScreen)
	if ls.place == nil || ls.place.Town != "Bushehr" {
		t.Fatalf("Live has %+v", ls.place)
	}
	a.Update(runes("l"))
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if ls.place != nil || loadPlace(serverPlaceFile(), "example.org") != nil {
		t.Errorf("not forgotten: %+v", ls.place)
	}
}

// A country can be picked too, and is kept.
func TestServerPlaceCountry(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	for _, k := range []string{"l", "G", "e", "r", "m"} {
		a.Update(runes(k))
	}
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "Germany (country)") {
		t.Fatalf("no Germany:\n%s", got)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if p := loadPlace(serverPlaceFile(), "example.org"); p == nil || p.Country != "DE" || p.Town != "Germany" {
		t.Errorf("kept %+v", p)
	}
}

// c searches the servers' countries: space shows only the marked, tab
// hides them, ctrl+r clears, and enter leaves the marks on.
func TestCountryFilter(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	all := len(fs.rows())
	key := func(ks ...string) {
		for _, k := range ks {
			switch k {
			case "space":
				a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			case "tab":
				a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			case "enter":
				a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			case "ctrl+r":
				a.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
			default:
				a.Update(runes(k))
			}
		}
	}
	key("c", "g", "e", "r")
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "Germany") || !strings.Contains(got, "Countries") {
		t.Fatalf("no search:\n%s", got)
	}
	key("space")
	for _, r := range fs.rows() {
		if fedCountry(r) != "DE" {
			t.Errorf("only Germany, but %s in %s", r.Name, fedCountry(r))
		}
	}
	key("space", "tab", "enter")
	if fs.cpick.on || len(fs.rows()) == all || slices.ContainsFunc(fs.rows(), func(r deploy.FedServer) bool { return fedCountry(r) == "DE" }) {
		t.Errorf("Germany not hidden: %d of %d, picking %v", len(fs.rows()), all, fs.cpick.on)
	}
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "country not DE") {
		t.Errorf("chip doesn't say so:\n%s", got)
	}
	key("c", "ctrl+r", "enter")
	if len(fs.rows()) != all {
		t.Errorf("not cleared: %d of %d", len(fs.rows()), all)
	}
	if f := parseCountries(countryFilter{"DE": 1, "US": -1}.String()); f["DE"] != 1 || f["US"] != -1 || len(f) != 2 {
		t.Errorf("saved views lose it: %v", f)
	}
}

// A click on a country on Federations' map shows only its servers; + and
// - zoom in and out.
func TestMapClickAndZoom(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	a.frame()
	x, y := lastMap.project(51.4, 32.5) // Iran, well inside
	if cc := mapClickCountry(fmt.Sprintf("mapc:%d:%d", int(y)/4, int(x)/2)); cc != "IR" {
		t.Fatalf("clicked %q", cc)
	}
	var z *zone.ZoneInfo              // the map row, where it is on screen
	time.Sleep(50 * time.Millisecond) // bubblezone records zones in the background
	for _, zid := range marked {
		if strings.HasPrefix(zid, fmt.Sprintf("mapc:%d#", int(y)/4)) {
			z = zone.Get(zid)
		}
	}
	if z == nil {
		t.Fatal("map rows not marked")
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: z.StartX + int(x)/2, Y: z.StartY})
	if fs.countries["IR"] != 1 {
		t.Fatalf("the click didn't mark Iran: %v", fs.countries)
	}
	for _, r := range fs.rows() {
		if fedCountry(r) != "IR" {
			t.Errorf("%s isn't in Iran", r.Name)
		}
	}
	before := lastMap.scale
	a.Update(runes("+"))
	a.frame()
	if lastMap.scale <= before {
		t.Errorf("+ didn't zoom: %v → %v", before, lastMap.scale)
	}
	a.Update(runes("-"))
	a.frame()
	if lastMap.scale != before {
		t.Errorf("- didn't zoom back: %v", lastMap.scale)
	}
}

// 5 draws rings around this server at 50, 100 and 200 ms.
func TestPingRings(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	worldKey("Federations")
	defer worldKey("Federations")
	a.Update(runes("5"))
	defer fxKey("5")
	got := ansi.Strip(a.frame())
	for _, want := range []string{"~50 ms", "~100 ms", "ping"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
}

// A storm gathers over a country whose servers all fail, none over one
// that's well.
func TestOutageWeather(t *testing.T) {
	c := newMapCanvas(60, 20, false)
	c.outageWeather([]*mapNode{
		{key: "IR/Tehran", x: 40, y: 40, fail: true},
		{key: "TR/Ankara", x: 80, y: 40},
	}, 0)
	got := strings.Join(c.render(), "\n")
	if strings.Count(ansi.Strip(got), "☁") != 2 {
		t.Errorf("want one cloud of two:\n%s", ansi.Strip(got))
	}
}

// K cuts the first cable on the way to the server, the way goes round,
// longer or as long, and K with none left mends them all.
func TestCableCut(t *testing.T) {
	defer cutCable("")
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	fs.cables = true
	for fs.cursor = range fs.rows() {
		if r, _ := fs.current(); r.Addr.IsValid() {
			if route, ok := fs.routeOf(r); ok {
				if _, names := routeKm(route); len(names) > 0 {
					break
				}
			}
		}
	}
	r, _ := fs.current()
	route, _ := fs.routeOf(r)
	was, names := routeKm(route)
	a.Update(runes("K"))
	if !cutCables[names[0]] || !strings.Contains(fs.info, names[0]+" cut") {
		t.Fatalf("K didn't cut %s: %q", names[0], fs.info)
	}
	route, _ = fs.routeOf(r)
	now, after := routeKm(route)
	if slices.Contains(after, names[0]) || now < was-1 {
		t.Errorf("the way still takes %s, or got shorter: %v %.0f < %.0f", names[0], after, now, was)
	}
	if !strings.Contains(ansi.Strip(a.frame()), "Way") {
		t.Error("the card doesn't show the way")
	}
}

// T plays the week: a server first seen two days ago isn't on the map at
// its start, and is by its end.
func TestTimeLapse(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	late := fs.rows()[0].Name
	saveCache("fed-seen", map[string]time.Time{late: time.Now().Add(-48 * time.Hour)})
	a.Update(runes("T"))
	frame := ansi.Strip(a.frame())
	all := len(fs.rows())
	if !strings.Contains(frame, "⏵") || !strings.Contains(frame, plural(all-1, "server")) {
		t.Errorf("at the start, want %s on the clock:\n%s", plural(all-1, "server"), frame)
	}
	fs.lapse = time.Now().Add(-19 * time.Second)
	if frame := ansi.Strip(a.frame()); !strings.Contains(frame, "· "+plural(all, "server")) {
		t.Errorf("at the end, want all %d:\n%s", all, frame)
	}
	fs.lapse = time.Now().Add(-21 * time.Second)
	if strings.Contains(ansi.Strip(a.frame()), "⏵") {
		t.Error("the time-lapse didn't end")
	}
}

// g's fourth picture is the globe, and a drag turns it.
func TestGlobe(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	for range 3 {
		a.Update(runes("g"))
	}
	defer func() { a.Update(runes("g")); globeSpin = 0 }() // back to the map, which is saved
	if got := ansi.Strip(a.frame()); !strings.Contains(got, "◆you") || !strings.Contains(got, "globe") {
		t.Fatalf("no globe after g g g:\n%s", got)
	}
	a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 40, Y: 20})
	a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 50, Y: 20})
	if globeSpin != -30 {
		t.Errorf("dragged 10 cells, turned %v°", globeSpin)
	}
	a.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 50, Y: 20})
	a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 90, Y: 20})
	if globeSpin != -30 {
		t.Errorf("a new drag jumped: %v°", globeSpin)
	}
}

// The constellation names each space and draws a line to its rooms.
func TestRoomConstellation(t *testing.T) {
	demoApp(t, 80, 24) // the click zones
	rooms := []deploy.Room{{ID: "!a", Name: "Lounge", Members: 5}, {ID: "!b", Name: "Off", Members: 2},
		{ID: "!s", Name: "Readers", Type: "m.space", Members: 9, Children: []string{"!a"}}}
	pic := ansi.Strip(strings.Join(roomConstellation(rooms, -1, 80, 20), "\n"))
	if !strings.Contains(pic, "Readers") || !strings.Contains(pic, "spaces joined") {
		t.Errorf("no space named:\n%s", pic)
	}
	alone := ansi.Strip(strings.Join(roomConstellation(rooms[:2], -1, 80, 20), "\n"))
	if strings.Count(pic, "⠂")+strings.Count(pic, "⠄")+strings.Count(pic, "⠁") <= strings.Count(alone, "⠂")+strings.Count(alone, "⠄")+strings.Count(alone, "⠁") {
		t.Error("no line from the space to its room")
	}
}
