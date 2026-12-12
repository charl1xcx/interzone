package ui

import (
	"context"
	"fmt"
	"interzone/internal/config"
	"interzone/internal/deploy"
	"reflect"
	"slices"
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
	run := runner(a)
	run(simpleMsg{to: "People", gen: ps.gen, data: list})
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
		// A batch, or a sequence (its type isn't exported): run each.
		if v := reflect.ValueOf(m); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
			var out []tea.Msg
			for i := range v.Len() {
				out = append(out, quick(v.Index(i).Interface().(tea.Cmd))...)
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

// runner delivers messages to a, and the quick ones their commands bring.
func runner(a *App) func(...tea.Msg) {
	var run func(msgs ...tea.Msg)
	run = func(msgs ...tea.Msg) {
		for _, m := range msgs {
			_, cmd := a.Update(m)
			run(quick(cmd)...)
		}
	}
	return run
}

// Rooms stops people joining a room, and deletes one only once the word
// is typed.
func TestSimpleRooms(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.cfg.APIOnly, a.simple = true, true
	rooms := []deploy.Room{{ID: "!a:example.org", Name: "Small", Members: 2}, {ID: "!b:example.org", Name: "Big", Members: 40}}
	var blocked, deleted string
	listRooms = func(context.Context, *config.Config, *deploy.AdminLogin) ([]deploy.Room, error) {
		return slices.Clone(rooms), nil
	}
	blockRoom = func(_ context.Context, _ *config.Config, _ *deploy.AdminLogin, id string, block bool) error {
		blocked = fmt.Sprintf("%s %v", id, block)
		return nil
	}
	deleteRoom = func(_ context.Context, _ *config.Config, _ *deploy.AdminLogin, id string) error {
		deleted = id
		return nil
	}
	defer func() { listRooms, blockRoom, deleteRoom = deploy.ListRooms, deploy.BlockRoom, deploy.DeleteRoom }()
	run := runner(a)
	_, cmd := a.Update(gotoMsg("RoomsSimple"))
	run(quick(cmd)...)
	if v := a.frame(); !strings.Contains(v, "There are 2 rooms") || strings.Index(v, "Big · 40 people") > strings.Index(v, "Small · 2 people") {
		t.Fatalf("rooms not listed biggest first:\n%s", v)
	}
	enter, down := tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyDown}
	run(enter, enter, tea.KeyPressMsg{Code: tea.KeyLeft}, enter) // stop people joining Big: yes
	if blocked != "!b:example.org true" {
		t.Errorf("blocked %q", blocked)
	}
	run(down, enter, down, enter, tea.PasteMsg{Content: "nope"}, enter) // delete Small, the word wrong
	if deleted != "" {
		t.Fatalf("deleted %s without the word", deleted)
	}
	for range 4 {
		run(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	run(tea.PasteMsg{Content: "delete"}, enter) // a pasted word isn't the delete key
	if deleted != "!a:example.org" {
		t.Errorf("deleted %q", deleted)
	}
}
