package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// A run goes on while other screens show: esc leaves it, the drawer
// follows it, a second run is refused, and its end is told until seen.
func TestDrawer(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Manage"))
	a.jump(a.index("Deploy"))
	ds := a.deployer()
	ds.running, ds.opts.Action = true, deploy.ActionBackup // set by hand: nothing runs
	ds.log = []string{"TASK [backup] copying the database"}
	if strings.Contains(ansi.Strip(a.frame()), "ctrl+e") {
		t.Error("a drawer on the Deploy screen")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.cur().name() != "Manage" {
		t.Fatalf("esc during a run stayed on %s", a.cur().name())
	}
	v := ansi.Strip(a.frame())
	if !strings.Contains(v, "ctrl+e to see it") || !strings.Contains(v, "copying the database") {
		t.Fatalf("no drawer:\n%s", v)
	}
	a.Update(runActionMsg{deploy.Options{Action: deploy.ActionRestart}})
	if ds.opts.Action != deploy.ActionBackup || !strings.Contains(a.status, "one run at a time") {
		t.Fatalf("a second run: action %v, status %q", ds.opts.Action, a.status)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(deployEventMsg{ok: false}) // the run ends while Manage shows
	if ds.running || !strings.Contains(ansi.Strip(a.frame()), "✓") {
		t.Fatalf("end not told:\n%s", ansi.Strip(a.frame()))
	}
	a.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if a.cur().name() != "Deploy" {
		t.Fatalf("ctrl+e went to %s", a.cur().name())
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if strings.Contains(ansi.Strip(a.frame()), "ctrl+e") {
		t.Error("the drawer stayed after the run was seen")
	}
}
