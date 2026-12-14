package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Trends › when it's busy ────────────────────────────────────────
//
// The last week's requests as a punchcard: a row a weekday, a column an
// hour of this computer's clock, darker the busier.

type punchMsg struct {
	server string
	hours  map[time.Time]int
	err    error
}

func (punchMsg) owner() string { return "Trends" }

func readPunch(c *config.Config, server string) tea.Cmd {
	t := c.Target
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		h, err := deploy.ReadPunchcard(ctx, t)
		return punchMsg{server, h, err}
	}
}

// punchcard draws hours' counts, a weekday a row from Monday.
func punchcard(hours map[time.Time]int) string {
	var grid [7][24]int
	most, total := 0, 0
	var first time.Time
	for at, n := range hours {
		at = at.Local()
		d := (int(at.Weekday()) + 6) % 7 // Monday first
		grid[d][at.Hour()] += n
		most, total = max(most, grid[d][at.Hour()]), total+n
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	if total == 0 {
		return sMuted.Render("No requests in the server's logs this week.")
	}
	lines := []string{"     " + sFaint.Render(fmt.Sprintf("%-12s%-12s%-12s%-12s", "0", "6", "12", "18"))}
	busy := [3]int{}
	for d, day := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		var b strings.Builder
		for h, n := range grid[d] {
			switch {
			case n == 0:
				b.WriteString(sFaint.Render("· "))
			default:
				b.WriteString(lipgloss.NewStyle().Foreground(shade(0.15 + 0.85*float64(n)/float64(most))).Render("■ "))
			}
			if n > grid[busy[0]][busy[1]] {
				busy = [3]int{d, h, n}
			}
		}
		lines = append(lines, sMuted.Render(day)+"  "+b.String())
	}
	day := []string{"Mondays", "Tuesdays", "Wednesdays", "Thursdays", "Fridays", "Saturdays", "Sundays"}[busy[0]]
	lines = append(lines, "", sMuted.Render(fmt.Sprintf("%d requests since %s; the busiest hour is %s at %02d:00 (%d).",
		total, first.Format("Mon 15:00"), day, busy[1], busy[2])), sMuted.Render(quietest(hours)))
	return strings.Join(lines, "\n")
}

// quietest names the hour of the day with the fewest requests over the
// week, the best for downtime; "" without any.
func quietest(hours map[time.Time]int) string {
	q, share := quietHour(hours)
	if q < 0 {
		return ""
	}
	return fmt.Sprintf("The quietest hour is %02d:00, with %.0f%% of the week's requests.", q, 100*share)
}

// quietHour is the hour with the fewest requests, and its share; -1 with none.
func quietHour(hours map[time.Time]int) (int, float64) {
	var by [24]int
	total := 0
	for at, n := range hours {
		by[at.Local().Hour()] += n
		total += n
	}
	if total == 0 {
		return -1, 0
	}
	q := 0
	for h, n := range by {
		if n < by[q] {
			q = h
		}
	}
	return q, float64(by[q]) / float64(total)
}

// quietAt is when the next quiet hour starts: Trends' quietest, else 04:00.
func quietAt(now time.Time) time.Time {
	h := 4
	if hours, _, ok := loadCache[map[time.Time]int]("punch"); ok {
		if q, _ := quietHour(hours); q >= 0 {
			h = q
		}
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), h, 0, 0, 0, now.Location())
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at
}
