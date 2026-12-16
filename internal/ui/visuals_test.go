package ui

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"interzone/internal/logx"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"rsc.io/qr"
)

// zoneAt is where the leftmost zone whose id starts with prefix is drawn.
func zoneAt(a *App, prefix string) (x, y int, ok bool) {
	a.frame()
	time.Sleep(50 * time.Millisecond) // bubblezone records zones in the background
	for _, id := range marked {
		if z := zone.Get(id); strings.HasPrefix(id, prefix) && !z.IsZero() && (!ok || z.StartX < x) {
			x, y, ok = z.StartX, z.StartY, true
		}
	}
	return x, y, ok
}

func TestTrends(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	day := func(back int) time.Time { return time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -back) }
	days := map[time.Time]int{day(0): 5, day(1): 50, day(8): 1, day(400): 999} // the last is past the year
	got := ansi.Strip(heatmap(days, 120, now))
	if !strings.Contains(got, "56 messages in 53 weeks") || !strings.Contains(got, "busiest 12 Dec 2026, 50") {
		t.Fatalf("heatmap:\n%s", got)
	}

	var h []deploy.Sample
	for i := range 7 * 48 {
		h = append(h, deploy.Sample{At: time.Now().Add(-time.Duration(7*48-i) * 30 * time.Minute), DiskTotal: 100e9, DiskUsed: 50e9 + int64(i)*50e6})
	}
	if got := ansi.Strip(diskChart(&deploy.ServerStatus{History: h}, 100, 9)); !strings.Contains(got, "full around") {
		t.Fatalf("a growing disk has no forecast:\n%s", got)
	}

	ds := []deploy.Deploy{
		{Time: now, Commit: "aaa", Subject: "Upgrade Synapse"},
		{Time: now.Add(-time.Hour), Commit: "bbb", Subject: "Upgrade Element"},
		{Time: now.Add(-48 * time.Hour), Commit: "aaa", Subject: "Upgrade Synapse"},
	}
	lines := strings.Split(ansi.Strip(updatesTimeline(ds, 100)), "\n")
	if !strings.Contains(lines[3], "↶") || !strings.Contains(lines[3], "back to") || strings.Contains(lines[4], "↶") || strings.Contains(lines[5], "↶") {
		t.Fatalf("only the newest went back to an earlier install:\n%s", strings.Join(lines, "\n"))
	}

	a := demoApp(t, 120, 50)
	a.jump(a.index("Trends"))
	s := a.cur().(*trendsScreen)
	s.busy, s.act = false, &deploy.Activity{Days: days, People: 40}
	s.st = &deploy.ServerStatus{History: h, MemTotal: 8 << 30, MemAvail: 4 << 30, CPUs: 2, CPU: 0.2, Load: [3]float64{0.4, 0.4, 0.4}}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "Messages a day") || !strings.Contains(f, "full around") {
		t.Fatalf("Trends:\n%s", f)
	}
	// The plan starts at twice the people, and + and - step it.
	if s.grow != 100 {
		t.Fatalf("grow to %d", s.grow)
	}
	s.update(runes("+"))
	s.update(runes("+"))
	s.update(runes("-"))
	if s.grow != 250 {
		t.Fatalf("after + + -: %d", s.grow)
	}
	s.update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	s.update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "at 250 people") || !strings.Contains(f, "A server for that") {
		t.Fatalf("plan:\n%s", f)
	}
}

// The plan scales the server's figures by the people and says what's
// more than the server has.
func TestGrowthPlan(t *testing.T) {
	act := &deploy.Activity{People: 10, Days: map[time.Time]int{}}
	for i := range 30 {
		act.Days[time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -i)] = 100
	}
	var h []deploy.Sample
	for i := range 8 {
		h = append(h, deploy.Sample{At: time.Now().Add(-time.Duration(7-i) * 24 * time.Hour), DiskTotal: 100e9, DiskUsed: 10e9 + int64(i)*1e9})
	}
	st := &deploy.ServerStatus{History: h, MemTotal: 4 << 30, MemAvail: 1 << 30, CPUs: 2, Load: [3]float64{1, 1, 1}}
	c := &config.Config{Homeserver: "synapse"}
	got := ansi.Strip(growthPlan(c, act, st, 100, 120))
	for _, want := range []string{"at 100 people", "9.3 GB/day", "15 CPUs (more than this server's 2)", "disk for a year (more than this server's"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in\n%s", want, got)
		}
	}
	if !strings.Contains(strings.Split(got, "\n")[1], "100") || !strings.Contains(strings.Split(got, "\n")[1], "1000") {
		t.Fatalf("messages a day:\n%s", got)
	}
}

