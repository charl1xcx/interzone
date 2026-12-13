package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/deploy"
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
	s.busy, s.days, s.st = false, days, &deploy.ServerStatus{History: h}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "Messages a day") || !strings.Contains(f, "full around") {
		t.Fatalf("Trends:\n%s", f)
	}
}

// g draws Federations as a graph and Rooms as bubbles; a click on a
// server or a room picks it, and a bubble goes back to the list.
func TestGraphAndBubbles(t *testing.T) {
	a := demoApp(t, 140, 40)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	fs.update(runes("g"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "nearer: more rooms shared") {
		t.Fatalf("no graph:\n%s", f)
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
	if roomViews[rs.shape] != "servers" {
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
