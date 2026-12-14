package ui

import (
	"fmt"
	"strings"
	"time"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/logx"
)

// ── The week, in a line ────────────────────────────────────────────
//
// Under Overview's card, the last seven days from what interzone already
// has: new people (Users), rooms active (Rooms), messages a day (Trends),
// changes made and runs that failed. Nothing is read from the server for it.

const week = 7 * 24 * time.Hour

// digest is the line, "" with nothing known.
func digest(now time.Time) string {
	var parts []string
	if l, _, ok := loadCache[deploy.UserList]("userlist"); ok {
		n := 0
		for _, u := range l.Users {
			if u.Person() && !u.Bot && now.Sub(u.Created) < week {
				n++
			}
		}
		parts = append(parts, sTitle.Render(fmt.Sprint(n))+sMuted.Render(" "+noun(n, "new person", "new people")))
	}
	if rs, _, ok := loadCache[[]deploy.Room]("rooms"); ok {
		n := 0
		for _, r := range rs {
			if !r.Active.IsZero() && now.Sub(r.Active) < week {
				n++
			}
		}
		parts = append(parts, sTitle.Render(fmt.Sprint(n))+sMuted.Render(" "+noun(n, "room", "rooms")+" active"))
	}
	if act, _, ok := loadCache[deploy.Activity]("activity"); ok {
		day := now.UTC().Truncate(24 * time.Hour) // the days are keyed by UTC midnight
		vals, top, sum := make([]float64, 7), 0, 0
		for i := range 7 {
			n := act.Days[day.AddDate(0, 0, i-6)]
			vals[i], top, sum = float64(n), max(top, n), sum+n
		}
		if top > 0 {
			for i := range vals {
				vals[i] /= float64(top)
			}
			parts = append(parts, sAccent.Render(sparkline(vals, 7))+sMuted.Render(fmt.Sprintf(" %d messages", sum)))
		}
	}
	if es, _ := deploy.ReadAudit(config.Active()); len(es) > 0 {
		n := 0
		for _, e := range es {
			if now.Sub(e.At) >= week {
				break
			}
			n++
		}
		parts = append(parts, sTitle.Render(fmt.Sprint(n))+sMuted.Render(" "+noun(n, "change", "changes")))
	}
	if n := failedRuns(now.Add(-week)); n > 0 {
		parts = append(parts, sBad.Render(plural(n, "run")+" failed"))
	}
	if len(parts) == 0 {
		return ""
	}
	return sSection.Render("This week") + sFaint.Render("  ") + strings.Join(parts, sFaint.Render(" · "))
}

// failedRuns counts the active server's runs that failed since.
func failedRuns(since time.Time) int {
	n := 0
	for _, e := range logx.Read(5000) {
		if e.At.Before(since) {
			break
		}
		if e.Server == config.Active() && e.Msg == "run failed" {
			n++
		}
	}
	return n
}

// lately fills Overview's room below the actions: two weeks of messages
// (from Trends) beside the last changes made (the audit log). "" with
// neither, or under h lines to put it in.
func lately(now time.Time, w, h int) string {
	if h < 7 || w < 60 {
		return ""
	}
	half := (w - 2) / 2
	var left, right []string
	if act, _, ok := loadCache[deploy.Activity]("activity"); ok {
		day := now.UTC().Truncate(24 * time.Hour)
		vals := make([]float64, 14)
		for i := range vals {
			vals[i] = float64(act.Days[day.AddDate(0, 0, i-13)])
		}
		if sum(vals) > 0 {
			left = lineChart("Messages, two weeks", vals, half, min(6, h-1), cPurple)
		}
	}
	if es, _ := deploy.ReadAudit(config.Active()); len(es) > 0 {
		right = append(right, sSub.Render("Last changes"))
		for _, e := range es[:min(len(es), min(6, h-1)-1)] {
			mark := sGood.Render("✓ ")
			if e.Err != "" {
				mark = sBad.Render("✗ ")
			}
			right = append(right, mark+sFaint.Render(fmt.Sprintf("%-5s", strings.TrimSuffix(ago(e.At), " ago")))+truncate(e.What, max(8, half-8)))
		}
	}
	switch {
	case left == nil && right == nil:
		return ""
	case left == nil:
		left, right = right, nil
	}
	return rule("Lately", w) + "\n" + strings.Join(beside(left, right, half), "\n")
}
