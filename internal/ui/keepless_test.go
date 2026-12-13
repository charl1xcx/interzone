package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// K on Manage lists what stops being kept, then saves and deploys it.
func TestKeepLess(t *testing.T) {
	a := demoApp(t, 120, 36)
	installed(a)
	a.jump(a.index("Manage"))
	keysCatchingRuns(a, tea.KeyPressMsg{Code: 'K', Text: "K"})
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "Keep less about who uses the server") || !strings.Contains(v, "forgotten after a day") {
		t.Fatalf("the form doesn't say what changes:\n%s", v)
	}
	opts := keysCatchingRuns(a, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, tea.KeyPressMsg{Code: tea.KeyTab},
		tea.KeyPressMsg{Code: tea.KeyRight}, tea.KeyPressMsg{Code: tea.KeyEnter})
	if opts == nil || opts.Action != deploy.ActionInstall {
		t.Fatalf("enter should deploy, got %+v", opts)
	}
	saved, err := config.LoadFile(config.Path())
	if err != nil || !saved.KeepLess || saved.MessageLifetime != "30d" {
		t.Fatalf("not saved: %v %+v", err, saved)
	}
	vars := saved.VarsYAML("", "", "")
	for _, want := range []string{"matrix_synapse_user_ips_max_age: 1d", "traefik_config_accessLog_enabled: false", "matrix_synapse_retention_period: '30d'"} {
		if !strings.Contains(vars, want) {
			t.Errorf("vars.yml lacks %s", want)
		}
	}
	for _, act := range a.cur().(*manageScreen).actions() {
		if act.id == "live" && act.disabled == "" {
			t.Error("the live map has no logs to read under Keep less")
		}
	}

	c := config.Default()
	c.Homeserver, c.KeepLess, c.MessageLifetime = "conduit", true, "30d"
	if got := c.KeepLessVars(); len(got) != 1 {
		t.Errorf("only the proxy's log applies beyond Synapse, got %v", got)
	}
}
