package ui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/huh/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Updates (Simple mode) ────────────────────────────────────────────
//
// Whether there's a new version, what gets newer in plain names, the
// update notes that concern this server, and one choice: install it now
// or not. The install runs with the saved settings; Simple never changes
// where the server downloads from.

// previewUpdate is the server call; tests swap it out.
var previewUpdate = deploy.PreviewUpdate

type simpleUpdatesScreen struct {
	simpleBase
	ch     *deploy.Changes
	choice string
}

func newSimpleUpdatesScreen() *simpleUpdatesScreen {
	return &simpleUpdatesScreen{simpleBase: simpleBase{spin: newSpinner()}}
}

func (s *simpleUpdatesScreen) name() string  { return "UpdatesSimple" }
func (s *simpleUpdatesScreen) title() string { return "Updates for " + s.cfg.Domain }
func (s *simpleUpdatesScreen) typing() bool  { return false }

func (s *simpleUpdatesScreen) enter(c *config.Config) tea.Cmd {
	s.begin(c)
	s.ch, s.form = nil, nil
	return s.check()
}

func (s *simpleUpdatesScreen) check() tea.Cmd {
	s.form = nil
	return s.load(s.name(), func(ctx context.Context, c *config.Config, _ *deploy.AdminLogin) (any, error) {
		return previewUpdate(ctx, c)
	})
}

func (s *simpleUpdatesScreen) upToDate() bool { return s.ch != nil && s.ch.From == s.ch.To }

func (s *simpleUpdatesScreen) menu() tea.Cmd {
	s.choice = ""
	opts := []huh.Option[string]{huh.NewOption("Install the update now", "install"), huh.NewOption("Not now", "later")}
	if s.upToDate() || s.ch == nil {
		opts = []huh.Option[string]{huh.NewOption("Look again", "check")}
	}
	return s.show("menu", huh.NewSelect[string]().Options(opts...).Value(&s.choice))
}

func (s *simpleUpdatesScreen) update(msg tea.Msg) tea.Cmd {
	if m, ok := msg.(simpleMsg); ok {
		_, use := s.result(m) // no login: this reads the playbook here
		if use {
			s.ch = m.data.(*deploy.Changes)
		}
		return s.menu()
	}
	cmd, filled := s.formUpdate(msg)
	if !filled {
		return cmd
	}
	switch s.choice {
	case "install":
		s.cfg.PinnedCommit = "" // as Advanced's update does: a rollback's hold ends
		_ = s.cfg.Save()
		return tea.Batch(cmd, s.menu(), run(deploy.Options{Action: deploy.ActionInstall}))
	case "check":
		return tea.Batch(cmd, s.check())
	}
	return tea.Batch(cmd, func() tea.Msg { return gotoMsg("Home") })
}

// friendlyName turns matrix_synapse_version into "synapse".
func friendlyName(v string) string {
	v = strings.TrimSuffix(strings.TrimPrefix(v, "matrix_"), "_version")
	return strings.ReplaceAll(v, "_", " ")
}

func (s *simpleUpdatesScreen) view(w, h int) string {
	var b strings.Builder
	switch {
	case s.busy:
		b.WriteString(s.spin.View() + " Checking for a new version…")
		return b.String()
	case s.err != nil:
		b.WriteString("Couldn't check for updates.")
	case s.upToDate():
		b.WriteString(sGood.Render("✓ ") + s.cfg.Domain + " is up to date.")
	case s.ch != nil:
		b.WriteString(sTitle.Render("A new version is ready.") + "\n")
		if len(s.ch.Versions) > 0 {
			b.WriteString("\nWhat gets newer:\n")
			for i, v := range s.ch.Versions {
				if i == 8 {
					b.WriteString(sFaint.Render(fmt.Sprintf("  …and %d more", len(s.ch.Versions)-i)) + "\n")
					break
				}
				line := "  " + friendlyName(v.Name)
				switch {
				case v.Old == "":
					line += sMuted.Render("  is added")
				case v.New == "":
					line += sMuted.Render("  is removed")
				default:
					line += sFaint.Render("  "+v.Old+" → ") + sGood.Render(v.New)
				}
				b.WriteString(truncateANSI(line, w) + "\n")
			}
		} else {
			b.WriteString(sMuted.Render("Small fixes; no program gets a new version.") + "\n")
		}
	}
	b.WriteString(s.status(w))
	if s.form != nil {
		b.WriteString("\n" + s.form.View())
	}
	// Under the choice, so a long note can't push it off the screen.
	if notes := yourNotices(s.ch, w); notes != "" {
		b.WriteString("\n\n" + sWarn.Width(w).Render("! Read this first: the update notes mention things your server uses.") + "\n" + notes)
	}
	return b.String()
}

// yourNotices renders the notes about what this server runs, as Markdown.
func yourNotices(ch *deploy.Changes, w int) string {
	if ch == nil || ch.From == ch.To {
		return ""
	}
	var md strings.Builder
	for _, n := range ch.Notices {
		if len(n.Yours) > 0 {
			fmt.Fprintf(&md, "**%s**\n\n%s\n\n", n.Title, n.Body)
		}
	}
	if md.Len() == 0 {
		return ""
	}
	return strings.Trim(markdown(md.String(), w), "\n")
}

// markdown renders md with Glamour in the terminal's light or dark, and
// falls back to the text itself.
func markdown(md string, w int) string {
	style := "dark"
	switch {
	case plain:
		style = "notty"
	case !darkBackground:
		style = "light"
	}
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(min(w, 90)))
	if err != nil {
		return md
	}
	out, err := r.Render(md)
	if err != nil {
		return md
	}
	return out
}
