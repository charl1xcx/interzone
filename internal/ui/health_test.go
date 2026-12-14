package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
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
