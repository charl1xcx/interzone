package ui

import (
	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

var viaNames = map[string]string{"api": "admin API", "ssh": "playbook"}

// viaKeys is ctrl+t's line in a tab's keys: which way it reaches Synapse
// now, and the other.
func viaKeys(c *config.Config, tab string) [][2]string {
	if !deploy.AdminViaChoice(c) {
		return nil
	}
	now := deploy.AdminVia(c, tab)
	return [][2]string{{"ctrl+t", viaNames[now] + " → " + viaNames[map[string]string{"api": "ssh", "ssh": "api"}[now]]}}
}

// switchVia moves tab to the other way of reaching Synapse and saves it.
// ok is false, with a note saying why, when the admin API isn't set up yet.
func switchVia(c *config.Config, tab string) (note tea.Cmd, ok bool) {
	fail := func(s string) (tea.Cmd, bool) { return func() tea.Msg { return failNoteMsg(s) }, false }
	if !deploy.AdminViaChoice(c) {
		return nil, false
	}
	next := map[string]string{"api": "ssh", "ssh": "api"}[deploy.AdminVia(c, tab)]
	if next == "api" && (c.APIToken == "" || !deploy.AdminAPIOpen(c)) {
		return fail("Set up the admin API first: k on Users serves it and takes an admin's token.")
	}
	if c.AdminVia == nil {
		c.AdminVia = map[string]string{}
	}
	c.AdminVia[tab] = next
	if err := c.Save(); err != nil {
		return fail(err.Error())
	}
	msg := "✓ " + tab + " now goes through the playbook, over SSH."
	if next == "api" {
		msg = "✓ " + tab + " now goes through the admin API, without SSH; figures only the database has are left out."
	}
	return func() tea.Msg { return noteMsg(msg) }, true
}
