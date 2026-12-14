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

func heldTick(id int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return heldMsg{id} })
}

// onHeld runs the change once its time is up, or ticks on.
func onHeld(m heldMsg) tea.Cmd {
	if held == nil || held.id != m.id {
		return nil // called off
	}
	if time.Now().Before(held.at) {
		return heldTick(m.id)
	}
	p := held
	held = nil
	return p.run()
}

// callOff drops the waiting change and says so; false with none waiting.
func (a *App) callOff() bool {
	if held == nil {
		return false
	}
	a.status = sGood.Render("✓ called off: " + held.what)
	held = nil
	return true
}

// statusText is the waiting change's countdown, or the status.
func (a *App) statusText() string {
	if a.recording != nil && a.status == "" && held == nil {
		return sBad.Render("● recording a recipe") + sMuted.Render(" · ctrl+k saves it")
	}
	if held == nil {
		return a.status
	}
	left := max(1, int(time.Until(held.at).Seconds()+0.99))
	return mark("key:ctrl+z", sWarn.Render(fmt.Sprintf("%s in %ds", held.what, left))+sMuted.Render(" · ")+sKey.Render("ctrl+z")+sMuted.Render(" calls it off"))
}
