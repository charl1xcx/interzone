package ui

import (
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ── Auto-refresh ───────────────────────────────────────────────────
//
// alt+a on a screen that reloads with r (Users, Rooms, Reports,
// Federations, tokens, the Audit log, Logs) presses r for it every two
// minutes while it shows and no dialog is open; the key bar counts down.
// alt+a again stops it. For this run only.

const refreshEvery = 2 * time.Minute

var refreshAt = map[string]time.Time{} // screen → its next reload

type refreshTickMsg struct{}

func refreshTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

// reloads is whether the screen reloads with r.
func reloads(s screen) bool {
	return slices.ContainsFunc(s.keys(), func(k [2]string) bool { return k[0] == "r" && k[1] == "reload" })
}

// toggleRefresh is alt+a.
func (a *App) toggleRefresh() tea.Cmd {
	name := a.cur().name()
	if _, on := refreshAt[name]; on {
		delete(refreshAt, name)
		a.status = sMuted.Render("auto-refresh: off for " + name)
		return nil
	}
	if !reloads(a.cur()) {
		a.status = sMuted.Render("auto-refresh: " + name + " has nothing to reload")
		return nil
	}
	refreshAt[name] = time.Now().Add(refreshEvery)
	a.status = sMuted.Render("auto-refresh: " + name + " reloads every two minutes while it shows; alt+a stops it")
	if len(refreshAt) == 1 {
		return refreshTick()
	}
	return nil
}

// onRefreshTick reloads the screen showing when its time has come.
func (a *App) onRefreshTick() tea.Cmd {
	if len(refreshAt) == 0 {
		return nil // the tick stops with the last one
	}
	name := a.cur().name()
	if at, on := refreshAt[name]; on && time.Now().After(at) && a.idle() {
		refreshAt[name] = time.Now().Add(refreshEvery)
		return tea.Batch(a.cur().update(tea.KeyPressMsg{Code: 'r', Text: "r"}), refreshTick())
	}
	return refreshTick()
}

// refreshHint is the key bar's countdown, nil on a screen without it.
func (a *App) refreshHint() (k [2]string, ok bool) {
	at, on := refreshAt[a.cur().name()]
	if !on {
		return k, false
	}
	left := max(0, time.Until(at).Round(time.Second))
	return [2]string{"alt+a", fmt.Sprintf("⟳ %d:%02d", int(left.Minutes()), int(left.Seconds())%60)}, true
}
