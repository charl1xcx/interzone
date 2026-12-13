package ui

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Manage › Drift ─────────────────────────────────────────────────
//
// Where the server and interzone part ways: settings not applied yet,
// vars.yml edited by hand (which the next Update overwrites), and units,
// config files and containers changed on the server since the last install.

type driftMsg struct {
	server string
	lines  []string
	err    error
}

func (driftMsg) owner() string { return "Drift" }

type driftScreen struct {
	cfg    *config.Config
	server string
	d      deploy.Drift
	err    error
	busy   bool
	top    int
	spin   spinner.Model
}

func newDriftScreen() *driftScreen { return &driftScreen{spin: newSpinner()} }

func (s *driftScreen) tool()                {}
func (s *driftScreen) name() string         { return "Drift" }
func (s *driftScreen) title() string        { return "Has " + s.cfg.Domain + " drifted from interzone?" }
func (s *driftScreen) typing() bool         { return false }
func (s *driftScreen) handlesEsc() bool     { return false }
func (s *driftScreen) leave(*config.Config) {}
func (s *driftScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "scroll"}, {"r", "check again"}}
}

func (s *driftScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.server, s.top = c, config.Active(), 0
	s.d, s.err = deploy.LocalDrift(c)
	if s.err != nil || s.d.Since.IsZero() || c.APIOnly || c.Target.Mode == "" {
		return nil
	}
	s.busy = true
	t, since, srv := c.Target, s.d.Since, s.server
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		lines, err := deploy.ServerDrift(ctx, t, since)
		return driftMsg{srv, lines, err}
	})
}

func (s *driftScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case driftMsg:
		if m.server == s.server {
			s.busy, s.d.Server = false, m.lines
			if m.err != nil {
				s.d.ServerErr = m.err.Error()
			}
		}
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	case tea.KeyPressMsg:
		switch m.String() {
		case "r":
			if !s.busy {
				return s.enter(s.cfg)
			}
		case "up", "k":
			s.top = max(0, s.top-1)
		case "down", "j":
			s.top++
		}
	}
	return nil
}

func (s *driftScreen) view(w, h int) string {
	if s.err != nil {
		return sBad.Render("✗ " + s.err.Error())
	}
	d := s.d
	var lines []string
	section := func(title, none, help string, items []string, bad bool) {
		mark := sGood.Render("✓ ")
		if len(items) > 0 {
			mark = sWarn.Render("! ")
			if !bad {
				mark = sMuted.Render("· ")
			}
		}
		lines = append(lines, mark+sTitle.Render(title))
		if len(items) == 0 {
			lines = append(lines, "  "+sMuted.Render(none), "")
			return
		}
		for _, l := range strings.Split(sMuted.Width(max(20, w-2)).Render(help), "\n") {
			lines = append(lines, "  "+l)
		}
		for _, it := range items {
			lines = append(lines, "    "+truncate(it, w-4))
		}
		lines = append(lines, "")
	}
	since := "the last install"
	if !d.Since.IsZero() {
		since += " (" + d.Since.Local().Format("Mon 2 Jan 15:04") + ")"
		section("Not applied yet", "Nothing: the server runs interzone's setup.",
			"Changed in interzone since "+since+"; the next Update applies them:", d.Pending, false)
	}
	help := "Edited in vars.yml on this computer; the next Update overwrites them. To keep them, put them in the extra vars.yml lines of Setup › Settings:"
	if d.Since.IsZero() {
		help = "vars.yml on this computer differs from interzone's setup here, by hand or by changes not applied yet (there's no recorded install to tell which). The next Update writes interzone's:"
	}
	section("Edited by hand", "Nothing: vars.yml is as interzone wrote it.", help, d.HandEdits, true)
	switch {
	case d.Since.IsZero():
		lines = append(lines, sMuted.Render("· The server itself is compared with the last install once interzone has recorded one."))
	case s.busy:
		lines = append(lines, s.spin.View()+" "+sMuted.Render("Looking on the server…"))
	case d.ServerErr != "":
		lines = append(lines, sBad.Render("✗ ")+sTitle.Render("On the server"), "  "+sBad.Render(d.ServerErr))
	default:
		section("Changed on the server", "Nothing changed by hand since "+since+".",
			"Since "+since+": units and config files changed, and containers no unit runs. Some services rewrite their own config when they start (bridges do), so look before worrying; the next Update puts the playbook's back:", d.Server, true)
	}
	s.top = min(s.top, max(0, len(lines)-h))
	return strings.Join(lines[s.top:min(len(lines), s.top+h)], "\n")
}
