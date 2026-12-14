package ui

import (
	"fmt"
	"net/url"
	"regexp"

	tea "charm.land/bubbletea/v2"
)

// ── Paste to jump ──────────────────────────────────────────────────
//
// Pasted where nothing's typed: a person's or a room's ID, an alias or a
// matrix.to link opens them, in Users or Rooms; on Users, a list of
// people marks them all for X and the other bulk keys.

var pastedID = regexp.MustCompile(`[@!#][^\s:/"'<>]+:[A-Za-z0-9.\-]+(:\d+)?`)

// pastedIDs are the Matrix IDs in s, matrix.to links read too.
func pastedIDs(s string) []string {
	if u, err := url.QueryUnescape(s); err == nil {
		s = u // matrix.to/#/%40alice%3Aexample.org
	}
	return pastedID.FindAllString(s, -1)
}

// pasted takes a paste nothing was being typed into.
func (a *App) pasted(text string) tea.Cmd {
	ids := pastedIDs(text)
	if len(ids) == 0 {
		return nil
	}
	if us, ok := a.cur().(*usersScreen); ok && len(ids) > 1 {
		if us.list == nil {
			a.status = sMuted.Render("Users hasn't loaded its list yet")
			return nil
		}
		known := map[string]bool{}
		for _, u := range us.list.Users {
			known[u.ID] = true
		}
		if us.picked == nil {
			us.picked = map[string]bool{}
		}
		n := 0
		for _, id := range ids {
			if known[id] {
				us.picked[id], n = true, n+1
			}
		}
		a.status = sGood.Render(fmt.Sprintf("✓ %d of the %d pasted marked", n, len(ids)))
		if n < len(ids) {
			a.status += sMuted.Render(fmt.Sprintf(" · %d aren't on this server", len(ids)-n))
		}
		return nil
	}
	switch id := ids[0]; id[0] {
	case '@':
		return a.showPerson(id)
	default:
		return a.showRoom(id)
	}
}
