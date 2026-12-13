package ui

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Servers › the fleet ────────────────────────────────────────────
//
// Every server side by side on Servers: whether it answers now, asked
// from here on entering, and its people, disk and failing federations as
// interzone last read them, with how long ago that was.

type fleetMsg struct {
	name string
	h    deploy.Health
}

func (fleetMsg) owner() string { return "Servers" }

// fleetRow is what's known of a server without asking it.
type fleetRow struct {
	people, failing int // -1 when not read yet
	disk            float64
	hasDisk         bool
	asOf            time.Time
}

func fleetOf(server string) fleetRow {
	r := fleetRow{people: -1, failing: -1}
	note := func(t time.Time) {
		if r.asOf.IsZero() || t.Before(r.asOf) {
			r.asOf = t // the oldest of what's shown
		}
	}
	if l, t, ok := loadCacheOf[deploy.UserList](server, "userlist"); ok {
		r.people = 0
		for _, u := range l.Users {
			if u.Person() && !u.Deactivated {
				r.people++
			}
		}
		note(t)
	}
	if st, t, ok := loadCacheOf[deploy.ServerStatus](server, "status"); ok {
		best := ""
		for _, d := range st.Disks { // the one /matrix is on
			if strings.HasPrefix("/matrix", d.Mount) && len(d.Mount) > len(best) && d.Total > 0 {
				best, r.disk, r.hasDisk = d.Mount, float64(d.Used)/float64(d.Total), true
			}
		}
		note(t)
	}
	if f, t, ok := loadCacheOf[deploy.Federation](server, "federation"); ok {
		r.failing = 0
		for _, s := range f.Servers {
			if !s.Failing.IsZero() {
				r.failing++
			}
		}
		note(t)
	}
	return r
}

// checkFleet asks every server whether it answers, all at once.
func checkFleet(list []config.Profile) tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range list {
		c, err := config.LoadFile(config.ProfilePath(p.Name))
		if err != nil || c.Domain == "" {
			continue
		}
		host := c.ClientHost()
		if u, err := url.Parse(c.APIBase); err == nil && u.Host != "" {
			host = u.Host
		}
		name := p.Name
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return fleetMsg{name, deploy.CheckHealth(ctx, host)}
		})
	}
	return tea.Batch(cmds...)
}

// fleetCells are a server's health, people, disk, failing federations and
// age of the figures.
func (s *serversScreen) fleetCells(p config.Profile) []string {
	h, asked := s.health[p.Name]
	health := sFaint.Render("…")
	switch {
	case !asked && p.Domain == "":
		health = sFaint.Render("–")
	case asked && h.Up:
		health = sGood.Render("● up")
	case asked:
		health = sBad.Render("● " + truncate(h.Err, 20))
	}
	r, ok := s.fleet[p.Name]
	if !ok { // not read: entered before the list was
		r = fleetRow{people: -1, failing: -1}
	}
	num := func(n int) string {
		if n < 0 {
			return sFaint.Render("–")
		}
		return sTitle.Render(fmt.Sprint(n))
	}
	disk := sFaint.Render("–")
	if r.hasDisk {
		disk = barOf(r.disk, 6) + " " + sMuted.Render(fmt.Sprintf("%.0f%%", r.disk*100))
		if r.disk >= 0.9 {
			disk = barOf(r.disk, 6) + " " + sBad.Render(fmt.Sprintf("%.0f%%", r.disk*100))
		}
	}
	failing := num(r.failing)
	if r.failing > 0 {
		failing = sBad.Render(fmt.Sprint(r.failing))
	}
	asOf := sFaint.Render("–")
	if !r.asOf.IsZero() {
		asOf = sFaint.Render(ago(r.asOf))
	}
	return []string{health, num(r.people), disk, failing, asOf}
}
