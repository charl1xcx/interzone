package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// Trends' ridges: a ridge for each of the busiest rooms, named (by its
// id when it has no name) with its two weeks' messages; none without.
func TestRidges(t *testing.T) {
	demoApp(t, 120, 40)
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	today := now.Truncate(24 * time.Hour)
	rooms := []deploy.RoomDays{
		{ID: "!a:x", Name: "Lobby", Days: map[time.Time]int{today: 30, today.AddDate(0, 0, -3): 12, today.AddDate(0, 0, -20): 99}},
		{ID: "!b:x", Days: map[time.Time]int{today.AddDate(0, 0, -13): 4}},
	}
	if ridges(nil, 120, now) != nil {
		t.Error("ridges with no rooms")
	}
	lines := ridges(rooms, 120, now)
	if len(lines) != len(rooms)*ridgeRows+3 {
		t.Fatalf("%d lines", len(lines))
	}
	got := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"Lobby", "42", "!b:x", "14 days ago", "today"} { // the day 20 back isn't counted
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 120 {
			t.Errorf("a line %d wide", ansi.StringWidth(l))
		}
	}
}
