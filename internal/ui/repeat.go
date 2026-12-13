package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ── . repeats the last change ──────────────────────────────────────
//
// The keys from the last one pressed on the list, through the dialog it
// opened, to the change they started, are kept; . presses them again on
// the selected row. A change confirmed by typing (a word, a reason) is
// repeated up to its dialog only: what's typed to be sure isn't typed
// for you.

// changes counts changes started, so a key that started one is known.
var changes int

type lastAction struct {
	screen string
	keys   []tea.KeyPressMsg
	typed  bool // a field was typed into on the way
}

// noteKey follows a key the screen took: idle says no dialog or field was
// open before it, started that it started a change.
func (a *App) noteKey(k tea.KeyPressMsg, idle, typing, started bool) {
	if idle {
		a.rec = lastAction{screen: a.cur().name(), keys: []tea.KeyPressMsg{k}}
	} else {
		a.rec.keys = append(a.rec.keys, k)
		a.rec.typed = a.rec.typed || typing
	}
	if started && a.rec.screen == a.cur().name() {
		a.last = a.rec
		a.last.keys = slices.Clone(a.rec.keys)
	}
}

// idle is whether keys reach the screen's list, no dialog or field open:
// every dialog offers esc to cancel.
func (a *App) idle() bool {
	return !a.gotoOpen && !a.sheetOpen && !a.colsOpen && !a.inMenu() && !a.cur().typing() &&
		!slices.Contains(a.cur().keys(), [2]string{"esc", "cancel"})
}

// repeat is .: the last change's keys again, on this screen.
func (a *App) repeat() tea.Cmd {
	l := a.last
	if len(l.keys) == 0 || l.screen != a.cur().name() {
		a.status = sMuted.Render("no change made here to repeat")
		return nil
	}
	keys := l.keys
	if l.typed {
		keys = keys[:1] // to its dialog; what was typed to confirm is typed again by you
	}
	var cmds []tea.Cmd
	var names []string
	for _, k := range keys {
		_, cmd := a.Update(k)
		cmds = append(cmds, cmd)
		names = append(names, k.String())
	}
	if a.status == "" || !l.typed {
		a.status = sMuted.Render("↻ " + strings.Join(names, " "))
	}
	return tea.Batch(cmds...)
}
