package ui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/x/ansi"
)

// ── Changes elsewhere ──────────────────────────────────────────────
//
// A change made from a screen (deactivating people, deleting rooms,
// purging media) goes on when another screen is opened: the panel's foot
// says so, a click or ctrl+e goes back, and the status line says how it
// ended.

var changing = map[string]time.Time{} // screen name → when its change began

// changeStarted notes that screen began a change; called as it starts it.
func changeStarted(screen string) { changing[screen] = time.Now(); changes++ }

// opResult is a change's answer.
type opResult interface {
	ownedMsg
	result() (info string, err error)
}

func (m userOpMsg) result() (string, error)   { return m.info, m.err }
func (m roomOpMsg) result() (string, error)   { return m.info, m.err }
func (m mediaOpMsg) result() (string, error)  { return m.info, m.err }
func (m reportOpMsg) result() (string, error) { return m.info, m.err }
func (m tokenOpMsg) result() (string, error)  { return m.info, m.err }

// endChange says on the status line how a change ended, when its screen
// isn't the one showing.
func (a *App) endChange(r opResult) {
	owner := r.owner()
	if _, ok := changing[owner]; !ok {
		return
	}
	delete(changing, owner)
	if owner == a.cur().name() {
		return
	}
	switch info, err := r.result(); {
	case err != nil:
		a.status = sBad.Render("✗ " + owner + ": " + err.Error())
	default:
		a.status = sGood.Render("✓ " + owner + ": " + info)
	}
}

// elsewhere is the screen whose change has run longest while another shows.
func (a *App) elsewhere() (screen string, since time.Time) {
	for s, t := range changing {
		if s != a.cur().name() && (screen == "" || t.Before(since)) {
			screen, since = s, t
		}
	}
	return screen, since
}

// changeTicks: frames tick while a change runs elsewhere, so its clock moves.
func (a *App) changeTicks() bool { s, _ := a.elsewhere(); return s != "" }

// changeLine is the panel's foot while a change runs elsewhere, or "".
func (a *App) changeLine(w int) string {
	screen, since := a.elsewhere()
	if screen == "" {
		return ""
	}
	d := time.Since(since).Round(time.Second)
	glyph := "…"
	if !plain {
		f := spinner.MiniDot.Frames
		glyph = f[int(animT())%len(f)]
	}
	head := sAccent.Render(glyph) + " " + sAccent.Render(screen+" is making a change") +
		sMuted.Render(fmt.Sprintf("  %d:%02d  ·  ctrl+e to see it", int(d.Minutes()), int(d.Seconds())%60))
	return mark("change:"+screen, sFaint.Render(strings.Repeat("─", w))+"\n"+ansi.Truncate(head, w, "…"))
}
