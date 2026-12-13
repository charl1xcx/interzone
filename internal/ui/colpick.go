package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ── Column picker ──────────────────────────────────────────────────
//
// C on a list (Users, Rooms, Federations, Live map, Media) shows every
// column it can have, to show or hide each; kept per screen and server.

// colScreen is a screen whose list has columns to pick: all of them,
// the first its rows' name.
type colScreen interface{ allCols() []col }

func (a *App) colsKey(m tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	cs, ok := a.cur().(colScreen)
	if !ok {
		a.colsOpen = false
		return a, nil
	}
	n := len(cs.allCols()) - 1 // the name isn't offered
	switch m.String() {
	case "esc", "C", "q":
		a.colsOpen = false
	case "up", "k":
		a.colsCur = (a.colsCur + n - 1) % n
	case "down", "j":
		a.colsCur = (a.colsCur + 1) % n
	case "space", " ", "enter":
		a.toggleCol(cs, a.colsCur)
	}
	return a, nil
}

// toggleCol shows column i+1 of the screen's list if hidden, else hides it.
func (a *App) toggleCol(cs colScreen, i int) {
	c := cs.allCols()[i+1]
	saveViewPrefs(map[string]int{"col:" + a.cur().name() + ":" + c.title: map[bool]int{true: 2, false: 1}[colShown(a.cur().name(), c)]})
}

func (a *App) colsView(w, h int) string {
	cs := a.cur().(colScreen)
	lines := []string{sTitle.Render("Columns on "+a.cur().name()) + sMuted.Render("  space shows or hides · esc closes"), ""}
	for i, c := range cs.allCols()[1:] {
		box, name := sFaint.Render("[ ]"), sMuted.Render(c.title)
		if colShown(a.cur().name(), c) {
			box, name = sGood.Render("[✓]"), sTitle.Render(c.title)
		}
		line := "  " + box + " " + name
		if i == a.colsCur {
			line = sAccent.Render("▸ ") + box + " " + name
		}
		lines = append(lines, markRow("colpick:"+fmt.Sprint(i), line, w))
	}
	lines = append(lines, "", sFaint.Render(truncate("Columns that don't fit the width are left out, from the right.", w)))
	return strings.Join(lines[:min(len(lines), max(1, h))], "\n")
}
