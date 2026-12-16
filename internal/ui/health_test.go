package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// The header greets Nowruz and Yalda, and says the tagline other days.
func TestSeason(t *testing.T) {
	defer func(f func() time.Time) { seasonDay = f }(seasonDay)
	a := demoApp(t, 120, 30)
	for day, want := range map[string]string{"2027-03-21": "nowruz", "2026-12-20": "yalda", "2027-04-02": "sizdah", "2026-12-14": "deployed anywhere"} {
		at, _ := time.Parse("2006-01-02", day)
		seasonDay = func() time.Time { return at }
		if got := ansi.Strip(a.header(120)); !strings.Contains(got, want) {
			t.Errorf("%s: want %q in %q", day, want, got)
		}
	}
}

// ctrl+q steps the bell on, loud, off; loud rings when the server goes
// down or comes back, not while it stays up.
func TestLoudBell(t *testing.T) {
	a := demoApp(t, 120, 30)
	a.health = &deploy.Health{Up: true}
	for _, want := range []string{"loud", "off", "on"} {
		a.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
		if bellName() != want || !strings.Contains(ansi.Strip(a.status), "bell: "+want) {
			t.Fatalf("want %s, bell is %s: %q", want, bellName(), a.status)
		}
		down := a.ringsFor(&deploy.Health{Up: false})
		if down != (want == "loud") || a.ringsFor(&deploy.Health{Up: true}) {
			t.Errorf("%s: rings when down %v", want, down)
		}
	}
}

// Once the Dashboard has read the host, the header shows its vital signs
// and a face; full disks frown, and old readings go.
func TestVitalSigns(t *testing.T) {
	defer func() { vitals.st = nil }()
	a := demoApp(t, 140, 30)
	vitals.server = config.Active()
	vitals.st = &deploy.ServerStatus{Taken: time.Now(), CPUs: 4, CPU: 0.25, Load: [3]float64{1}, MemTotal: 100, MemAvail: 60,
		Disks: []deploy.Disk{{Total: 100, Used: 40}}}
	if h := ansi.Strip(a.header(140)); !strings.Contains(h, "cpu▃") || !strings.Contains(h, "◡‿◡") {
		t.Errorf("header %q", h)
	}
	vitals.st.Disks[0].Used = 95
	if h := ansi.Strip(a.header(140)); !strings.Contains(h, "disk█") || !strings.Contains(h, "×_×") {
		t.Errorf("a full disk: %q", h)
	}
	vitals.st.Taken = time.Now().Add(-time.Hour)
	if h := ansi.Strip(a.header(140)); strings.Contains(h, "cpu") {
		t.Errorf("an hour-old reading shown: %q", h)
	}
}
