package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/logx"
)

// ── Since you were last here ───────────────────────────────────────
//
// Overview opens with a card: what happened since this server was last
// looked at (new people and reports, failed runs and changes) and what
// needs a look now (the server down, its certificate, the disk, rooms
// needing care, a burst of sign-ups). Z snoozes a problem.

// healthNow is the header's last check, for the card.
var healthNow *deploy.Health

type problem struct {
	kind, state, text string
}

type sinceState struct {
	server  string
	prev    time.Time // when it was last looked at; zero the first time
	news    []string
	fresh   []string // from the server, once it answers
	disk    time.Time
	rooms   []string // needing care, by ID
	raid    int      // accounts made in the last day, when that's a burst
	picking bool     // Z's list is open
	sel     int
	week    string // the week, in a line (digest.go)
}

type sinceMsg struct {
	server  string
	users   *deploy.UserList
	reports []deploy.Report
	token   string
}

func (sinceMsg) owner() string { return "Manage" }

// open works the card out, once a run for each server: the last visit
// becomes this one.
func (st *sinceState) open(c *config.Config) tea.Cmd {
	if st.server == config.Active() {
		return nil
	}
	*st = sinceState{server: config.Active()}
	st.prev, _, _ = loadCache[time.Time]("lastseen")
	saveCache("lastseen", time.Now())
	st.news = logNews(st.prev)
	st.week = digest(time.Now())
	if s, _, ok := loadCache[deploy.ServerStatus]("status"); ok {
		st.disk = s.DiskFull()
	}
	if rs, _, ok := loadCache[[]deploy.Room]("rooms"); ok {
		for _, r := range rs {
			if len(r.Problems(time.Now())) > 0 {
				st.rooms = append(st.rooms, r.ID)
			}
		}
	}
	if st.prev.IsZero() || c.Homeserver != "synapse" || c.AdminUser == "" && c.AdminToken == "" {
		return nil
	}
	cfg, srv := *c.Clone(), st.server
	login := deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken, Via: c.AdminVia["Users"]}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		users, _ := deploy.ListUsers(ctx, &cfg, &login)
		reports, _ := deploy.ListReports(ctx, &cfg, &login)
		return sinceMsg{srv, users, reports, login.Token}
	}
}

// logNews is what went wrong since then, from interzone's log.
func logNews(prev time.Time) []string {
	if prev.IsZero() {
		return nil
	}
	runs, changes := 0, 0
	for _, e := range logx.Read(5000) {
		if e.At.Before(prev) {
			break
		}
		if e.Server != config.Active() {
			continue
		}
		switch e.Msg {
		case "run failed":
			runs++
		case "change failed":
			changes++
		}
	}
	var out []string
	if runs > 0 {
		out = append(out, sBad.Render(plural(runs, "run")+" failed"))
	}
	if changes > 0 {
		out = append(out, sBad.Render(plural(changes, "change")+" failed"))
	}
	return out
}

// take reads the server's answer: who and what's new, and a burst.
func (st *sinceState) take(m sinceMsg, c *config.Config) {
	if m.server != st.server {
		return
	}
	if m.token != "" && c.AdminToken != m.token {
		c.AdminToken = m.token
		_ = c.Save()
	}
	st.fresh = nil
	defer func() { st.week = digest(time.Now()) }() // with the new people
	if m.users != nil {
		saveCache("userlist", *m.users) // Users opens with it
		var names []string
		day, month := 0, 0
		for _, u := range m.users.Users {
			if !u.Person() || u.Bot {
				continue
			}
			if u.Created.After(st.prev) {
				names = append(names, u.ID)
			}
			switch age := time.Since(u.Created); {
			case age < 24*time.Hour:
				day++
			case age < 31*24*time.Hour:
				month++
			}
		}
		if len(names) > 0 {
			st.fresh = append(st.fresh, sTitle.Render(fmt.Sprintf("%d %s", len(names), noun(len(names), "new person", "new people")))+sMuted.Render(" · "+strings.Join(names[:min(3, len(names))], ", ")+map[bool]string{true: "…"}[len(names) > 3]))
		}
		if day >= 10 && float64(day) > 3*float64(month)/30 { // ten or more, and three times the usual day's
			st.raid = day
		}
	}
	n := 0
	for _, r := range m.reports {
		if r.At.After(st.prev) {
			n++
		}
	}
	if n > 0 {
		st.fresh = append(st.fresh, sWarn.Render(plural(n, "new report"))+sMuted.Render(" · ! shows them"))
	}
}

