package ui

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// TestDemoRun runs a screen on the layout tests' sample data, live in the
// terminal, for scripts/screenshots' tapes to record. It runs only when
// INTERZONE_DEMO names what to show. None of the commands the screens ask
// for ever run, so nothing reaches a server or docker: the app only gets
// its keys and its animation's frames.
func TestDemoRun(t *testing.T) {
	name := os.Getenv("INTERZONE_DEMO")
	if name == "" {
		t.Skip("INTERZONE_DEMO is not set")
	}
	var m tea.Model
	if name == "title" {
		m = &titleRun{}
	} else {
		a := demoApp(t, 120, 36)
		home := t.TempDir() // a home of its own, shown as ~
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", home+"/.config")
		a.cfg.Target = config.Target{Mode: "ssh", Host: "192.0.2.1", User: "demo"}
		d := &demoRun{a: a}
		switch name {
		case "boot":
			a.bootAt = time.Now()
			d.restart = func(a *App) { a.bootAt = time.Now(); a.screens[0].(*welcomeScreen).opened = false }
		case "dashboard":
			openDashboard(a)
			for i := range 40 {
				notePulse(&deploy.Health{Up: i != 23, Took: time.Duration(60+i*7%90) * time.Millisecond})
			}
			d.every = func(a *App) {
				if animFrame%12 == 0 {
					notePulse(&deploy.Health{Up: true, Took: time.Duration(60+animFrame%80) * time.Millisecond})
				}
			}
		case "city":
			openCity(a)
			n := 0
			d.every = func(a *App) { // a service dies, then comes back
				dash := a.screens[a.index("Dashboard")].(*dashboardScreen)
				switch n++; n {
				case 150:
					c := dash.st.Containers[1]
					dash.gone = map[string]deploy.Container{c.Name: c}
					dash.st.Containers[1].State, dash.st.Containers[1].Status, struckAt = "exited", "Exited (137)", time.Now()
				case 300:
					dash.st.Containers[1].State, dash.st.Containers[1].Status, dash.gone, struckAt = "running", "Up 4 seconds", nil, time.Time{}
				}
			}
		case "federations":
			openFederations(a)
		case "spaces":
			openSpaces(a)
			ss := a.cur().(*roomsScreen)
			ss.all, ss.shape = demoRooms(true), slices.Index(roomViews, "constellation")
			ss.sortRooms("")
		case "rooms":
			openRooms(a)
			rs := a.cur().(*roomsScreen)
			rs.all = append(rs.all, demoRooms(false)...)
			rs.sortRooms("")
		case "deploy":
			fakeDeploy(a, false)
			a.cur().(*deployScreen).shown = true // on it, so no drawer pointing to it
		case "swarm":
			openSwarm(a)
		default:
			t.Fatalf("no demo %q", name)
		}
		m = d
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		t.Fatal(err)
	}
}

// demoSlow is INTERZONE_DEMO_SLOW: the demo runs that many times slower,
// for a tape to record busy screens frame by frame and play them back
// that much faster (vhs's PlaybackSpeed).
var demoSlow = func() int {
	n, _ := strconv.Atoi(os.Getenv("INTERZONE_DEMO_SLOW"))
	return max(1, n)
}()

// demoRooms is a busier server's rooms than the layout tests': some in
// spaces (with the spaces, if spaces), the rest loose.
func demoRooms(spaces bool) []deploy.Room {
	words := []string{"Lounge", "Dev", "Music", "Books", "Films", "Games", "Help", "News", "Photos", "Random", "Art", "Code",
		"Linux", "Cooking", "Travel", "Poetry", "Memes", "Science", "Bikes", "Garden", "Chess", "Jobs", "Jazz", "Anime"}
	places := []string{"Tehran", "Shiraz", "Tabriz", "Rasht", "Berlin", "Lisbon", "Kyoto", "Oslo"}
	var rooms []deploy.Room
	var kids [6][]string
	for i := range 64 {
		r := noeRand(i, 77)
		name := words[i%len(words)]
		if i >= len(words) {
			name = places[i%len(places)] + " " + strings.ToLower(name)
		}
		members := 2 + int(r%400)
		if r%7 == 0 {
			members *= 12
		}
		room := deploy.Room{ID: fmt.Sprintf("!r%02d:example.org", i), Name: name, Members: members, Local: 1 + members/3,
			Events: int(r / 13 % 9000), Public: r%3 != 0, Federated: r%4 != 0, Week: int(r / 31 % 600), LastWeek: int(r / 37 % 600),
			DataBytes: int64(r/41%900+4) << 20, MediaCount: int(r / 43 % 300), MediaBytes: int64(r/47%60) << 20,
			Created: time.Now().AddDate(0, -int(r/53%60), 0), Active: time.Now().Add(-time.Duration(r/59%2000) * time.Hour)}
		if r%5 == 0 {
			room.Week = 0
		}
		if i < 36 {
			kids[i%6] = append(kids[i%6], room.ID)
		}
		rooms = append(rooms, room)
	}
	if spaces {
		for k, name := range []string{"Iranian Linux", "Readers", "Musicians", "Gamers", "Travellers", "Artists"} {
			rooms = append(rooms, deploy.Room{ID: fmt.Sprintf("!s%d:example.org", k), Name: name, Type: "m.space", Members: 40 + k*90,
				Local: 30 + k*40, Public: true, Federated: true, Children: kids[k], MediaCount: -1, DataBytes: 2 << 20})
		}
	}
	return rooms
}

func demoTick() tea.Cmd {
	return tea.Tick(animEvery*time.Duration(demoSlow), func(time.Time) tea.Msg { return animTickMsg{} })
}

type demoRun struct {
	a       *App
	every   func(*App)
	restart func(*App)
}

func (d *demoRun) Init() tea.Cmd { return demoTick() }

func (d *demoRun) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := m.(tea.KeyPressMsg); ok && k.String() == "ctrl+c" {
		return d, tea.Quit
	}
	if k, ok := m.(tea.KeyPressMsg); ok && k.String() == "ctrl+r" { // the tape's start, once the window's up
		animFrame = 0
		if d.restart != nil {
			d.restart(d.a)
		}
		return d, nil
	}
	d.a.Update(m) // its commands are dropped: they would read the server
	if _, ok := m.(animTickMsg); ok {
		if !d.a.bootAt.IsZero() { // the boot runs on the clock: held back as slow
			d.a.bootAt = d.a.bootAt.Add(animEvery * time.Duration(demoSlow-1))
		}
		if d.every != nil {
			d.every(d.a)
		}
		return d, demoTick()
	}
	return d, nil
}

func (d *demoRun) View() tea.View { return d.a.View() }

// titleRun is Welcome's title alone, the window's width.
type titleRun struct{ w, h int }

func (r *titleRun) Init() tea.Cmd { return demoTick() }

func (r *titleRun) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	switch m := m.(type) {
	case tea.WindowSizeMsg:
		r.w, r.h = m.Width, m.Height
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+c":
			return r, tea.Quit
		case "ctrl+r":
			animFrame = 0
		}
	case animTickMsg:
		animFrame++
		return r, demoTick()
	}
	return r, nil
}

func (r *titleRun) View() tea.View {
	if r.w == 0 {
		return tea.NewView("")
	}
	lines := noeView(noeAt(animFrame), r.w, max(3, r.h-3))
	lines = append(lines, "", centreIn(sMuted.Render("Your own Matrix server, deployed anywhere."), r.w))
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}
