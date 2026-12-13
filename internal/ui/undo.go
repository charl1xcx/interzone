package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── u undoes a change ──────────────────────────────────────────────
//
// On the Audit log and Logs, u on a change that can be put back as it
// was (deploy/undo.go) asks, and y undoes it; the undoing is itself a
// change, in both.

type undoer struct {
	ask  string // the change asked to be undone, "" with none
	busy bool
}

type undoneMsg struct {
	to          string // the screen that asked
	info, token string
	err         error
}

func (m undoneMsg) owner() string { return m.to }

// keys are u's, for a change that can be undone.
func (u *undoer) keys(c *config.Config, what string) [][2]string {
	if u.ask != "" {
		return [][2]string{{"y", "undo it"}, {"esc", "cancel"}}
	}
	if what != "" && deploy.UndoOf(c, what) != "" && !u.busy {
		return [][2]string{{"u", "undo"}}
	}
	return nil
}

// key takes u, then y or anything else; used says it was taken.
func (u *undoer) key(k string, screen string, c *config.Config, what string) (tea.Cmd, bool) {
	if u.ask != "" {
		ask := u.ask
		u.ask = ""
		if k != "y" {
			return nil, true
		}
		u.busy = true
		changeStarted(screen)
		cfg := *c.Clone()
		login := deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken, Via: c.AdminVia["Users"]}
		desc := deploy.UndoOf(c, ask)
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			err := deploy.Undo(ctx, &cfg, &login, ask)
			return undoneMsg{screen, "✓ undone: " + desc, login.Token, err}
		}, true
	}
	if k == "u" && what != "" && !u.busy && deploy.UndoOf(c, what) != "" {
		u.ask = what
		return nil, true
	}
	return nil, false
}

// done takes the answer: what the screen shows, and its token kept.
func (u *undoer) done(m undoneMsg, c *config.Config) (info string, err error) {
	u.busy = false
	if m.token != "" && c.AdminToken != m.token {
		c.AdminToken = m.token
		_ = c.Save()
	}
	return m.info, m.err
}

// view is the question, "" with none.
func (u *undoer) view(w int, c *config.Config) string {
	if u.ask == "" {
		return ""
	}
	return confirmView(w, sWarn.Render("Undo this?"), sSub.Render(u.ask+"  →  "+deploy.UndoOf(c, u.ask)), "", confirmKeys("y", "undo it"))
}