// problems are what needs a look now, snoozed or not.
func (st *sinceState) problems() []problem {
	var out []problem
	if h := healthNow; h != nil && !h.Up {
		out = append(out, problem{"down", h.Err, "The server isn't answering: " + h.Err})
	} else if h != nil && h.CertLeft != 0 && h.CertLeft < 21*24*time.Hour {
		text := fmt.Sprintf("The certificate expires in %d days", int(h.CertLeft.Hours()/24))
		if h.CertLeft < 0 {
			text = "The certificate has expired"
		}
		out = append(out, problem{"cert", certState(h.CertLeft), text})
	}
	if !st.disk.IsZero() && time.Until(st.disk) < 30*24*time.Hour {
		out = append(out, problem{"disk", "filling", fmt.Sprintf("The disk fills in about %d days, as it grows", max(1, int(time.Until(st.disk).Hours()/24)))})
	}
	if len(st.rooms) > 0 {
		out = append(out, problem{"rooms", strings.Join(st.rooms, ","), plural(len(st.rooms), "room") + " need care · R shows them"})
	}
	if st.raid > 0 {
		out = append(out, problem{"raid", time.Now().Format("2006-01-02"), fmt.Sprintf("A burst of sign-ups: %d accounts in a day · Users' \"new in a day\" filter, then X", st.raid)})
	}
	return out
}

// card is the card, "" with nothing to tell.
func (st *sinceState) card(w int) string {
	ps := st.problems()
	if st.picking {
		return st.pickView(ps, w)
	}
	var lines []string
	quiet := 0
	for _, p := range ps {
		if snoozed(p.kind, p.state) {
			quiet++
			continue
		}
		lines = append(lines, sWarn.Render("! ")+p.text)
	}
	lines = append(lines, st.fresh...)
	lines = append(lines, st.news...)
	if len(lines) == 0 {
		if st.prev.IsZero() {
			return ""
		}
		calm := ", all healthy."
		if quiet > 0 {
			calm = "; " + plural(quiet, "snoozed") + "."
		}
		return sMuted.Render(greeting(time.Now()) + " Nothing new since " + ago(st.prev) + calm)
	}
	title := "Needs a look"
	if !st.prev.IsZero() {
		title = greeting(time.Now()) + " Since you were last here, " + ago(st.prev)
	}
	foot := []string{}
	if len(ps) > 0 {
		foot = append(foot, keyChip("Z")+sMuted.Render(" snooze a problem"))
	}
	if quiet > 0 {
		foot = append(foot, sFaint.Render(plural(quiet, "snoozed")))
	}
	if len(foot) > 0 {
		lines = append(lines, strings.Join(foot, sFaint.Render(" · ")))
	}
	return card(title, lines, min(w, maxFormWidth), 0, cAmber)
}

// greeting is a hello for the time of day.
func greeting(t time.Time) string {
	switch h := t.Hour(); {
	case h < 5:
		return "Up late."
	case h < 12:
		return "Morning."
	case h < 18:
		return "Afternoon."
	}
	return "Evening."
}

// snoozeFor are Z's lengths, by key.
var snoozeFor = map[string]time.Duration{"1": time.Hour, "2": 24 * time.Hour, "3": 0, "0": -1}

func (st *sinceState) pickView(ps []problem, w int) string {
	lines := []string{}
	for i, p := range ps {
		mark := "  "
		if i == st.sel {
			mark = sAccent.Render("› ")
		}
		state := ""
		if s, ok := snoozes()[p.kind]; ok && snoozed(p.kind, p.state) {
			state = sFaint.Render("  snoozed " + map[bool]string{true: "until it changes", false: "until " + s.Until.Local().Format("Mon 15:04")}[s.Until.IsZero()])
		}
		lines = append(lines, mark+p.text+state)
	}
	lines = append(lines, "", keyChip("1")+sMuted.Render(" an hour  ")+keyChip("2")+sMuted.Render(" a day  ")+keyChip("3")+sMuted.Render(" until it changes  ")+
		keyChip("0")+sMuted.Render(" wake it  ")+keyChip("esc")+sMuted.Render(" done"))
	return card("Snooze a problem", lines, min(w, maxFormWidth), 0, cAmber)
}

// key takes Z and the picker's keys; used says it was taken.
func (st *sinceState) key(k string) bool {
	ps := st.problems()
	if !st.picking {
		if k == "Z" && len(ps) > 0 {
			st.picking, st.sel = true, 0
			return true
		}
		return false
	}
	switch k {
	case "up", "k":
		st.sel = max(0, st.sel-1)
	case "down", "j":
		st.sel = min(len(ps)-1, st.sel+1)
	case "esc", "Z", "q":
		st.picking = false
	default:
		d, ok := snoozeFor[k]
		if ok && st.sel < len(ps) {
			setSnooze(ps[st.sel].kind, ps[st.sel].state, d)
		}
	}
	if len(ps) == 0 {
		st.picking = false
	}
	return true
}

// pickKeys are the picker's, for the footer.
func (st *sinceState) pickKeys() [][2]string {
	return [][2]string{{"↑↓", "choose"}, {"1", "an hour"}, {"2", "a day"}, {"3", "until it changes"}, {"0", "wake it"}, {"esc", "cancel"}}
}
