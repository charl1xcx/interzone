package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// Each milestone is told once; --plain tells none.
func TestCheers(t *testing.T) {
	demoApp(t, 100, 30)
	var said []string
	for range 10 {
		if l := deployCheer(); l != "" {
			said = append(said, ansi.Strip(l))
		}
	}
	if len(said) != 3 || !strings.Contains(said[0], "first deploy") || !strings.Contains(said[2], "Ten deploys") {
		t.Errorf("deploys: %q", said)
	}
	users := make([]deploy.MatrixUser, 120)
	for i := range users {
		users[i].ID = "@p" + string(rune('a'+i%26)) + ":example.org"
	}
	if peopleCheer(users) == "" || peopleCheer(users) != "" {
		t.Error("the 100th person: once")
	}
	if openCheer() != "" {
		t.Error("a year online, after a day")
	}
	st, _, _ := loadCache[cheerState]("cheers")
	st.First = time.Now().Add(-366 * 24 * time.Hour)
	saveCache("cheers", st)
	plain = true
	defer func() { plain = false }()
	if openCheer() != "" {
		t.Error("--plain cheers")
	}
}

func TestGreeting(t *testing.T) {
	for h, want := range map[int]string{2: "Up late.", 9: "Morning.", 14: "Afternoon.", 21: "Evening."} {
		if g := greeting(time.Date(2026, 1, 1, h, 0, 0, 0, time.Local)); g != want {
			t.Errorf("%d: %q", h, g)
		}
	}
	st := sinceState{prev: time.Now().Add(-3 * time.Hour)}
	if c := ansi.Strip(st.card(80)); !strings.Contains(c, "Nothing new since 3h ago, all healthy.") {
		t.Errorf("quiet card %q", c)
	}
}

// Right after a change that can be undone, u undoes it; another key lets it go.
func TestUndoBar(t *testing.T) {
	a := demoApp(t, 120, 36)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	openRooms(a)
	b, _ := json.Marshal(deploy.AuditEntry{At: time.Now(), Server: config.Active(), What: "blocked the room !a:example.org"})
	if os.MkdirAll(filepath.Dir(deploy.AuditFile()), 0o700) != nil || os.WriteFile(deploy.AuditFile(), append(b, '\n'), 0o600) != nil {
		t.Fatal("no audit file")
	}
	a.Update(roomOpMsg{to: "Rooms", info: "Lounge blocked"})
	if a.undo.what == "" || !strings.Contains(ansi.Strip(a.footer(120)), "u undoes it") {
		t.Fatalf("no offer: %q", ansi.Strip(a.footer(120)))
	}
	if _, cmd := a.Update(runes("u")); cmd == nil || a.undo.what != "" {
		t.Error("u didn't undo")
	}
	a.Update(roomOpMsg{to: "Rooms", info: "Lounge blocked"})
	a.Update(runes("j"))
	if a.undo.what != "" {
		t.Error("another key kept the offer")
	}
}

// Overview's week comes from what Users, Rooms and Trends last read.
func TestDigest(t *testing.T) {
	demoApp(t, 120, 36)
	now := time.Now()
	saveCache("userlist", deploy.UserList{Users: []deploy.MatrixUser{{ID: "@a:x", Created: now.Add(-time.Hour)}, {ID: "@b:x", Created: now.Add(-30 * 24 * time.Hour)}}})
	saveCache("rooms", []deploy.Room{{ID: "!a", Active: now.Add(-time.Hour)}, {ID: "!b"}})
	day := now.UTC().Truncate(24 * time.Hour)
	saveCache("activity", deploy.Activity{Days: map[time.Time]int{day: 40, day.AddDate(0, 0, -1): 20, day.AddDate(0, 0, -9): 99}})
	d := ansi.Strip(digest(now))
	for _, want := range []string{"This week", "1 new person", "1 room active", "60 messages"} {
		if !strings.Contains(d, want) {
			t.Errorf("no %q in %q", want, d)
		}
	}
}

