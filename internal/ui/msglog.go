package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// ── Messages ───────────────────────────────────────────────────────
//
// alt+m lists the last 50 things the status line said, with times: one
// gone with the next key can still be read.

type saidLine struct {
	at   time.Time
	text string
}

var said []saidLine

// noteSaid keeps a status line not kept yet; called as a frame draws.
func noteSaid(s string) {
	if s == "" || len(said) > 0 && said[len(said)-1].text == s {
		return
	}
	said = append(said, saidLine{time.Now(), s})
	if len(said) > 50 {
		said = said[len(said)-50:]
	}
}

func (a *App) saidView(w, h int) string {
	lines := []string{sTitle.Render("Messages") + sMuted.Render("  the status line's last 50, newest first · any key closes"), ""}
	if len(said) == 0 {
		lines = append(lines, sMuted.Render("Nothing said yet."))
	}
	for _, l := range slices.Backward(said) {
		lines = append(lines, sFaint.Render(l.at.Format("15:04:05"))+"  "+ansi.Truncate(l.text, max(10, w-10), "…"))
	}
	return strings.Join(lines[:min(len(lines), h)], "\n")
}
