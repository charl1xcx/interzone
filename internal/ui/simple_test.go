package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// ctrl+g switches to Simple and back, remembered across runs, and Simple's
// tiles and esc lead to the screens and back home.
func TestSimpleMode(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.cfg.APIOnly = true
	ctrlG := tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}
	a.Update(ctrlG)
	if !a.simple || a.cur().name() != "Home" || !loadSimple() {
		t.Fatalf("ctrl+g: simple %v on %s, remembered %v", a.simple, a.cur().name(), loadSimple())
	}
	run := func(k tea.KeyPressMsg) {
		if _, cmd := a.Update(k); cmd != nil {
			if msg, ok := cmd().(gotoMsg); ok {
				a.Update(msg)
			}
		}
	}
	run(runes("p"))
	if a.cur().name() != "Users" {
		t.Fatalf("p opened %s", a.cur().name())
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.cur().name() != "Home" {
		t.Fatalf("esc from Users went to %s", a.cur().name())
	}
	a.frame() // rows are as wide as last drawn
	a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	run(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.cur().name() != "Backups" { // down a row from People, three to a row
		t.Errorf("down, enter opened %s", a.cur().name())
	}
	if New(a.cfg, true).cur().name() != "Home" {
		t.Error("a new run doesn't start in Simple")
	}
	a.Update(ctrlG)
	if a.simple || a.cur().name() != "Backups" || loadSimple() {
		t.Errorf("ctrl+g back: simple %v on %s, remembered %v", a.simple, a.cur().name(), loadSimple())
	}
}
