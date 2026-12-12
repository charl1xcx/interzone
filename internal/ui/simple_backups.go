package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Backups (Simple mode) ────────────────────────────────────────────
//
// Whether the server keeps copies by itself, how many are on this
// computer, and making one now or on a schedule. Putting a copy back
// replaces everything since, so that stays in Advanced's Restore.

type simpleBackupsScreen struct {
	simpleBase
	choice, when string
	keep         int
	sure         bool
}

func newSimpleBackupsScreen() *simpleBackupsScreen { return &simpleBackupsScreen{} }

func (s *simpleBackupsScreen) name() string  { return "BackupsSimple" }
func (s *simpleBackupsScreen) title() string { return "Backups of " + s.cfg.Domain }
func (s *simpleBackupsScreen) typing() bool  { return false }

func (s *simpleBackupsScreen) enter(c *config.Config) tea.Cmd {
	s.begin(c)
	return s.menu()
}

func (s *simpleBackupsScreen) menu() tea.Cmd {
	s.choice = ""
	opts := []huh.Option[string]{huh.NewOption("Make a copy now, and bring it to this computer", "now")}
	if s.cfg.Backups.Enabled {
		opts = append(opts, huh.NewOption("Change how often copies are made", "schedule"),
			huh.NewOption("Stop making copies by itself", "stop"))
	} else {
		opts = append(opts, huh.NewOption("Make copies by itself, every day or week", "schedule"))
	}
	opts = append(opts, huh.NewOption("Bring the server's copies to this computer", "fetch"))
	return s.show("menu", huh.NewSelect[string]().Title("What would you like to do?").Options(opts...).Value(&s.choice))
}

func (s *simpleBackupsScreen) next() tea.Cmd {
	switch s.step {
	case "menu":
		switch s.choice {
		case "now":
			return run(deploy.Options{Action: deploy.ActionBackup})
		case "fetch":
			return run(deploy.Options{Action: deploy.ActionFetchBackups})
		case "schedule":
			s.when, s.keep = "daily", 7
			if b := s.cfg.Backups; b.Enabled {
				s.when, s.keep = b.When, b.Keep
			}
			return s.show("schedule",
				huh.NewSelect[string]().Title("How often?").Options(
					huh.NewOption("Every day", "daily"), huh.NewOption("Every week", "weekly")).Value(&s.when),
				huh.NewSelect[int]().Title("How many copies to keep?").
					Description("The oldest is deleted when a new one is made.").Options(
					huh.NewOption("7", 7), huh.NewOption("14", 14), huh.NewOption("30", 30)).Value(&s.keep))
		case "stop":
			s.sure = false
			return s.show("stop", huh.NewConfirm().Title("Stop making copies by itself?").
				Description("The copies made so far are kept.").Affirmative("Yes, stop").Negative("No").Value(&s.sure))
		}
	case "schedule":
		s.cfg.Backups = config.BackupSchedule{Enabled: true, When: s.when, Keep: s.keep}
		_ = s.cfg.Save()
		return tea.Batch(s.menu(), run(deploy.Options{Action: deploy.ActionSchedule}))
	case "stop":
		if s.sure {
			s.cfg.Backups.Enabled = false
			_ = s.cfg.Save()
			return tea.Batch(s.menu(), run(deploy.Options{Action: deploy.ActionSchedule}))
		}
	}
	return s.menu()
}

func (s *simpleBackupsScreen) update(msg tea.Msg) tea.Cmd {
	if m, ok := msg.(tea.KeyPressMsg); ok && m.String() == "esc" && s.step != "menu" {
		return s.menu()
	}
	cmd, filled := s.formUpdate(msg)
	if filled {
		return tea.Batch(cmd, s.next())
	}
	return cmd
}

// often is "every day" for daily, and the like.
func often(when string) string {
	switch when {
	case "daily", "":
		return "every day"
	case "weekly":
		return "every week"
	case "hourly":
		return "every hour"
	}
	return "on a schedule (" + when + ")"
}

func (s *simpleBackupsScreen) view(w, h int) string {
	out := "The server doesn't make copies by itself yet."
	if b := s.cfg.Backups; b.Enabled {
		out = sGood.Render("✓ ") + fmt.Sprintf("The server makes a copy %s, and keeps the last %d.", often(b.When), b.Keep)
	}
	switch list := deploy.ListBackups(s.cfg.Domain); len(list) {
	case 0:
		out += "\nThere are no copies on this computer."
	case 1:
		out += "\nThere's one copy on this computer, from " + list[0].Time.Local().Format("2 January 2006") + "."
	default:
		out += fmt.Sprintf("\nThere are %d copies on this computer; the newest is from %s.", len(list), list[0].Time.Local().Format("2 January 2006"))
	}
	out += "\n\n" + s.form.View() + "\n\n" +
		sFaint.Width(w).Render("To put an old copy back, press ctrl+g for everything, then Restore.")
	return out
}