// g draws Federations as a graph and Rooms as bubbles; a click on a
// server or a room picks it, and a bubble goes back to the list.
func TestGraphAndBubbles(t *testing.T) {
	a := demoApp(t, 140, 40)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	fs.update(runes("g"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "big: users · near: rooms") || !strings.Contains(f, "340 users · 12 rooms") || !strings.Contains(f, "7 servers") {
		t.Fatalf("no graph, or no card for the picked server or count under the sun:\n%s", f)
	}
	fs.cursor = 0
	x, y, ok := zoneAt(a, "row:3#")
	if !ok || x > 90 { // the list, right of the graph, has the same ids
		t.Fatalf("server 3 isn't clickable on the graph (%d,%d)", x, y)
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if fs.cursor != 3 {
		t.Fatalf("clicked server 3, cursor %d", fs.cursor)
	}

	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.update(runes("g"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "size: disk use") {
		t.Fatalf("no bubbles:\n%s", f)
	}
	rs.cursor = 0
	x, y, ok = zoneAt(a, "row:1#")
	if !ok {
		t.Fatal("a room isn't clickable")
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if rs.cursor != 1 || rs.shape != 0 {
		t.Fatalf("clicked room 1: cursor %d, still %s", rs.cursor, roomViews[rs.shape])
	}
}

// A heavier room's bubble is bigger, however small the rooms are next to
// the heaviest.
func TestBubbleSizes(t *testing.T) {
	rooms := []deploy.Room{{DataBytes: 5 << 30}, {DataBytes: 40 << 20}, {DataBytes: 20 << 20}, {DataBytes: 2 << 20}, {DataBytes: 100 << 10}, {}}
	r := bubbleRadii(rooms, []int{0, 1, 2, 3, 4, 5}, 220, 120)
	for k := 1; k < len(r); k++ {
		if r[k-1]-r[k] < 1 { // a dot apart at least, to be seen
			t.Fatalf("radii %v", r)
		}
	}
}

// A Persian room's name on its bubble reads in order, letters joined, as
// it does in the list: the canvas keeps it one piece for visualRTL.
func TestBubbleRTL(t *testing.T) {
	defer func(was bool) { terminalBidi = was }(terminalBidi)
	terminalBidi = false
	const name = "گفتگو"
	a := demoApp(t, 140, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.all = []deploy.Room{{ID: "!fa:example.org", Name: name, DataBytes: 1 << 30}}
	rs.sortRooms("")
	rs.update(runes("g"))
	if want := rtlLine(name); !strings.Contains(ansi.Strip(a.frame()), want) {
		t.Fatalf("no %q (%U) on the bubble:\n%s", want, []rune(want), ansi.Strip(a.frame()))
	}
}

// g steps Rooms through every view and G back; in each picture a click on
// a room goes back to the list on it.
func TestRoomViews(t *testing.T) {
	a := demoApp(t, 140, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.update(runes("G"))
	if roomViews[rs.shape] != "constellation" {
		t.Fatalf("G from the list went to %s", roomViews[rs.shape])
	}
	for v := 1; v < len(roomViews); v++ {
		rs.shape, rs.cursor = v, len(rs.list)-1 // a room with nothing on disk, in none of the pictures
		if f := ansi.Strip(a.frame()); !strings.Contains(f, "view "+roomViews[v]) {
			t.Fatalf("%s:\n%s", roomViews[v], f)
		}
		x, y, ok := zoneAt(a, "row:")
		if !ok {
			t.Fatalf("no room to click in %s", roomViews[v])
		}
		var want int
		for _, id := range marked {
			if z := zone.Get(id); strings.HasPrefix(id, "row:") && z.StartX == x && z.StartY == y {
				_, _ = fmt.Sscanf(id, "row:%d", &want)
			}
		}
		a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
		if rs.shape != 0 || rs.cursor != want {
			t.Fatalf("click in %s: view %s, cursor %d, want %d", roomViews[v], roomViews[rs.shape], rs.cursor, want)
		}
	}
}

// Servers draws up to 45 rooms, naming as many as there are lines.
func TestRoomServers45(t *testing.T) {
	var rooms []deploy.Room
	for i := range 60 {
		rooms = append(rooms, deploy.Room{Name: fmt.Sprintf("room %02d", i), Members: 100 - i, Servers: map[string]int{"example.org": 1, fmt.Sprintf("s%d.example", i%7): 2}})
	}
	got := ansi.Strip(strings.Join(roomServers(rooms, 50, "example.org", 120, 21), "\n"))
	if !strings.Contains(got, "the 45 rooms with the most members (20 named") || !strings.Contains(got, "room 50") || strings.Contains(got, "room 46") {
		t.Fatalf("\n%s", got)
	}
}

// J on Manage opens the audit log: this server's changes, newest first,
// a failed one marked, and e saves them as CSV.
func TestAuditScreen(t *testing.T) {
	a := demoApp(t, 120, 36)
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	_ = os.MkdirAll(filepath.Dir(deploy.AuditFile()), 0o700)
	srv := config.Active()
	_ = os.WriteFile(deploy.AuditFile(), []byte(
		`{"At":"2026-12-01T10:00:00Z","Server":"`+srv+`","Domain":"example.org","Via":"playbook","What":"restarted the services"}`+"\n"+
			`{"At":"2026-12-02T10:00:00Z","Server":"other","Domain":"other.org","Via":"playbook","What":"not ours"}`+"\n"+
			`{"At":"2026-12-03T10:00:00Z","Server":"`+srv+`","Domain":"example.org","Account":"admin","Via":"admin API","What":"deleted the room !r:example.org","Err":"M_FORBIDDEN"}`+"\n"), 0o600)
	a.jump(a.index("Manage"))
	press(a, runes("J"))
	s, ok := a.cur().(*auditScreen)
	if !ok {
		t.Fatalf("J opened %s", a.cur().name())
	}
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "2 changes") || strings.Contains(f, "not ours") || !strings.Contains(f, "✗ M_FORBIDDEN") ||
		strings.Index(f, "deleted the room") > strings.Index(f, "restarted the services") {
		t.Fatalf("\n%s", f)
	}
	s.update(runes("e"))
	b, err := os.ReadFile(filepath.Join(config.DataDir(), "audit-"+srv+".csv"))
	if err != nil || !strings.Contains(string(b), "admin API,admin,deleted the room !r:example.org,M_FORBIDDEN") {
		t.Fatalf("%v\n%s", err, b)
	}
}

// / narrows Reports, Media and Audit; esc brings the whole list back, and
// keys typed into the search don't act on the list.
func TestListSearch(t *testing.T) {
	a := demoApp(t, 120, 36)
	typeIn := func(s screen, text string) {
		for _, r := range text {
			s.update(runes(string(r)))
		}
	}
	rp := a.screens[a.index("Reports")].(*reportsScreen)
	rp.cfg = a.cfg
	rp.update(reportsMsg{server: rp.server, gen: rp.gen, reports: []deploy.Report{{Sender: "@spam:example.org", Reason: "spam"}, {Sender: "@bob:other.org", Reason: "rude"}}})
	typeIn(rp, "/rude")
	if len(rp.reports) != 1 || rp.reports[0].Sender != "@bob:other.org" || rp.confirm != "" {
		t.Fatalf("reports %v, confirm %q", rp.reports, rp.confirm)
	}
	rp.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !rp.handlesEsc() || rp.typing() {
		t.Fatal("after enter the search should stay, not typing")
	}
	rp.update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(rp.reports) != 2 || rp.handlesEsc() {
		t.Fatalf("esc left %d", len(rp.reports))
	}

	md := a.screens[a.index("Media")].(*mediaScreen)
	md.cfg = a.cfg
	md.use = &deploy.MediaUse{Users: []deploy.MediaOwner{{Name: "@alice:example.org"}, {Name: "@bob:example.org"}}}
	typeIn(md, "/bob")
	if r := md.rows(); len(r) != 1 || r[0].Name != "@bob:example.org" {
		t.Fatalf("media rows %v", r)
	}

	au := a.screens[a.index("Audit")].(*auditScreen)
	au.all = []deploy.AuditEntry{{What: "restarted the services"}, {What: "deleted the room", Account: "admin"}}
	au.refilter()
	typeIn(au, "/room")
	if len(au.entries) != 1 || au.entries[0].What != "deleted the room" {
		t.Fatalf("audit %v", au.entries)
	}
}

// space marks people and rooms; X, b and x then act on all the marked,
// and esc unmarks them.
func TestMarkSeveral(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	us.cursor = 0
	rows := us.rows()
	first, second := rows[0].u.ID, rows[1].u.ID
	us.update(tea.KeyPressMsg{Code: tea.KeySpace})
	us.update(tea.KeyPressMsg{Code: tea.KeySpace})
	if got := us.bulkIDs(); len(got) != 2 || !slices.Contains(got, first) || !slices.Contains(got, second) {
		t.Fatalf("marked %v", got)
	}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "✓ 2 marked") {
		t.Fatalf("no marked chip:\n%s", f)
	}
	us.update(runes("X"))
	if f := ansi.Strip(a.frame()); us.mode != usersBulk || !strings.Contains(f, "Deactivate the 2 people you marked?") {
		t.Fatalf("X:\n%s", f)
	}
	us.update(tea.KeyPressMsg{Code: tea.KeyEscape})
	us.update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(us.picked) != 0 {
		t.Fatalf("esc left %v", us.picked)
	}

	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.cursor = 0
	rs.update(tea.KeyPressMsg{Code: tea.KeySpace})
	rs.update(tea.KeyPressMsg{Code: tea.KeySpace})
	rs.update(runes("b"))
	if f := ansi.Strip(a.frame()); rs.confirm != "pickblock" || !strings.Contains(f, "Block the 2 rooms you marked?") {
		t.Fatalf("b:\n%s", f)
	}
	rs.update(tea.KeyPressMsg{Code: tea.KeyEscape})
	rs.update(runes("x"))
	if f := ansi.Strip(a.frame()); rs.confirm != "pickdelete" || !strings.Contains(f, "Delete the 2 rooms you marked?") {
		t.Fatalf("x:\n%s", f)
	}
}

// g cycles Federations through map, graph and charts, and switches Live
// to its charts; the charts use the minutes the live reading kept.
func TestMapCharts(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	now := time.Now()
	fs.live.keep([]deploy.Hit{
		{At: now.Add(-2 * time.Minute), Who: "matrix.example.de", Fed: true, N: 30},
		{At: now.Add(-2 * time.Minute), Who: "@someone:example.org", N: 99}, // not another server's: not counted
	}, now, fs.fedKey)
	if got := fs.live.series("", 3, now); got[1] != 30 {
		t.Errorf("the last minutes: %v", got)
	}
	a.Update(runes("g"))
	a.Update(runes("g"))
	f := ansi.Strip(a.frame())
	if fedPics[fs.pic] != "charts" || !strings.Contains(f, "sending to them") || !strings.Contains(f, "by software") || !strings.Contains(f, "last hour") {
		t.Fatalf("g g didn't show the charts:\n%s", f)
	}
	a.Update(runes("g"))
	if fedPics[fs.pic] != "globe" {
		t.Error("g didn't go on to the globe")
	}
	a.Update(runes("g"))
	if fedPics[fs.pic] != "map" {
		t.Error("g didn't come back to the map")
	}

	openLive(a)
	a.Update(runes("g"))
	a.Update(runes("g")) // past the graph
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "where they are") || !strings.Contains(f, "active this minute") {
		t.Fatalf("g didn't show Live's charts:\n%s", f)
	}
}

// m moves the list beside or below the map; f shows the map alone on the
// whole terminal, and esc brings the rest back.
func TestMapLayoutAndFull(t *testing.T) {
	t.Cleanup(func() { mapLayouts, mapFull = nil, "" })
	a := demoApp(t, 150, 48)
	openLive(a)
	listRow := func() int {
		for i, l := range strings.Split(ansi.Strip(a.frame()), "\n") {
			if strings.Contains(l, "@sara") {
				return i
			}
		}
		t.Fatal("no @sara")
		return 0
	}
	if mapLayout("Live") != 0 {
		t.Fatal("not auto at first")
	}
	beside := listRow()
	a.Update(runes("m")) // side by side: auto's choice at this width
	a.Update(runes("m")) // map on top
	if mapLayoutNames[mapLayout("Live")] != "map on top" || listRow() <= beside+5 {
		t.Fatalf("m m didn't put the list below the map (row %d, was %d)", listRow(), beside)
	}
	mapLayouts = nil // read back from the file
	if mapLayoutNames[mapLayout("Live")] != "map on top" {
		t.Error("the layout wasn't kept")
	}

	a.Update(runes("f"))
	f := ansi.Strip(a.frame())
	if strings.Contains(f, "Manage") || strings.Contains(f, "@sara") || strings.Contains(f, "radar effects") || len(strings.Split(f, "\n")) != 48 {
		t.Fatalf("f left UI around the map:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if mapFull != "" || !strings.Contains(ansi.Strip(a.frame()), "Manage") {
		t.Fatal("esc didn't bring the UI back")
	}
}

// C lists a list's columns; space hides one or shows an extra one, kept
// for the next time, and the list follows.
func TestColumnPicker(t *testing.T) {
	a := demoApp(t, 150, 48)
	for _, open := range []func(*App){openFederations, openLive} {
		open(a)
		name := a.cur().name()
		all := a.cur().(colScreen).allCols()
		a.Update(runes("C"))
		f := ansi.Strip(a.frame())
		if !strings.Contains(f, "Columns on "+name) || !strings.Contains(f, "[✓] req/min") || !strings.Contains(f, "[ ] address") {
			t.Fatalf("%s: no picker:\n%s", name, f)
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeySpace})                                                  // the first after the name: hide it
		for range len(all) - slices.IndexFunc(all, func(c col) bool { return c.title == "address" }) { // row i is column i+1
			a.Update(tea.KeyPressMsg{Code: tea.KeyUp}) // up from the top wraps to the bottom
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeySpace}) // show address
		a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		colPrefs = nil
		if colShown(name, all[1]) || !colShown(name, all[slices.IndexFunc(all, func(c col) bool { return c.title == "address" })]) {
			t.Fatalf("%s: the choices weren't kept", name)
		}
		f = ansi.Strip(a.frame())
		var header string // address shows only where there's room for it, so the hidden one is checked
		for _, l := range strings.Split(f, "\n") {
			if strings.Contains(l, " name ") {
				header = l
			}
		}
		if strings.Contains(f, "Columns on") || header == "" || strings.Contains(header, all[1].title) {
			t.Fatalf("%s: the list didn't follow:\n%s", name, f)
		}
	}
}

// A click on any column's title sorts by it, the new ones too, on all
// five lists; Live and Media start busiest and biggest first.
func TestEveryColumnSorts(t *testing.T) {
	a := demoApp(t, 150, 48)
	openLive(a)
	ls := a.cur().(*liveScreen)
	if liveSorts[ls.sortBy] != "req/min" {
		t.Fatal("Live doesn't start busiest first")
	}
	ls.click("col:name")
	if liveSorts[ls.sortBy] != "name" || ls.users()[0].id != "@ana:example.org" {
		t.Errorf("Live by name: %s first", ls.users()[0].id)
	}
	openMedia(a)
	ms := a.cur().(*mediaScreen)
	if mediaSorts[ms.sortBy] != "size" {
		t.Fatal("Media doesn't start biggest first")
	}
	ms.click("col:files")
	if r := ms.rows(); mediaSorts[ms.sortBy] != "files" || r[0].Name != "@telegram_88:example.org" {
		t.Errorf("Media by files: %s first", r[0].Name)
	}
	for _, c := range a.screens {
		if cs, ok := c.(colScreen); ok {
			for _, col := range cs.allCols()[1:] {
				if !slices.Contains(append(append(append(append(slices.Clone(userSorts), roomSorts...), fedSorts...), liveSorts...), append(logSorts, "size", "files", "share", "last upload", "last opened", "average", "members", "media", "created", "active")...), col.title) {
					t.Errorf("%s's %s column doesn't sort", c.name(), col.title)
				}
			}
		}
	}
}

// O reverses the sort, as does a second click on the sorted column, the
// header marking it; o goes on to the next sort the usual way round.
func TestSortReverses(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	first := func() string { return fs.rows()[0].Name }
	big := first()
	a.Update(runes("O"))
	if first() == big || !strings.Contains(ansi.Strip(a.frame()), "↑users") {
		t.Fatalf("O didn't reverse: %s first", first())
	}
	fs.click("col:users")
	if first() != big {
		t.Errorf("a click on the sorted column didn't reverse it back: %s first", first())
	}
	a.Update(runes("O"))
	a.Update(runes("o"))
	if fs.rev {
		t.Error("o kept the reversal on the next sort")
	}

	openMedia(a)
	ms := a.cur().(*mediaScreen)
	ms.click("col:size")
	if !ms.rev || ms.rows()[0].Name != "@bob:example.org" {
		t.Errorf("Media: a click on size didn't reverse it: %s first", ms.rows()[0].Name)
	}
}

// E writes the list as shown, with the columns C shows, to CSV and JSON.
func TestExportList(t *testing.T) {
	a := demoApp(t, 150, 48)
	home := t.TempDir()
	t.Setenv("HOME", home) // after demoApp's
	openFederations(a)
	saveViewPrefs(map[string]int{"col:Federations:rooms": 2, "col:Federations:status": 1})
	colPrefs = nil
	_, cmd := a.Update(runes("E"))
	if msg := cmd(); !strings.HasPrefix(fmt.Sprint(msg), "✓ 7 rows") {
		t.Fatalf("export: %v", msg)
	}
	csvs, _ := filepath.Glob(filepath.Join(home, "interzone-federations-*.csv"))
	if len(csvs) != 1 {
		t.Fatalf("no CSV: %v", csvs)
	}
	b, _ := os.ReadFile(csvs[0])
	lines := strings.Split(string(b), "\n")
	if lines[0] != "name,users,req/min,software,where,15 min,status" || !strings.HasPrefix(lines[1], "matrix.example.de,340,40,") || !strings.HasSuffix(lines[1], ",working") {
		t.Errorf("CSV:\n%s", b)
	}
	j, _ := os.ReadFile(strings.TrimSuffix(csvs[0], ".csv") + ".json")
	if !strings.Contains(string(j), `"name": "matrix.example.de"`) {
		t.Errorf("JSON:\n%s", j)
	}
}

// V saves the list's filters, sort and columns under a name; enter on it
// later brings them all back.
func TestSavedViews(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	a.Update(runes("O"))                                       // reversed
	saveViewPrefs(map[string]int{"col:Federations:status": 1}) // an extra column
	a.Update(runes("V"))
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // + save this view
	for _, r := range "big ones" {
		a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.views.open || len(loadViews()["Federations"]) != 1 {
		t.Fatalf("not saved: %+v", loadViews())
	}
	a.Update(runes("o")) // another sort, the usual way round
	saveViewPrefs(map[string]int{"col:Federations:status": 2})
	a.Update(runes("V"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "big ones") || !strings.Contains(f, "reversed true") {
		t.Fatalf("not listed:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	colPrefs = nil
	if fedSorts[fs.sortBy] != "users" || !fs.rev || !colShown("Federations", col{title: "status", off: true}) {
		t.Errorf("not brought back: sort %s rev %v", fedSorts[fs.sortBy], fs.rev)
	}
	// From anywhere, ctrl+k opens the screen with the view on.
	a.cfg.APIOnly = true // as if installed: the menu opens Federations
	a.Update(runes("o"))
	a.jump(a.index("Users"))
	a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	for _, r := range "view: big" {
		a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.cur().name() != "Federations" || fedSorts[fs.sortBy] != "users" || !fs.rev {
		t.Errorf("ctrl+k didn't open the view: %s, sort %s rev %v", a.cur().name(), fedSorts[fs.sortBy], fs.rev)
	}
	a.Update(runes("V"))
	a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	a.Update(runes("x"))
	if len(loadViews()["Federations"]) != 0 {
		t.Error("x didn't forget it")
	}
}

// A network whose people all go quiet while another's carry on is called
// out as that network's outage; one quiet alone with the rest isn't.
func TestNetworkOutage(t *testing.T) {
	now := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	var users []liveUser
	var hits []deploy.Hit
	for i := range 4 {
		mci, tci := fmt.Sprintf("@m%d:x", i), fmt.Sprintf("@t%d:x", i)
		users = append(users, liveUser{id: mci, ip: netip.MustParseAddr("37.98.0.1")}, liveUser{id: tci, ip: netip.MustParseAddr("2.176.0.1")})
		for m := 20; m >= 1; m-- {
			at := now.Add(-time.Duration(m) * time.Minute)
			hits = append(hits, deploy.Hit{At: at, Who: tci})
			if m > 5 { // MCI's went quiet 5 minutes ago
				hits = append(hits, deploy.Hit{At: at, Who: mci})
			}
		}
	}
	var l live
	l.keep(hits, now, func(h deploy.Hit) []string { return []string{h.Who} })
	nets := networks(users, &l, now)
	if len(nets) != 2 {
		t.Fatalf("networks: %+v", nets)
	}
	for _, n := range nets {
		if n.out != (n.name == "MCI") {
			t.Errorf("%s out=%v", n.name, n.out)
		}
	}
	if rows := networkRows(nets, 120, 4); !strings.Contains(ansi.Strip(rows[0]), "MCI's people all went quiet at 14:25") {
		t.Errorf("warning: %q", ansi.Strip(rows[0]))
	}
	if nets := networks(users[:1], &l, now); len(nets) != 1 || nets[0].out { // nobody else on: the server's, not MCI's
		t.Errorf("alone: %+v", nets)
	}
}

// Q on Tokens draws the invite's QR code in a holographic style: c, s
// and l change it and are kept, and the code underneath is the same.
func TestTokenQR(t *testing.T) {
	a := demoApp(t, 140, 60)
	openTokens(a)
	a.Update(runes("Q"))
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "q7KzR2mWx9PtL4vNb8Hc") || !strings.Contains(f, appsPage) || !strings.Contains(f, "▀") || !strings.Contains(f, "Style  opal") {
		t.Fatalf("no QR:\n%s", f)
	}
	a.Update(runes("c"))
	a.Update(runes("s"))
	a.Update(runes("l"))
	ts := a.cur().(*tokensScreen)
	if f := ansi.Strip(a.frame()); ts.style != (qrStyle{1, 1, true}) || !strings.Contains(f, "Style  aurora · dots · logo") || !strings.Contains(f, "● ") {
		t.Fatalf("style %+v:\n%s", ts.style, f)
	}
	if p := viewPrefs(); p["qr.palette"] != 1 || p["qr.shape"] != 1 || p["qr.logo"] != 1 {
		t.Errorf("not kept: %v", p)
	}
	// The grid is the code's, but for the clear middle under the logo.
	g, _ := newQRGrid(appsPage, true)
	code, _ := qr.Encode(appsPage, qr.H)
	for y := range code.Size {
		for x := range code.Size {
			gx, gy := x+g.quiet, y+g.quiet
			if g.on[gy][gx] != (code.Black(x, y) && !g.inLogo(gx, gy)) || g.finder[gy][gx] && g.inLogo(gx, gy) {
				t.Fatalf("module %d,%d", x, y)
			}
		}
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if ts.qr {
		t.Error("esc didn't close it")
	}
}

// p saves the invite card as a PNG at the chosen width, and every style
// of it scans (zbar reads dark-on-light only: the light styles).
func TestTokenQRPNG(t *testing.T) {
	a := demoApp(t, 140, 60)
	home := t.TempDir()
	t.Setenv("HOME", home)
	openTokens(a)
	a.Update(runes("Q"))
	a.Update(runes("p"))
	ts := a.cur().(*tokensScreen)
	ts.form.get("size").choice = 4 // other
	ts.form.get("px").input.SetValue("300")
	if msg := ts.savePNG()(); !strings.HasPrefix(fmt.Sprint(msg), "✓ saved") {
		t.Fatalf("%v", msg)
	}
	f, err := os.Open(filepath.Join(home, "interzone-invite-example.org-opal-300.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	if err != nil || img.Bounds().Dx() != 300 || img.Bounds().Dy() != 450 {
		t.Fatalf("%v %v", err, img.Bounds())
	}
	if _, err := exec.LookPath("zbarimg"); err != nil {
		return
	}
	for p, pal := range qrPalettes {
		for s := range qrShapes {
			if pal.dark {
				continue
			}
			path := filepath.Join(home, fmt.Sprintf("%d-%d.png", p, s))
			_ = writeQRCard(path, appsPage, "example.org", "tok", qrStyle{p, s, s%2 == 0}, 600)
			if out, _ := exec.Command("zbarimg", "-q", "--raw", path).Output(); strings.TrimSpace(string(out)) != appsPage {
				t.Errorf("%s %s doesn't scan: %q", pal.name, qrShapes[s], out)
			}
		}
	}
}

// d on Federations checks the chosen server from yours, and the card
// lists the steps with what the failing one means.
func TestFedDiagnose(t *testing.T) {
	a := demoApp(t, 160, 48)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	r, _ := fs.current()
	a.Update(runes("d")) // its command would SSH: not run
	if !fs.diag.running || !strings.Contains(ansi.Strip(a.frame()), "following the steps to "+r.Name) {
		t.Fatal("no check running")
	}
	a.Update(fedDiagMsg{name: r.Name, steps: []deploy.FedStep{{What: "synapse", Detail: "sending fails"},
		{What: "dns", OK: true, Detail: "x is 192.0.2.9"}, {What: "port", OK: true, Detail: "x:8448 answers in 80 ms"},
		{What: "certificate", Detail: "certificate has expired"}}})
	f := ansi.Strip(a.frame())
	for _, want := range []string{"✗ Certificate  certificate has expired", "Their certificate is refused"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
	if v := fedVerdict([]deploy.FedStep{{What: "synapse"}, {What: "dns", OK: true}, {What: "port", OK: true}}); !strings.HasPrefix(v, "Everything answers now: t") {
		t.Errorf("all fine but failing: %s", v)
	}
}

// Beside the list, Users' and Rooms' cards fill the screen's height with
// all there is, read once the cursor rests (or on i), and scroll.
func TestDetailCards(t *testing.T) {
	a := demoApp(t, 160, 40)
	a.cfg.APIOnly, a.cfg.APIToken = true, "t"
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	r, _ := rs.current()
	if !strings.Contains(ansi.Strip(a.frame()), "More comes once the cursor rests here.") {
		t.Error("no word of the details to come")
	}
	if a.onPicture(restMsg{r.ID}) != nil || a.wantRest() == nil || a.onPicture(restMsg{r.ID}) == nil || !rs.details[r.ID].running {
		t.Fatal("not read once the cursor rested")
	}
	at := time.Date(2026, 12, 13, 14, 2, 0, 0, time.Local)
	today := int(time.Now().Unix() / 86400)
	d := &deploy.RoomDetails{Topic: "Talk about cats", JoinRule: "public", History: "shared", Version: "10", Encryption: "m.megolm.v1.aes-sha2",
		Inside: deploy.RoomInside{
			Servers: []deploy.ServerCount{{Name: "example.org", Members: 12}, {Name: "matrix.org", Members: 3}},
			Power:   []deploy.PowerLevel{{User: "@sara:example.org", Level: 100}},
			Changes: []deploy.MemberChange{{User: "@tom:matrix.org", Membership: "leave", At: at}}},
		Local: []string{"@sara:example.org"}, Extremities: 40, Children: []string{"!kid:example.org"},
		Messages: deploy.Messages{Days: map[int]int{today: 5, today - 40: 2}, Last: time.Now().Add(-time.Hour)}}
	for i := range 40 {
		d.Local = append(d.Local, fmt.Sprintf("@m%02d:example.org", i))
	}
	a.Update(roomDetailsMsg{server: rs.server, id: r.ID, d: d})
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "↓") || !strings.Contains(f, "pgdn") {
		t.Errorf("no more to scroll to:\n%s", f)
	}
	for range 6 {
		a.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		f += ansi.Strip(a.frame())
	}
	for _, want := range []string{"Talk about cats", "Who joins  anyone", "Messages   5 in 30 days · 7 in a year", "Open ends  40 forward extremities",
		"@sara:example.org  100", "example.org                   12", "@m28:example.org", "and 11 more", "Holds      !kid:example.org", "pgup", "Changed from interzone"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
	a.Update(runes("j"))
	if a.frame(); rs.cardTop != 0 {
		t.Error("the next room's card doesn't start at its top")
	}

	openUsers(a)
	us := a.cur().(*usersScreen)
	id := us.selectedID()
	us.loadDetails(id)
	a.Update(userDetailsMsg{server: us.server, id: id, d: &deploy.UserDetails{
		Sessions: []deploy.Session{{ID: "ABC", Name: "Element", IP: "203.0.113.5", LastSeen: time.Now()}},
		IPs:      []deploy.IPSeen{{IP: "198.51.100.1", At: time.Now()}},
		Rooms:    []string{"!r:example.org", "!dm:example.org"}, DMs: []string{"!dm:example.org"},
		Power: map[string]int{"!r:example.org": 100}, Suspended: true}})
	f = ""
	for range 4 {
		f += ansi.Strip(a.frame())
		a.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	for _, want := range []string{"Sessions · 1", "Element  203.0.113.5", "Connected from · 1", "Rooms · 2, 1 direct", "admin", "suspended",
		"Messages are read from the database", "◆ joined"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
}

// A person's timeline puts each thing where it fell between joining and
// now.
func TestPersonTimeline(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(100 * time.Hour)
	d := &deploy.UserDetails{Uploads: []deploy.Upload{{At: from.Add(50 * time.Hour)}}, Sessions: []deploy.Session{{LastSeen: to}},
		Reported: []deploy.Report{{At: from.Add(-time.Hour)}}} // before they joined: left out
	line := []rune(ansi.Strip(personTimeline(from, to, d, 11)[0]))
	if string(line) != "◆────▲────●" {
		t.Errorf("timeline %q", string(line))
	}
}

// Trends' punchcard puts each hour's requests in its weekday's row and
// names the busiest hour.
func TestPunchcard(t *testing.T) {
	mon := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local) // a Monday
	p := ansi.Strip(punchcard(map[time.Time]int{mon.Add(14 * time.Hour): 50, mon.Add(48*time.Hour + 9*time.Hour): 10}))
	lines := strings.Split(p, "\n")
	if !strings.HasPrefix(lines[1], "Mon  "+strings.Repeat("· ", 14)+"■ ") || strings.Count(lines[3], "■") != 1 {
		t.Errorf("grid:\n%s", p)
	}
	full := map[time.Time]int{}
	for h := range 24 {
		full[mon.Add(time.Duration(h)*time.Hour)] = 10
		full[mon.Add(time.Duration(24+h)*time.Hour)] = 10
	}
	full[mon.Add(28*time.Hour)] = 1 // Tuesday 04:00
	if got := quietest(full); got != "The quietest hour is 04:00, with 2% of the week's requests." {
		t.Errorf("quietest: %q", got)
	}
	if !strings.Contains(p, "60 requests since Mon 14:00; the busiest hour is Mondays at 14:00 (50)") {
		t.Errorf("summary:\n%s", p)
	}
	a := demoApp(t, 140, 60)
	a.jump(a.index("Trends"))
	a.Update(punchMsg{server: a.cur().(*trendsScreen).server, hours: map[time.Time]int{mon: 5}})
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "When it's busy") || !strings.Contains(f, "Sun  ") {
		t.Errorf("not on Trends:\n%s", f)
	}
}

// Reachability lists what the server reaches, with the day's strip, and
// when the world is cut off but Iran isn't, says so and points at the
// mirror.
func TestReachability(t *testing.T) {
	a := demoApp(t, 150, 48)
	a.jump(a.index("Reach"))
	s := a.cur().(*reachScreen)
	ts := deploy.ReachTargets(nil)
	var res []deploy.ReachResult
	for _, x := range ts {
		ok := x.Group == deploy.ReachIran || x.Name == "interzone mirror" || x.Name == "IPFS swarm"
		res = append(res, deploy.ReachResult{Name: x.Name, OK: ok, Ms: 40, Err: map[bool]string{false: "timed out"}[ok]})
	}
	a.Update(reachMsg{server: s.server, targets: ts, res: res})
	f := ansi.Strip(a.frame())
	for _, want := range []string{"a national cut", "Setup › network, Blackout", "Aparat", "40 ms", "timed out", "Docker Hub"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
	if h, _, _ := loadCache[map[string][]reachSample]("reach"); len(h["GitHub"]) != 1 || h["GitHub"][0].OK {
		t.Errorf("history: %+v", h)
	}
	now := time.Now()
	strip := ansi.Strip(reachStrip([]reachSample{{At: now.Add(-23 * time.Hour), OK: true}, {At: now, OK: false}}, 24, now))
	if strip != "▮"+strings.Repeat("·", 22)+"▮" {
		t.Errorf("strip %q", strip)
	}
}

// Servers shows every server side by side: whether it answers, and its
// people, disk and failing federations as last read, with their age.
func TestFleet(t *testing.T) {
	a := demoApp(t, 160, 40)
	openServers(a)
	ss := a.cur().(*serversScreen)
	write := func(server, name string, data any) {
		p := cachePathOf(server, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		b, _ := json.Marshal(cached[any]{time.Now().Add(-2 * time.Hour), data})
		_ = os.WriteFile(p, b, 0o600)
	}
	write("lab", "userlist", deploy.UserList{Users: []deploy.MatrixUser{{ID: "@a:x"}, {ID: "@b:x"}, {ID: "@c:x", Deactivated: true}, {ID: "@bot:x", Bridge: "telegram"}}})
	write("lab", "status", deploy.ServerStatus{Disks: []deploy.Disk{{Mount: "/", Total: 100, Used: 93}, {Mount: "/boot", Total: 10, Used: 1}}})
	write("lab", "federation", deploy.Federation{Servers: []deploy.FedServer{{Name: "a"}, {Name: "b", Failing: time.Now()}}})
	for _, p := range ss.list {
		ss.fleet[p.Name] = fleetOf(p.Name)
	}
	a.Update(fleetMsg{"lab", deploy.Health{Up: true}})
	a.Update(fleetMsg{"default", deploy.Health{Err: "timed out"}})
	f := ansi.Strip(a.frame())
	var lab string
	for _, l := range strings.Split(f, "\n") {
		if strings.Contains(l, "lab.example.net") {
			lab = l
		}
	}
	if !strings.Contains(lab, "● up") || !strings.Contains(lab, "93%") || !regexp.MustCompile(` 2 .* 1 .*2h ago`).MatchString(lab) || !strings.Contains(f, "timed out") {
		t.Errorf("fleet:\n%s", f)
	}
}

// Logs shows what interzone logged; v hides the lower levels and L
// changes what's recorded.
func TestLogs(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	slog.Info("changed", "what", "deactivated @bob")
	slog.Error("run failed", "err", "ssh: no route")
	a.Update(gotoMsg("Logs"))
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "deactivated @bob") || !strings.Contains(f, "ssh: no route") {
		t.Fatalf("not shown:\n%s", f)
	}
	a.Update(runes("v"))
	a.Update(runes("v"))
	if f := ansi.Strip(a.frame()); strings.Contains(f, "deactivated @bob") || !strings.Contains(f, "ssh: no route") {
		t.Errorf("warn and up still shows info:\n%s", f)
	}
	ls := a.cur().(*logsScreen)
	ls.show = slog.LevelDebug // all of them, to sort
	a.Update(runes("s"))
	if logSorts[ls.sortBy] != "level" || ls.entries[0].Msg != "run failed" {
		t.Errorf("by level: %s first", ls.entries[0].Msg)
	}
	ls.click("col:level")
	if !ls.rev || ls.entries[0].Level == slog.LevelError {
		t.Error("a second click on level doesn't reverse it")
	}
	a.Update(runes("L"))
	if logx.Level() != slog.LevelInfo { // from debug, the first
		t.Errorf("recording %v", logx.Level())
	}
}

// b on Logs saves a help bundle with names, addresses and secrets out.
func TestHelpBundle(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	c := a.cfg
	c.AdminPassword, c.APIToken, c.Target.Host = "hunter2-pw", "syt_YWRtaW4_abcdefghijklmnop_123", "203.0.113.9"
	slog.Info("changed", "what", "deactivated @bob:"+c.Domain, "from", "198.51.100.4", "mail", "bob@mail.example.net")
	slog.Error("run failed", "err", "ssh "+c.Target.Host+": login with hunter2-pw failed", "v6", "2001:db8::1", "at", "12:30:45")
	slog.Debug("token", "t", "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0", "commit", "0123456789abcdef0123456789abcdef01234567")
	logx.SetLevel(slog.LevelDebug)
	slog.Debug("token", "t", "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0", "commit", "0123456789abcdef0123456789abcdef01234567")
	dir := t.TempDir()
	path, err := helpBundle(c, dir, time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var all strings.Builder
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		all.WriteString("== " + f.Name + "\n" + string(b))
	}
	got := all.String()
	for _, leak := range []string{c.Domain, "hunter2", "203.0.113.9", "198.51.100.4", "2001:db8", "bob@", "@bob", "syt_", "c2VjcmV0"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q leaks:\n%s", leak, got)
		}
	}
	for _, keep := range []string{"== about.txt", "homeserver   synapse", "deactivated @<user>", "<ip>", "12:30:45", "0123456789abcdef0123456789abcdef01234567", "login with <secret> failed"} {
		if !strings.Contains(got, keep) {
			t.Errorf("no %q:\n%s", keep, got)
		}
	}
}

// Drift says what isn't applied, what was edited by hand and what
// changed on the server.
func TestDriftView(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.Update(gotoMsg("Drift"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "install first") || !strings.Contains(f, "Drift check") {
		t.Errorf("opened before any install:\n%s", f)
	}
	s := a.cur().(*driftScreen)
	s.err = nil
	s.d = deploy.Drift{Since: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local), Pending: []string{"matrix_synapse_federation_enabled"},
		HandEdits: []string{"matrix_synapse_max_upload_size_mb"}, Server: []string{"file /matrix/synapse/config/homeserver.yaml"}}
	f := ansi.Strip(s.view(120, 40))
	for _, want := range []string{"Not applied yet", "matrix_synapse_federation_enabled", "Edited by hand", "matrix_synapse_max_upload_size_mb",
		"Changed on the server", "homeserver.yaml", "Tue 1 Dec 10:00"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
	s.d = deploy.Drift{}
	if f := ansi.Strip(s.view(120, 40)); !strings.Contains(f, "vars.yml is as interzone wrote it") || !strings.Contains(f, "once interzone has recorded one") {
		t.Errorf("clean:\n%s", f)
	}
}

// T on Rooms asks for a Telegram export, checks it and the invites, and
// says why an import failed.
func TestTelegramImportForm(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a.Update(gotoMsg("Rooms"))
	s := a.cur().(*roomsScreen)
	s.busy = false
	s.update(runes("T"))
	if s.confirm != "telegram" || s.form == nil || !strings.Contains(ansi.Strip(a.frame()), "Import a Telegram group") {
		t.Fatalf("T: %q\n%s", s.confirm, ansi.Strip(a.frame()))
	}
	s.form.get("path").input.SetValue(t.TempDir())
	if s.update(formDoneMsg{}); s.err == nil || !strings.Contains(s.err.Error(), "no Telegram export") {
		t.Errorf("empty folder: %v", s.err)
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "result.json"), []byte(`{"name": "Owls", "id": 1, "messages": [{"id": 1, "type": "message", "date": "2021-03-04T12:00:00", "from": "Sara", "text": "hi"}]}`), 0o600)
	s.form.get("path").input.SetValue(dir)
	s.form.get("invite").input.SetValue("sara")
	if s.update(formDoneMsg{}); s.err == nil || !strings.Contains(s.err.Error(), "isn't a Matrix ID") {
		t.Errorf("bad invite: %v", s.err)
	}
	s.form.get("invite").input.SetValue("")
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"errcode": "M_UNKNOWN_TOKEN", "error": "Invalid access token passed."}`)
	}))
	defer refuse.Close()
	s.cfg.APIOnly, s.cfg.APIBase, s.cfg.APIToken = true, refuse.URL, "tok"
	cmd := s.update(formDoneMsg{})
	if s.tg == nil || s.tg.total != 1 || !strings.Contains(ansi.Strip(a.frame()), "importing Owls: 0 of 1") {
		t.Fatalf("not running:\n%s", ansi.Strip(a.frame()))
	}
	msgs := []tea.Cmd{cmd}
	for len(msgs) > 0 {
		c := msgs[0]
		msgs = msgs[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case tea.BatchMsg:
			msgs = append(msgs, m...)
		case tgProgressMsg, tgDoneMsg:
			msgs = append(msgs, s.update(m))
		}
		if s.tg == nil {
			break
		}
	}
	if s.tg != nil || s.err == nil || !strings.Contains(s.err.Error(), "importing Owls") {
		t.Errorf("failure: %v", s.err)
	}
}

// Everything that happens is logged: keys, screens, and errors screens
// show, once each; what's typed into a field never is.
func TestEverythingLogged(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_LOG", "debug")
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	a.Update(gotoMsg("Logs"))
	a.Update(runes("/"))
	for _, r := range "hunter2" {
		a.Update(runes(string(r)))
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(roomOpMsg{err: errors.New("the room went away")})
	a.Update(runes("r"))
	var lines []string
	for _, e := range logx.Read(200) {
		l := e.Level.String() + " " + e.Msg
		for _, at := range e.Attrs {
			l += " " + at[0] + "=" + at[1]
		}
		lines = append(lines, l)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"INFO screen from=", "to=Logs", "INFO key key=/ screen=Logs", "DEBUG typed screen=Logs", "INFO key key=esc", "INFO key key=r",
		"DEBUG message what=roomOpMsg", "err=the room went away"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	if strings.Contains(all, "hunter") || strings.Count(all, "WARN the room went away") != 1 {
		t.Errorf("typed text logged, or the error not once:\n%s", all)
	}
}

// The wheel over a card scrolls the card, not the list beside it.
func TestWheelScrollsCard(t *testing.T) {
	a := demoApp(t, 120, 18) // short, so the card overflows
	openUsers(a)
	us := a.cur().(*usersScreen)
	x, y, ok := zoneAt(a, "card:")
	if !ok {
		t.Fatal("no card zone")
	}
	deliver(a, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: x + 2, Y: y + 2})
	zoneAt(a, "card:") // drawn again, and its zones recorded
	if us.cardTop == 0 || us.cursor != 0 {
		t.Fatalf("card at %d, cursor %d", us.cardTop, us.cursor)
	}
	deliver(a, tea.MouseWheelMsg{Button: tea.MouseWheelUp, X: x + 2, Y: y + 2})
	if us.cardTop != 0 {
		t.Errorf("up left it at %d", us.cardTop)
	}
}

// A list longer than the screen has a scrollbar; clicking low on it and
// dragging back up moves the list.
func TestScrollbarDrag(t *testing.T) {
	a := demoApp(t, 120, 16)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	x, y, ok := zoneAt(a, "sbar:0")
	if !ok {
		t.Fatal("no scrollbar")
	}
	top := func() int { return tops[lastBar.key].top }
	deliver(a, tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y + lastBar.h - 1})
	if top() != lastBar.n-lastBar.fit || rs.cursor != 0 {
		t.Fatalf("click at the bottom: top %d, cursor %d", top(), rs.cursor)
	}
	deliver(a, tea.MouseMotionMsg{Button: tea.MouseLeft, X: x + 5, Y: y - 3})
	deliver(a, tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x + 5, Y: y})
	if top() != 0 || a.dragging || rs.cursor != 0 {
		t.Errorf("dragged to the top: top %d, dragging %v, cursor %d", top(), a.dragging, rs.cursor)
	}
	rx, ry, _ := zoneAt(a, "row:")
	deliver(a, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: rx, Y: ry})
	if top() != min(3, lastBar.n-lastBar.fit) || top() < 2 || rs.cursor != 0 {
		t.Errorf("wheel: top %d, cursor %d", top(), rs.cursor)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	a.frame()
	if top() != 1 {
		t.Errorf("a key brings the cursor back into view: top %d", top())
	}
}

// Left alone, the header's colours drift; a key stops them.
func TestDrift(t *testing.T) {
	a := demoApp(t, 120, 36)
	hueDrift = 0
	t.Cleanup(func() { hueDrift = 0 })
	a.lastKey = time.Now().Add(-time.Minute)
	if a.Update(hueMsg{}); hueDrift != 1 {
		t.Fatalf("hueDrift %d after a quiet minute", hueDrift)
	}
	a.Update(runes("j"))
	if a.Update(hueMsg{}); hueDrift != 1 {
		t.Errorf("drifted on after a key: %d", hueDrift)
	}
	if brandName() == gradient("interzone") {
		t.Error("the name didn't move")
	}
}

// The first list sees no newcomer; a server first seen later is new for
// a day, and only that one.
func TestNewcomers(t *testing.T) {
	demoApp(t, 80, 24)
	now := time.Now()
	a, b := deploy.FedServer{Name: "a.example"}, deploy.FedServer{Name: "b.example"}
	if n := newcomers("fed-seen", []deploy.FedServer{a}, now); len(n) != 0 {
		t.Fatalf("first list: %v", n)
	}
	if n := newcomers("fed-seen", []deploy.FedServer{a}, now.Add(time.Hour)); len(n) != 0 {
		t.Fatalf("again: %v", n)
	}
	n := newcomers("fed-seen", []deploy.FedServer{a, b}, now.Add(2*time.Hour))
	if !n["b.example"] || n["a.example"] {
		t.Errorf("b joins: %v", n)
	}
	if n := newcomers("fed-seen", []deploy.FedServer{a, b}, now.Add(30*time.Hour)); len(n) != 0 {
		t.Errorf("a day on: %v", n)
	}
}

// A drag that doesn't move the list, sideways or within a row, draws no
// frame: the drag kept up with the mouse no more once every move drew.
func TestDragSameRowNoFrame(t *testing.T) {
	a := demoApp(t, 120, 16)
	openRooms(a)
	x, y, ok := zoneAt(a, "sbar:0")
	if !ok {
		t.Fatal("no scrollbar")
	}
	deliver(a, tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y + lastBar.h - 1})
	a.View()
	a.lastView.Content, a.drawnAt = "kept", time.Time{} // past the frame gap: only a move draws
	a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x + 3, Y: y + lastBar.h - 1})
	if v := a.View(); v.Content != "kept" {
		t.Error("a sideways drag drew a frame")
	}
	a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x, Y: y})
	if v := a.View(); v.Content == "kept" {
		t.Error("a drag that moved the list drew nothing")
	}
}
