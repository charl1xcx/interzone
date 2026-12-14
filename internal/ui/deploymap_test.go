package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A run's roles become stations in the order reached, the one working
// now the train's, a failed one a ✗ whose click says why.
func TestDeployMetro(t *testing.T) {
	a := demoApp(t, 140, 40)
	s := a.screens[a.index("Deploy")].(*deployScreen)
	s.metro.reset()
	for _, task := range []string{"Gathering Facts", "galaxy/com.devture.ansible.role.postgres : Ensure it", "matrix-synapse : Ensure config",
		"matrix-synapse : Start it", "matrix-bridge-mautrix-telegram : Pull"} {
		s.metro.arrive(task)
	}
	s.metro.fail("matrix-bridge-mautrix-telegram : Start", "the image couldn't be pulled")
	s.metro.arrive("matrix-bot-maubot : Ensure")
	if got := strings.Join(s.metro.roles, ","); got != "galaxy/com.devture.ansible.role.postgres,matrix-synapse,matrix-bridge-mautrix-telegram,matrix-bot-maubot" {
		t.Fatalf("stations %s", got)
	}
	if s.metro.state["matrix-synapse"] != done || s.metro.state["matrix-bot-maubot"] != active || s.metro.state["matrix-bridge-mautrix-telegram"] != failed {
		t.Fatalf("states %v", s.metro.state)
	}
	view := ansi.Strip(strings.Join(s.metro.view(140, 3, true), "\n"))
	for _, want := range []string{"postgres", "synapse", "maubot", "mautrix-tel…", "◉", "✗", "━━ core", "━━ bridges", "━━ bots", "a click on a ✗"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in\n%s", want, view)
		}
	}
	if _, done := s.click("metro:matrix-bridge-mautrix-telegram"); !done {
		t.Fatal("the click wasn't taken")
	}
	if view := ansi.Strip(strings.Join(s.metro.view(140, 3, true), "\n")); !strings.Contains(view, "✗ mautrix-telegram: the image couldn't be pulled") {
		t.Errorf("the click didn't say why:\n%s", view)
	}
	s.metro.end()
	if s.metro.state["matrix-bot-maubot"] != done {
		t.Error("the run ended with a station still working")
	}
}
