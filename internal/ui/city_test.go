package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// openCity is the City on a busier server than the layout tests'.
func openCity(a *App) {
	openDashboard(a)
	st := a.cur().(*dashboardScreen).st
	st.Containers = nil
	for i, c := range []struct {
		name     string
		mem, cpu float64
		health   string
	}{{"matrix-synapse", 14, 34, "healthy"}, {"matrix-postgres", 9, 12, ""}, {"matrix-traefik", 1.2, 3, ""}, {"matrix-authentication-service", 1.8, 1, ""},
		{"matrix-client-element", 0.4, 0.1, "healthy"}, {"matrix-client-cinny", 0.3, 0, ""}, {"matrix-livekit-server", 3, 22, ""}, {"matrix-valkey", 0.6, 0.4, ""},
		{"matrix-static-files", 0.2, 0, ""}, {"matrix-ntfy", 0.8, 0.2, "unhealthy"}, {"matrix-mautrix-telegram", 2, 5, ""}, {"matrix-mautrix-signal", 1.6, 2, ""}} {
		st.Containers = append(st.Containers, deploy.Container{Name: c.name, State: "running", Status: "Up 3 days", Health: c.health,
			CPU: fmt.Sprintf("%.2f%%", c.cpu), MemPerc: c.mem, Mem: fmt.Sprintf("%.0fMiB / 7.8GiB", c.mem*80), Restarts: i / 11})
	}
	vitals.server, vitals.st = config.Active(), st
	a.jump(a.index("City"))
}

// The playbook's containers are removed when they stop: one missing from
// the next reading died, and stays in the City, dark, until it's back.
func TestCityDeaths(t *testing.T) {
	a := demoApp(t, 120, 36)
	openCity(a)
	dash := a.screens[a.index("Dashboard")].(*dashboardScreen)
	read := func(without string) {
		var st deploy.ServerStatus
		b, _ := json.Marshal(dash.st)
		_ = json.Unmarshal(b, &st)
		openCity(a) // all running again
		st.Containers = nil
		for _, c := range dash.st.Containers {
			if c.Name != without {
				st.Containers = append(st.Containers, c)
			}
		}
		old := *dash.st
		st.Taken = time.Now()
		dash.st = &old
		a.Update(statusMsg{server: dash.server, st: &st})
	}
	read("matrix-mautrix-signal")
	if _, ok := dash.gone["matrix-mautrix-signal"]; !ok || skyNow(time.Now()) != skyStorm {
		t.Fatalf("a service died: gone %v, sky %v", dash.gone, skyNow(time.Now()))
	}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "1 dark") || !strings.Contains(f, "mautrix-signal  not running") {
		t.Errorf("the City doesn't show it:\n%s", f)
	}
	if arrived["Dashboard"] {
		t.Error("the City's own reading dotted the Dashboard")
	}
	read("")
	if len(dash.gone) != 0 {
		t.Errorf("back, but still gone: %v", dash.gone)
	}

	// A deploy takes services down on purpose.
	struckAt = time.Time{}
	dash.deploy.running, dash.deploy.started, dash.deploy.opts = true, time.Now(), deploy.Options{Action: deploy.ActionInstall}
	read("matrix-traefik")
	if skyNow(time.Now()) == skyStorm || !dash.building() || len(dash.gone) != 1 {
		t.Errorf("deploying: sky %v, gone %v", skyNow(time.Now()), dash.gone)
	}
	dash.deploy.running = false
	read("matrix-traefik") // removed by the deploy: not missed
	if len(dash.gone) != 0 {
		t.Errorf("after the deploy: gone %v", dash.gone)
	}
}

// ←→ walks past every service and back round, whatever fits the width.
func TestCityWalk(t *testing.T) {
	for _, w := range []int{60, 120, 200} {
		a := demoApp(t, w, 36)
		openCity(a)
		cs, seen := a.cur().(*cityScreen), map[string]bool{}
		for range cs.lots() {
			a.Update(tea.KeyPressMsg{Code: tea.KeyRight})
			a.frame()
			seen[cs.picked] = true
		}
		if len(seen) != len(cs.lots()) {
			t.Errorf("%d wide: walked past %d of %d", w, len(seen), len(cs.lots()))
		}
	}
}

// Rain falls only in a struggling server's frames, changes no text and no
// width, and stops the ticking when it clears.
func TestRain(t *testing.T) {
	a := demoApp(t, 120, 36)
	defer func() { animFrame, healthNow = 0, nil }()
	openDashboard(a)
	a.jump(a.index("Audit"))
	animFrame = 40
	if a.raining() || a.weathered("x"+strings.Repeat(" ", 50)) != "x"+strings.Repeat(" ", 50) {
		t.Fatal("rain from a clear sky")
	}
	dry := a.frame()
	healthNow = &deploy.Health{Err: "timed out"}
	if !a.raining() {
		t.Fatal("the server's down and it's dry")
	}
	drops := 0
	for f := range 20 {
		animFrame = 40 + f
		wet := strings.Split(ansi.Strip(a.frame()), "\n")
		for i, l := range strings.Split(ansi.Strip(dry), "\n") {
			if ansi.StringWidth(wet[i]) != ansi.StringWidth(l) {
				t.Fatalf("line %d changed width:\n%q\n%q", i, l, wet[i])
			}
			drops += strings.Count(wet[i], "╷")
			if i < 3 {
				continue // the header's own weather
			}
			if got := strings.NewReplacer("╷", " ", "│", " ").Replace(wet[i]); got != strings.ReplaceAll(l, "│", " ") {
				t.Fatalf("line %d changed:\n%q\n%q", i, l, got)
			}
		}
	}
	if drops == 0 {
		t.Error("no drops")
	}
	const bar = "\x1b[48;2;1;2;3m                    \x1b[m"
	if got := inBlanks(bar+"ab", func(int) string { return "X" }); got != bar+"ab" {
		t.Errorf("rained on a coloured bar: %q", got)
	}
}

// A high load alone, as from slow disks, or a blip of CPU isn't rain.
func TestRainNeedsBusyCPU(t *testing.T) {
	demoApp(t, 120, 36)
	defer func() { vitals.st = nil }()
	for _, c := range []struct {
		cpu, load float64
		want      sky
	}{{0.3, 4, skyClear}, {1, 0.5, skyClear}, {0.95, 4, skyRain}} {
		vitals.st, vitals.server = &deploy.ServerStatus{Taken: time.Now(), CPUs: 4, CPU: c.cpu, Load: [3]float64{c.load}}, config.Active()
		if got := skyNow(time.Now()); got != c.want {
			t.Errorf("cpu %v, load %v: sky %v, want %v", c.cpu, c.load, got, c.want)
		}
	}
}
