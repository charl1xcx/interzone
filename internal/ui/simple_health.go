package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Health (Simple mode) ─────────────────────────────────────────────
//
// The checks "Seen from outside" runs, told as one sentence for each
// thing people rely on, and what needs a look. The details are a choice
// away.

// outsideChecks is the server call; tests swap it out.
var outsideChecks = deploy.OutsideChecks

type simpleHealthScreen struct {
	simpleBase
	found  []deploy.Finding
	loaded bool
	choice string
}

func newSimpleHealthScreen() *simpleHealthScreen {
	return &simpleHealthScreen{simpleBase: simpleBase{spin: newSpinner()}}
}

func (s *simpleHealthScreen) name() string  { return "HealthSimple" }
func (s *simpleHealthScreen) title() string { return "Is " + s.cfg.Domain + " working?" }
func (s *simpleHealthScreen) typing() bool  { return false }

func (s *simpleHealthScreen) enter(c *config.Config) tea.Cmd {
	s.begin(c)
	return s.check()
}

func (s *simpleHealthScreen) check() tea.Cmd {
	s.form = nil
	return s.load(s.name(), func(ctx context.Context, c *config.Config, _ *deploy.AdminLogin) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second) // as Seen from outside
		defer cancel()
		return outsideChecks(ctx, c, func([]deploy.Finding, string) {}), nil
	})
}

func (s *simpleHealthScreen) menu() tea.Cmd {
	s.choice = ""
	return s.show("menu", huh.NewSelect[string]().Options(
		huh.NewOption("Check again", "check"), huh.NewOption("Show me the details", "details")).Value(&s.choice))
}

func (s *simpleHealthScreen) update(msg tea.Msg) tea.Cmd {
	if m, ok := msg.(simpleMsg); ok {
		if _, use := s.result(m); use {
			s.found, s.loaded = m.data.([]deploy.Finding), true
		}
		return s.menu()
	}
	cmd, filled := s.formUpdate(msg)
	if !filled {
		return cmd
	}
	if s.choice == "details" {
		return tea.Batch(cmd, s.menu(), func() tea.Msg { return gotoMsg("Outside") })
	}
	return tea.Batch(cmd, s.check())
}

// healthAreas says what each group of checks means to people, in the
// order they're told.
var healthAreas = []struct{ group, good, bad string }{
	{"DNS", "Its name leads to it.", "Its name doesn't lead to it properly."},
	{"Ports", "The internet gets through to it.", "Some of the internet can't get through to it."},
	{"Certificates", "Its security certificates are good.", "A security certificate has a problem."},
	{"Clients", "Apps like Element can find it.", "Apps like Element may not find it."},
	{"Federation", "Other Matrix servers can talk to it.", "Other Matrix servers may not be able to talk to it."},
}

func (s *simpleHealthScreen) view(w, h int) string {
	if s.busy || !s.loaded && s.err == nil {
		return s.spin.View() + " Checking " + s.cfg.Domain + " the way the rest of the internet sees it… this takes up to a minute."
	}
	var b strings.Builder
	worst := map[string]deploy.Level{}
	var problems []deploy.Finding
	for _, f := range s.found {
		worst[f.Group] = max(worst[f.Group], f.Level)
		if f.Level != deploy.Pass {
			problems = append(problems, f)
		}
	}
	switch {
	case s.err != nil:
	case len(problems) == 0:
		b.WriteString(sGood.Render("✓ Everything works.") + "\n\n")
	case slices.ContainsFunc(problems, func(f deploy.Finding) bool { return f.Level == deploy.Fail }):
		b.WriteString(sBad.Render("Something isn't working.") + "\n\n")
	default:
		b.WriteString(sWarn.Render("Mostly working, but something needs a look.") + "\n\n")
	}
	for _, a := range healthAreas {
		l, ok := worst[a.group]
		switch {
		case !ok:
		case l == deploy.Pass:
			b.WriteString("  " + sGood.Render("✓") + "  " + a.good + "\n")
		case l == deploy.Warn:
			b.WriteString("  " + sWarn.Render("!") + "  " + a.bad + "\n")
		default:
			b.WriteString("  " + sBad.Render("✗") + "  " + a.bad + "\n")
		}
	}
	b.WriteString(s.status(w))
	if s.form != nil {
		b.WriteString("\n" + s.form.View())
	}
	if len(problems) > 0 {
		b.WriteString("\n\n" + sSection.Render("What needs a look") + "\n")
		for _, f := range problems {
			mark := sWarn.Render("!")
			if f.Level == deploy.Fail {
				mark = sBad.Render("✗")
			}
			b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, "  "+mark+"  ", sMuted.Width(max(10, w-5)).Render(f.Name+": "+f.Detail)) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
