package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ── A moment to change one's mind ──────────────────────────────────
//
// What can't be undone (deleting rooms, files or messages, purging
// history, deactivating many people) waits a few seconds after it's
// confirmed, counting down on the status line, and ctrl+z (or a click)
// calls it off. Switching servers or quitting calls it off too.

const holdFor = 5 * time.Second

type heldChange struct {
	id     int
	screen string
	what   string // "Deleting 3 rooms"
	at     time.Time
	run    func() tea.Cmd
}

var (
	held   *heldChange
	heldID int
)

type heldMsg struct{ id int }

// hold runs run after holdFor unless it's called off first; a change
// already waiting goes ahead at once, so none is lost.
func hold(screen, what string, run func() tea.Cmd) tea.Cmd {
	var now tea.Cmd
	if held != nil {
		now = held.run()
	}
	heldID++
	changes++ // started, if only to wait: . repeats it
	held = &heldChange{heldID, screen, what, time.Now().Add(holdFor), run}
	return tea.Batch(now, heldTick(heldID))
}

// planned is a run W put off to the quiet hour: apart from held, so a
// change confirmed meanwhile doesn't start it early. A new plan replaces it.
var planned *heldChange

// plan runs run at at, unless it's called off first.
func plan(screen, what string, at time.Time, run func() tea.Cmd) tea.Cmd {
	heldID++
	planned = &heldChange{heldID, screen, what, at, run}
	return heldTick(heldID)
}

func heldTick(id int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return heldMsg{id} })
}

// onHeld runs the change once its time is up, or ticks on.
func onHeld(m heldMsg) tea.Cmd {
	for _, h := range []**heldChange{&held, &planned} {
		if *h == nil || (*h).id != m.id {
			continue
		}
		if time.Now().Before((*h).at) {
			return heldTick(m.id)
		}
		p := *h
		*h = nil
		return p.run()
	}
	return nil // called off
}

// callOff drops the waiting change and says so; false with none waiting.
func (a *App) callOff() bool {
	for _, h := range []**heldChange{&held, &planned} { // the one about to happen first
		if *h != nil {
			a.status = sGood.Render("✓ called off: " + (*h).what)
			*h = nil
			return true
		}
	}
	return false
}

// statusText is the waiting change's countdown, or the status.
func (a *App) statusText() string {
	h := held
	if h == nil && a.status == "" {
		h = planned // the plan shows while nothing else is said
	}
	if a.recording != nil && a.status == "" && held == nil {
		return sBad.Render("● recording a recipe") + sMuted.Render(" · ctrl+k saves it")
	}
	if h == nil {
		if a.status == "" && a.hover != "" {
			return sMuted.Render("ⓘ " + a.hover)
		}
		return a.status
	}
	when := fmt.Sprintf("in %ds", max(1, int(time.Until(h.at).Seconds()+0.99)))
	if h == planned {
		when = "at " + h.at.Format("15:04")
	}
	return mark("key:ctrl+z", sWarn.Render(h.what+" "+when)+sMuted.Render(" · ")+sKey.Render("ctrl+z")+sMuted.Render(" calls it off"))
}