// The header draws the last answers' times beside "up".
func TestHeartbeat(t *testing.T) {
	a := demoApp(t, 160, 36)
	for _, ms := range []int{80, 120, 90} {
		a.Update(healthMsg{a.healthGen, &deploy.Health{Up: true, Took: time.Duration(ms) * time.Millisecond}})
	}
	if b := ansi.Strip(a.healthBadge(false)); !strings.Contains(b, "up ") || !strings.Contains(b, " 90ms") || len(a.beats) != 3 {
		t.Errorf("badge %q", b)
	}
	for range beatsKept + 5 {
		a.Update(healthMsg{a.healthGen, &deploy.Health{Up: true, Took: time.Millisecond}})
	}
	if len(a.beats) != beatsKept {
		t.Errorf("kept %d", len(a.beats))
	}
}

// On the day of its first deploy, a year or more on, Overview wishes the
// server a happy birthday and the header takes the candles' colours;
// December is frosty otherwise.
func TestBirthday(t *testing.T) {
	demoApp(t, 120, 36)
	first := time.Date(2024, 12, 14, 15, 0, 0, 0, time.Local)
	saveCache("cheers", cheerState{Deploys: 3, First: first})
	saveCache("rooms", []deploy.Room{{ID: "!a", Name: "Lobby", Week: 40}, {ID: "!b", Name: "Kitchen", Week: 300}})
	day := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	if c := ansi.Strip(birthdayCard(day)); !strings.Contains(c, "2 years old") || !strings.Contains(c, "Kitchen") || !strings.Contains(c, "14 December 2024") {
		t.Errorf("card: %q", c)
	}
	if birthdayCard(day.AddDate(0, 0, 1)) != "" || birthdayCard(first) != "" {
		t.Error("a card on the wrong day")
	}
	season.key = ""
	if r := seasonRamp(day); r == nil || r[0] != "#FFB86B" {
		t.Errorf("birthday ramp %v", r)
	}
	season.key = ""
	if r := seasonRamp(day.AddDate(0, 0, 1)); r == nil || r[1] != "#E8F4FF" {
		t.Errorf("December ramp %v", r)
	}
	season.key = ""
	if r := seasonRamp(day.AddDate(0, 0, 6)); r == nil || r[0] != "#C81D4E" {
		t.Errorf("Yalda ramp %v", r)
	}
	season.key = ""
	if seasonRamp(day.AddDate(0, 1, 0)) != nil {
		t.Error("a season in January, by day")
	}
	season.key = ""
	if r := seasonRamp(day.AddDate(0, 1, 0).Add(12 * time.Hour)); r == nil || r[0] != "#5B7CFA" {
		t.Errorf("January night %v", r)
	}
}

// Overview's room below the actions shows two weeks of messages and the
// last changes, when there's room and something to show.
func TestLately(t *testing.T) {
	demoApp(t, 120, 36)
	now := time.Now()
	if lately(now, 90, 12) != "" {
		t.Error("something from nothing")
	}
	saveCache("activity", deploy.Activity{Days: map[time.Time]int{now.UTC().Truncate(24 * time.Hour): 50}})
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	b, _ := json.Marshal(deploy.AuditEntry{At: now, Server: config.Active(), What: "blocked room !x"})
	if os.MkdirAll(filepath.Dir(deploy.AuditFile()), 0o700) != nil || os.WriteFile(deploy.AuditFile(), append(b, '\n'), 0o600) != nil {
		t.Fatal("no audit file")
	}
	if l := ansi.Strip(lately(now, 90, 12)); !strings.Contains(l, "Messages, two weeks") || !strings.Contains(l, "blocked room !x") {
		t.Errorf("lately:\n%s", l)
	}
	if lately(now, 90, 4) != "" {
		t.Error("drawn with no room for it")
	}
}

// An empty list draws a little picture over its line, unless the screen
// is too short or --plain.
func TestEmptyState(t *testing.T) {
	line := "✓ Nobody has reported anything."
	if got := ansi.Strip(emptyState(artQuiet, line, 20)); strings.Count(got, "\n") != len(artQuiet)+1 || !strings.HasSuffix(got, line) {
		t.Errorf("drawn:\n%s", got)
	}
	if emptyState(artQuiet, line, 5) != line {
		t.Error("drawn with no room")
	}
}

