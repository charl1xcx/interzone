package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── The undo bar ───────────────────────────────────────────────────
//
// Right after a change that can be put back, the status line offers it:
// u, as the next key, undoes it without a trip to the Audit log; any
// other key lets it go, as it clears the status line.

type undoBar struct {
	what string // the audit entry, "" with none offered
}

type undoBarMsg struct {
	info, token string
	err         error
}

// offerUndo offers the newest change, if it's the one just made and can
// be undone.
func (a *App) offerUndo(r opResult) {
	if _, err := r.result(); err != nil {
		return
	}
	es, _ := deploy.ReadAudit(config.Active())
	if len(es) == 0 || es[0].Err != "" || time.Since(es[0].At) > time.Minute || deploy.UndoOf(a.cfg, es[0].What) == "" {
		return
	}
	a.undo = undoBar{what: es[0].What}
	a.status = sGood.Render("✓ "+es[0].What) + sMuted.Render(" · ") + mark("key:u", sKey.Render("u")) + sMuted.Render(" undoes it")
}

// undoKey takes the key after an offer: u undoes, anything else lets it go.
func (a *App) undoKey(k string) tea.Cmd {
	what := a.undo.what
	a.undo = undoBar{}
	if k != "u" || what == "" {
		return nil
	}
	c := a.cfg
	cfg := *c.Clone()
	login := deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken, Via: c.AdminVia["Users"]}
	desc := deploy.UndoOf(c, what)
	a.status = sMuted.Render("undoing: " + desc + "…")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := deploy.Undo(ctx, &cfg, &login, what)
		return undoBarMsg{"✓ undone: " + desc, login.Token, err}
	}
}
