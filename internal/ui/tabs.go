package ui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Tabs ───────────────────────────────────────────────────────────
//
// Advanced mode keeps a tab for each Manage screen opened, so going back
// and forth between a few is one key: alt+1…9 or a click. ctrl+w closes
// the one shown.

const maxTabs = 9

// noteTab adds the screen now shown, dropping the oldest past maxTabs.
func (a *App) noteTab() {
	if a.simple || !a.isTool(a.step) || slices.Contains(a.tabs, a.cur().name()) {
		return
	}
	if len(a.tabs) == maxTabs {
		a.tabs = a.tabs[1:]
	}
	a.tabs = append(a.tabs, a.cur().name())
}

// tabKey acts on alt+1…9 and ctrl+w on a Manage screen.
func (a *App) tabKey(k string) (tea.Cmd, bool) {
	if a.simple || !a.isTool(a.step) {
		return nil, false
	}
	if n, ok := strings.CutPrefix(k, "alt+"); ok && len(n) == 1 && n >= "1" && n <= "9" {
		if i := int(n[0] - '1'); i < len(a.tabs) {
			return a.jump(a.index(a.tabs[i])), true
		}
		return nil, true
	}
	if k != "ctrl+w" || a.cur().typing() { // ctrl+w deletes a word while typing
		return nil, false
	}
	i := slices.Index(a.tabs, a.cur().name())
	if i < 0 {
		return nil, false
	}
	a.tabs = slices.Delete(a.tabs, i, i+1)
	if len(a.tabs) == 0 {
		return a.jump(a.index("Manage")), true
	}
	return a.jump(a.index(a.tabs[min(i, len(a.tabs)-1)])), true
}

// retrace goes back to the screen shown before this one, as it was left;
// screens keep their selection, scroll and sort while others show.
func (a *App) retrace() tea.Cmd {
	for len(a.trail) > 0 {
		n := a.trail[len(a.trail)-1]
		a.trail = a.trail[:len(a.trail)-1]
		if n == a.step || a.screens[n].name() == "Deploy" {
			continue // a run's screen is ctrl+e's
		}
		a.retracing = true
		defer func() { a.retracing = false }()
		return a.jump(n)
	}
	a.status = sMuted.Render("nothing to go back to")
	return nil
}

// tabStrip is the tabs' line, "" with fewer than two.
func (a *App) tabStrip(w int) string {
	if a.simple || len(a.tabs) < 2 || !a.isTool(a.step) {
		return ""
	}
	parts := make([]string, len(a.tabs))
	for i, name := range a.tabs {
		st := sMuted
		if name == a.cur().name() {
			st = sAccent
		}
		parts[i] = mark("tab:"+strconv.Itoa(i), sFaint.Render(strconv.Itoa(i+1)+" ")+st.Render(name))
	}
	return ansi.Truncate(strings.Join(parts, sFaint.Render("  │  ")), w, "…")
}
