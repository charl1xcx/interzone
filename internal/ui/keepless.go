package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// ── Manage › Keep less ─────────────────────────────────────────────
//
// For a server that may be seized: keep as little as it can run on about
// who used it, from where and when, and optionally delete messages after
// a while. Each setting is a playbook variable (Config.KeepLessVars),
// listed here before anything changes.

func (s *manageScreen) keepLessForm() {
	on := s.cfg.Clone()
	on.KeepLess = true
	var what []string
	for _, v := range on.KeepLessVars() {
		what = append(what, "• "+v[2])
	}
	help := strings.Join(what, "\n") + "\nThe live map and the traffic alerts need the access logs, so they stop."
	fields := []*field{toggleField("keepless", "Keep less about who uses the server", s.cfg.KeepLess, help)}
	if s.cfg.Homeserver == "synapse" {
		fields = append(fields, choiceField("lifetime", "Delete messages after", []string{"", "30d", "90d", "1y"},
			[]string{"Never", "30 days", "90 days", "A year"}, s.cfg.MessageLifetime,
			"In every room, for everyone. Apps and other servers keep their own copies; a seized server doesn't have them."))
	}
	s.subForm, s.subErr, s.subBusy = newForm(fields...), "", false
	s.mode = modeKeepLess
}

// keepLess saves the choices and deploys them.
func (s *manageScreen) keepLess() tea.Cmd {
	s.cfg.KeepLess = s.subForm.get("keepless").on
	if s.cfg.Homeserver == "synapse" {
		s.cfg.MessageLifetime = s.subForm.value("lifetime")
	}
	if err := s.cfg.Save(); err != nil {
		s.subErr = err.Error()
		return nil
	}
	s.mode = modeList
	return run(deploy.Options{Action: deploy.ActionInstall})
}
