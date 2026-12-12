package ui

import (
	"context"
	"interzone/internal/config"
	"interzone/internal/deploy"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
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
	if a.cur().name() != "People" {
		t.Fatalf("p opened %s", a.cur().name())
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.cur().name() != "Home" {
		t.Fatalf("esc from People went to %s", a.cur().name())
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

// People adds someone through its forms: a free name, admin or not, and a
// generated password, and refuses a name that's taken.
func TestSimplePeople(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.cfg.APIOnly = true
	a.simple = true
	a.jump(a.index("People"))
	ps := a.cur().(*peopleScreen)
	list := &deploy.UserList{Users: []deploy.MatrixUser{{ID: "@anna:example.org", DisplayName: "Anna"}}}
	var made map[string]any
	listUsers = func(context.Context, *config.Config, *deploy.AdminLogin) (*deploy.UserList, error) { return list, nil }
	updateUser = func(_ context.Context, _ *config.Config, _ *deploy.AdminLogin, id string, body map[string]any) error {
		made = body
		list.Users = append(list.Users, deploy.MatrixUser{ID: id})
		return nil
	}
	defer func() { listUsers, updateUser = deploy.ListUsers, deploy.UpdateUser }()
	var run func(msgs ...tea.Msg)
	run = func(msgs ...tea.Msg) {
		for _, m := range msgs {
			_, cmd := a.Update(m)
			run(quick(cmd)...)
		}
	}
	run(peopleMsg{gen: ps.gen, list: list})
	if v := a.frame(); !strings.Contains(v, "1 people") && !strings.Contains(v, "Only one person uses example.org.") {
		t.Errorf("no head count:\n%s", v)
	}
	run(tea.KeyPressMsg{Code: tea.KeyEnter}) // Add someone
	if ps.step != "add" || !ps.typing() {
		t.Fatalf("step %q after choosing add", ps.step)
	}
	run(runes("anna"), tea.KeyPressMsg{Code: tea.KeyEnter})
	if ps.step != "add" || !strings.Contains(a.frame(), "someone already has that name") {
		t.Errorf("a taken name went through: step %q", ps.step)
	}
	for range 4 {
		a.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	run(runes("bob"), tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEnter})
	pw, _ := made["password"].(string)
	if ps.step != "menu" || len(pw) < 16 || made["admin"] != false {
		t.Fatalf("after the form: step %q, sent %v", ps.step, made)
	}
	if v := a.frame(); !strings.Contains(v, pw) || !strings.Contains(v, "Give this password to @bob:example.org") || !strings.Contains(v, "2 people") {
		t.Errorf("the new password isn't shown:\n%s", v)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.cur().name() != "Home" {
		t.Errorf("esc from People went to %s", a.cur().name())
	}
}

// quick runs cmd and what it batches, keeping the messages that come at
// once: ticks and blinks, which wait, are left out.
func quick(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case m := <-ch:
		if b, ok := m.(tea.BatchMsg); ok {
			var out []tea.Msg
			for _, c := range b {
				out = append(out, quick(c)...)
			}
			return out
		}
		if _, tick := m.(spinner.TickMsg); m == nil || tick {
			return nil
		}
		return []tea.Msg{m}
	case <-time.After(20 * time.Millisecond):
		return nil
	}
}
