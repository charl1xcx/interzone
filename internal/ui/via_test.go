package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ctrl+t switches a tab between the admin API and the playbook, saved
// for that tab alone; without the API set up it says how instead.
func TestSwitchVia(t *testing.T) {
	a := demoApp(t, 120, 40)
	c := a.cfg
	c.Homeserver = "synapse"
	s := &reportsScreen{}
	s.enter(c)
	s.busy = false // the load enter started
	key := tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}
	if m, ok := s.update(key)().(failNoteMsg); !ok || c.AdminVia["Reports"] != "" {
		t.Fatalf("no API set up: %v %v", m, c.AdminVia)
	}
	c.APIToken, c.Overrides = "tok", map[string]string{deploy.SynapseAdminAPIVar: "true"}
	if got := viaKeys(c, "Reports"); got[0][1] != "admin API → playbook" {
		t.Fatalf("keys %v", got)
	}
	switchVia(c, "Reports")
	saved, _ := config.LoadFile(config.Path())
	if saved.AdminVia["Reports"] != "ssh" || deploy.AdminVia(saved, "Rooms") != "api" || s.login().Via != "ssh" {
		t.Fatalf("saved %v", saved.AdminVia)
	}
	switchVia(c, "Reports")
	if c.AdminVia["Reports"] != "api" {
		t.Fatalf("back: %v", c.AdminVia)
	}
	c.APIOnly = true
	if viaKeys(c, "Reports") != nil {
		t.Error("an API-only server has no playbook to switch to")
	}
}