// While a list is read, faint rows in its shape stand in for it.
func TestSkeleton(t *testing.T) {
	sk := ansi.Strip(skeleton(80, 20))
	if strings.Count(sk, "\n") != 7 || !strings.Contains(sk, "▬▬▬▬") {
		t.Errorf("skeleton:\n%s", sk)
	}
	if skeleton(80, 2) != "" {
		t.Error("drawn with no room")
	}
	a := demoApp(t, 120, 36)
	a.jump(a.index("Reports"))
	rs := a.cur().(*reportsScreen)
	rs.busy, rs.loaded = true, false
	if !strings.Contains(ansi.Strip(a.frame()), "▬▬▬▬") || !rs.animating() {
		t.Error("Reports, loading, shows no placeholder")
	}
}

// A name's badge is its first letters, the same colour every time.
func TestInitials(t *testing.T) {
	a, b := initials("Alice Liddell", "@alice:x"), initials("Alice Liddell", "@alice:x")
	if ansi.Strip(a) != "AL " || a != b {
		t.Errorf("%q %q", a, b)
	}
	if got := ansi.Strip(initials("#lounge", "!r")); got != "LO " {
		t.Errorf("one word: %q", got)
	}
	if got := ansi.Strip(initials("", "!r")); got != "?? " {
		t.Errorf("no name: %q", got)
	}
}

// The header's sky follows the server: sun by day, moon by night, a
// cloud when slow, rain when down.
func TestWeather(t *testing.T) {
	a := demoApp(t, 120, 36)
	noon := time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local)
	a.health = &deploy.Health{Up: true}
	a.beats = []time.Duration{100 * time.Millisecond}
	for _, c := range []struct {
		at   time.Time
		slow bool
		up   bool
		want string
	}{{noon, false, true, "☀"}, {noon.Add(11 * time.Hour), false, true, "☾"}, {noon, true, true, "☁"}, {noon, false, false, "☂"}} {
		a.health.Up = c.up
		a.beats[0] = 100 * time.Millisecond
		if c.slow {
			a.beats[0] = 2 * time.Second
		}
		if got := ansi.Strip(a.weather(c.at)); got != c.want {
			t.Errorf("%v slow %v up %v: %q", c.at, c.slow, c.up, got)
		}
	}
}

// Overview's shelf lights the milestones reached, and isn't there before
// the first.
func TestShelf(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.jump(a.index("Manage"))
	if f := ansi.Strip(a.frame()); strings.Contains(f, "Shelf") {
		t.Fatalf("a shelf with nothing on it:\n%s", f)
	}
	saveCache("cheers", cheerState{Shown: []string{"deploy1", "people100"}})
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "Shelf  2 of 6") || !strings.Contains(f, "◆ first deploy") || strings.Contains(f, "ten deploys") {
		t.Errorf("shelf:\n%s", f)
	}
}

// Wide, Overview shows what's known of the host, people and federation
// beside the actions; narrow, the actions alone.
func TestOverviewGlance(t *testing.T) {
	a := demoApp(t, 200, 50)
	saveCache("status", deploy.ServerStatus{Hostname: "matrix", MemTotal: 8 << 30, MemAvail: 2 << 30, Containers: []deploy.Container{{State: "running"}, {State: "exited"}}, Taken: time.Now()})
	saveCache("userlist", deploy.UserList{Users: []deploy.MatrixUser{{ID: "@a:x", Admin: true}, {ID: "@b:x"}, {ID: "@c:x", Deactivated: true}}, Rooms: 7})
	a.jump(a.index("Manage"))
	f := ansi.Strip(a.frame())
	for _, want := range []string{"Update the server", "machine    matrix", "75% of", "1 of 2 running", "accounts   2 people · 1 admin", "rooms      7"} {
		if !strings.Contains(f, want) {
			t.Errorf("no %q:\n%s", want, f)
		}
	}
	a.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	if f := ansi.Strip(a.frame()); strings.Contains(f, "machine ") {
		t.Errorf("the panel squeezed in narrow:\n%s", f)
	}
}
