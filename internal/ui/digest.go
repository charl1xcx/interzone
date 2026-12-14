package ui

import (
	"cmp"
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

// glance is Overview's side panel when it's wide: the host, the people,
// the federation and the backups, from what interzone last read, so
// opening Overview asks the server nothing.
func glance(cfg *config.Config, w int) []string {
	var out []string
	row := func(k, v string) { out = append(out, sMuted.Render(fmt.Sprintf("%-11s", k))+truncateANSI(v, w-11)) }
	head := func(t string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, rule(t, w))
	}
	if st, _, ok := loadCache[deploy.ServerStatus]("status"); ok && !st.Taken.IsZero() {
		head("Host")
		row("machine", sTitle.Render(cmp.Or(st.Hostname, "?"))+sFaint.Render(" · "+st.OS))
		row("up", fmt.Sprintf("%d days", int(st.Uptime.Hours()/24))+sFaint.Render(fmt.Sprintf(" · load %.2f on %d cpus", st.Load[0], st.CPUs)))
		if st.MemTotal > 0 {
			f := 1 - float64(st.MemAvail)/float64(st.MemTotal)
			row("memory", meter(f, 16)+sFaint.Render(fmt.Sprintf(" %3.0f%% of %s", 100*f, humanBytes(st.MemTotal))))
		}
		for _, d := range st.Disks[:min(len(st.Disks), 2)] {
			if d.Total > 0 {
				f := float64(d.Used) / float64(d.Total)
				row("disk "+d.Mount, meter(f, 16)+sFaint.Render(fmt.Sprintf(" %3.0f%%, %s free", 100*f, humanBytes(d.Avail))))
			}
		}
		running := 0
		for _, c := range st.Containers {
			if c.State == "running" {
				running++
			}
		}
		if n := len(st.Containers); n > 0 {
			v := sGood.Render(fmt.Sprintf("%d of %d running", running, n))
			if running < n {
				v = sWarn.Render(fmt.Sprintf("%d of %d running", running, n))
			}
			row("services", v)
		}
		var soon *deploy.Cert
		for i, c := range st.Certs {
			if !c.NotAfter.IsZero() && (soon == nil || c.NotAfter.Before(soon.NotAfter)) {
				soon = &st.Certs[i]
			}
		}
		if soon != nil {
			days := int(time.Until(soon.NotAfter).Hours() / 24)
			v := sGood.Render(fmt.Sprintf("good %d more days", days))
			if days < 14 {
				v = sWarn.Render(fmt.Sprintf("%d days left", days))
			}
			row("certs", v+sFaint.Render(" · "+soon.Host))
		}
		out = append(out, sFaint.Render("read "+ago(st.Taken)))
	} else {
		head("Host")
		out = append(out, sFaint.Render("The server dashboard (d) reads it."))
	}
	if ul, _, ok := loadCache[deploy.UserList]("userlist"); ok {
		head("People")
		people, bots, admins := 0, 0, 0
		for _, u := range ul.Users {
			switch {
			case u.Bot:
				bots++
			case u.Person() && !u.Deactivated:
				people++
				if u.Admin {
					admins++
				}
			}
		}
		row("accounts", sTitle.Render(fmt.Sprint(people))+sFaint.Render(" people · "+plural(admins, "admin")+" · "+plural(bots, "bot")))
		if ul.Rooms >= 0 {
			row("rooms", sTitle.Render(fmt.Sprint(ul.Rooms)))
		}
	}
	if fed, _, ok := loadCache[deploy.Federation]("federation"); ok && len(fed.Servers) > 0 {
		head("Federation")
		failing := 0
		for _, s := range fed.Servers {
			if !s.Failing.IsZero() {
				failing++
			}
		}
		v := sTitle.Render(fmt.Sprint(len(fed.Servers))) + sFaint.Render(" servers")
		if failing > 0 {
			v += sBad.Render(fmt.Sprintf(" · %d failing", failing))
		}
		row("talks to", v)
	}
	if cfg != nil {
		if bs := deploy.ListBackups(cfg.Domain); len(bs) > 0 {
			head("Backups")
			last := bs[0]
			for _, b := range bs {
				if b.Time.After(last.Time) {
					last = b
				}
			}
			row("latest", ago(last.Time)+sFaint.Render(fmt.Sprintf(" · %s · %d kept", humanBytes(last.Size), len(bs))))
		}
	}
	return out
}
