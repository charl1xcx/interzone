package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// ── Loaded ahead ───────────────────────────────────────────────────
//
// The lists that take long are loaded as interzone starts, while the
// boot screen waits for them, and kept: a screen opened within freshFor
// of its last load shows it as it is. Every minute, those older than
// that load again in the background; r on a screen still reloads at once.

// prefetched are the screens loaded ahead, slowest first.
var prefetched = []string{"Users", "Rooms", "Spaces", "Federations", "Media", "Reports"}

const (
	freshFor    = 5 * time.Minute
	bootWaitMax = 2 * time.Minute // the boot screen waits no longer than this for them
)

// fetchedAt is when each server's screens last loaded: server, then screen.
var fetchedAt = map[string]map[string]time.Time{}

// noteFetched marks a screen's list as just loaded.
func noteFetched(screen string) { known(screen, time.Now()) }

// known marks a screen's list as loaded at, when that's later than what
// it had: a list saved by a run before counts from when it was saved, so
// one under freshFor old isn't loaded again at start.
func known(screen string, at time.Time) {
	srv := config.Active()
	if fetchedAt[srv] == nil {
		fetchedAt[srv] = map[string]time.Time{}
	}
	if at.After(fetchedAt[srv][screen]) {
		fetchedAt[srv][screen] = at
	}
}

// waiting is whether a list loading ahead has nothing yet to show, not
// even one saved by a run before: only those hold the boot screen.
func (a *App) waiting() bool {
	for n := range a.background {
		if _, had := fetchedAt[config.Active()][n]; !had {
			return true
		}
	}
	return false
}

// fresh is whether the screen's list loaded within freshFor.
func fresh(screen string) bool {
	at, ok := fetchedAt[config.Active()][screen]
	return ok && time.Since(at) < freshFor
}

type prefetchTickMsg struct{}

func prefetchTick() tea.Cmd {
	return tea.Tick(time.Minute, func(time.Time) tea.Msg { return prefetchTickMsg{} })
}

// prefetch starts loading names' lists behind the screen showing. With
// no admin token saved yet, Users goes first and the rest once it's
// back, so only it signs in: each would open a session of its own.
func (a *App) prefetch(names []string) tea.Cmd {
	if !a.cfg.Installed() && !a.cfg.APIOnly {
		return nil
	}
	if a.cfg.AdminToken == "" && len(names) > 1 && names[0] == "Users" {
		names, a.fetchLater = names[:1], names[1:]
	}
	if a.background == nil {
		a.background = map[string]bool{}
	}
	var cmds []tea.Cmd
	for _, n := range names {
		s := a.screens[a.index(n)]
		if s.name() != n || manageHidden(a.cfg, n) || fresh(n) || a.background[n] {
			continue
		}
		if s == a.cur() { // its own reload: entering again would close a form on it
			if reloads(s) && a.idle() {
				cmds = append(cmds, s.update(tea.KeyPressMsg{Code: 'r', Text: "r"}))
			}
			continue
		}
		cmd := s.enter(a.cfg)
		s.leave(a.cfg) // as if visited: Federations' live poll stops
		if cmd != nil {
			a.background[n] = true
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

// fetched notes a result for a screen loaded ahead, and starts those
// that waited for its sign-in.
func (a *App) fetched(owner string) tea.Cmd {
	if !a.background[owner] {
		return nil
	}
	delete(a.background, owner)
	if owner == "Users" && a.fetchLater != nil {
		later := a.fetchLater
		a.fetchLater = nil
		return a.prefetch(later)
	}
	return nil
}
