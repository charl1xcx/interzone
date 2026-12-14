package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── What's new ─────────────────────────────────────────────────────
//
// The first start of a new version shows its release notes, once.

type whatsNewMsg struct{ rel *deploy.Release }

// whatsNew fetches the notes when this version wasn't the one last run.
func whatsNew() tea.Cmd {
	file := filepath.Join(config.DataDir(), "last-version")
	b, _ := os.ReadFile(file)
	last, now := strings.TrimSpace(string(b)), deploy.Version
	if last == now || !deploy.Newer(now, "v0.0.0") {
		return nil // the same, or a build that isn't a release
	}
	_ = os.MkdirAll(filepath.Dir(file), 0o700)
	_ = os.WriteFile(file, []byte(now+"\n"), 0o600)
	if last == "" {
		return nil // a first start: nothing it's new against
	}
	return func() tea.Msg {
		rel, err := deploy.ReleaseOf(context.Background(), now)
		if err != nil || strings.TrimSpace(rel.Body) == "" {
			return nil
		}
		return whatsNewMsg{rel}
	}
}

func (a *App) whatsNewView(w, h int) string {
	lines := []string{sTitle.Render("What's new in interzone "+a.news.Tag) + sMuted.Render("  any key closes"), ""}
	lines = append(lines, strings.Split(strings.TrimRight(markdown(a.news.Body, w), "\n"), "\n")...)
	return strings.Join(lines[:min(len(lines), h)], "\n")
}
