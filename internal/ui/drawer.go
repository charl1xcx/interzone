package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ── Drawer ─────────────────────────────────────────────────────────
//
// A run (install, backup, update…) goes on while other screens show: the
// foot of the panel follows it, and ctrl+e or a click goes back to it.

func (a *App) deployer() *deployScreen { return a.screens[a.index("Deploy")].(*deployScreen) }

// drawer is the run's last lines, "" on the Deploy screen or with no run
// to tell of.
func (a *App) drawer(w int) string {
	ds := a.deployer()
	if ds.shown || !ds.running && !ds.unseen {
		return a.changeLine(w)
	}
	t := actionTitles[ds.opts.Action]
	head := ds.spin.View() + " " + sAccent.Render(strings.TrimSuffix(t[0], "…"))
	switch {
	case ds.running:
	case ds.err != nil:
		head = sBad.Render("✗ " + t[2])
	default:
		head = sGood.Render("✓ " + t[1])
	}
	lines := []string{sFaint.Render(strings.Repeat("─", w)), head + sMuted.Render("  ·  ctrl+e to see it")}
	if !a.simple {
		for _, l := range ds.log[max(0, len(ds.log)-3):] {
			lines = append(lines, "  "+ansi.Truncate(l, w-2, "…"))
		}
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], w, "…")
	}
	return mark("drawer", strings.Join(lines, "\n"))
}
