package ui

import (
	"bytes"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

// The whole program, as run: a first start with no server goes to Simple
// mode, where only setting up and Help are offered, opens Help, comes back,
// returns to Advanced and quits, leaving no mode saved.
func TestProgram(t *testing.T) {
	t.Setenv("INTERZONE_HEALTH", "off") // no probing a server from a test
	t.Setenv("INTERZONE_MOTION", "off")
	a := demoApp(t, 100, 30)
	tm := teatest.NewTestModel(t, a, teatest.WithInitialTermSize(100, 30))
	shows := func(what string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(what)) },
			teatest.WithDuration(5*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
	}
	shows("interzone")
	tm.Send(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	shows("Help")
	if _, err := os.Stat(modeFile()); err != nil {
		t.Errorf("Simple mode not saved: %v", err)
	}
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	shows("ctrl+g")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Send(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	shows("advanced mode")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	final := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*App)
	if final.simple {
		t.Error("still in Simple mode")
	}
	if _, err := os.Stat(modeFile()); err == nil {
		t.Error("Simple mode still saved after switching back")
	}
}
