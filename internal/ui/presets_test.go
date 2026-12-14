package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/catalog"
	"interzone/internal/config"
)

// press sends keys and runs what they return, as the program would.
func press(a *App, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		deliver(a, k)
	}
}

func deliver(a *App, msg tea.Msg) {
	_, cmd := a.Update(msg)
	for _, m := range flatten(cmd) {
		deliver(a, m)
	}
}

// flatten runs cmd and the commands it batches, skipping ticks and the like
// that would wait.
func flatten(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch m := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range m {
			out = append(out, flatten(c)...)
		}
		return out
	case noteMsg, navMsg, formDoneMsg, gotoMsg, maintainMsg, zoneMsg:
		return []tea.Msg{m}
	}
	return nil
}

// runes is typing s, as a paste of it would come.
func runes(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(s)[0], Text: s} }

var enterMsg = tea.KeyPressMsg{Code: tea.KeyEnter}

// Saving a preset stays on the step, even from the form's last field.
func TestSavePreset(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Components"))
	press(a, runes("p"), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, runes("Mine"), enterMsg, runes("for us"), enterMsg)
	if a.cur().name() != "Components" {
		t.Fatalf("moved on to %s", a.cur().name())
	}
	p, ok := config.PresetNamed("mine")
	if !ok || p.Description != "for us" || !p.Matches(a.cfg) || a.cfg.Preset != p.ID {
		t.Fatalf("saved %+v, %v; config preset %q", p, ok, a.cfg.Preset)
	}
}

// A preset over components picked by hand wants enter twice.
func TestApplyPreset(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Homeserver"))
	hs := a.cur().(*homeserverScreen)
	hs.sel = len(hs.presets) - 1 // Lightweight
	press(a, enterMsg)
	if a.cur().name() != "Homeserver" || a.cfg.Homeserver != "synapse" {
		t.Fatal("replaced the components without asking")
	}
	press(a, enterMsg)
	if a.cur().name() != "Components" || a.cfg.Homeserver != "tuwunel" || !a.cfg.Components["cinny"] || a.cfg.Components["element"] {
		t.Fatalf("on %s with %s %v", a.cur().name(), a.cfg.Homeserver, a.cfg.Components)
	}
	if a.cfg.Preset != catalog.Presets[len(catalog.Presets)-1].ID {
		t.Errorf("preset %q", a.cfg.Preset)
	}
}

// Sable is pointed out among the clients.
func TestSableSuggested(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Components"))
	cs := a.cur().(*componentsScreen)
	for _, c := range catalog.Components {
		if c.ID == "sable" {
			if row := ansi.Strip(cs.row(c, 0, false, 100)); !strings.Contains(row, "suggested") {
				t.Errorf("no suggestion on Sable's row: %q", row)
			}
		}
	}
}

// Manage opens and closes MAS sign-up, and shows the token while it's open.
func TestManageSignup(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.cfg.Components["mas"] = true
	a.jump(a.index("Manage"))
	ms := a.cur().(*manageScreen)
	find := func() manageAction {
		for _, act := range ms.actions() {
			if act.id == "registration" {
				return act
			}
		}
		t.Fatal("no registration action")
		return manageAction{}
	}
	if find().title != "Open registration" {
		t.Fatalf("got %q", find().title)
	}
	a.cfg.Signup = true
	a.cfg.FillGenerated()
	if act := find(); act.title != "Close registration" || !strings.Contains(act.desc, a.cfg.SignupToken) {
		t.Errorf("got %q: %q", act.title, act.desc)
	}
}

// Enter held on a "Type x to confirm" field fills x and goes on; a press
// alone, or presses with a pause between, don't.
func TestHoldToConfirm(t *testing.T) {
	demoApp(t, 80, 24) // the zone manager, for View
	now := time.Unix(1000, 0)
	holdNow = func() time.Time { return now }
	defer func() { holdNow = time.Now }()
	f := newForm(textField("sure", "Type delete to confirm", "", "", ""))
	press := func() bool {
		cmd := f.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		return cmd != nil && fmt.Sprint(cmd()) == fmt.Sprint(formDoneMsg{})
	}
	if press() {
		t.Fatal("one press confirmed")
	}
	if !strings.Contains(ansi.Strip(f.View(80, 10)), "keep holding") {
		t.Error("no progress while held")
	}
	now = now.Add(2 * time.Second) // let go, then press again: starts over
	for range 10 {                 // 0 to 0.9 s
		if press() {
			t.Fatal("confirmed before a second")
		}
		now = now.Add(100 * time.Millisecond)
	}
	if !press() || f.value("sure") != "delete" {
		t.Errorf("a second held didn't confirm: %q", f.value("sure"))
	}
}

// A form's text is kept as it's sent; alt+↑ brings it back, newest
// first, alt+↓ goes forward and past the newest empties the field.
func TestFieldRecall(t *testing.T) {
	demoApp(t, 80, 24)
	send := func(v string) {
		f := newForm(textField("reason", "Reason", "", "", ""))
		for _, r := range v {
			f.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		f.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	send("spam")
	send("abuse")
	f := newForm(textField("reason", "Reason", "", "", ""), textField("sure", "Type delete to confirm", "", "", ""))
	up, down := tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModAlt}, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModAlt}
	f.Update(up)
	if got := f.value("reason"); got != "abuse" {
		t.Fatalf("alt+↑ gave %q", got)
	}
	f.Update(up)
	f.Update(up) // no further back than kept
	if got := f.value("reason"); got != "spam" {
		t.Errorf("second alt+↑ gave %q", got)
	}
	f.Update(down)
	f.Update(down)
	if got := f.value("reason"); got != "" {
		t.Errorf("past the newest: %q", got)
	}
	if _, ok := loadRecall()["sure"]; ok {
		t.Error("a confirm field was kept")
	}
}

// alt+e opens the field in $EDITOR; what it saves comes back.
func TestFieldEditor(t *testing.T) {
	a := demoApp(t, 80, 24)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "sed -i s/draft/final/")
	f := newForm(areaField("notice", "Notice", "the draft text", ""))
	if f.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt}) == nil {
		t.Fatal("alt+e did nothing")
	}
	c, done, err := editorExec(f.current())
	if err != nil {
		t.Fatal(err)
	}
	a.Update(done(c.Run()))
	if got := f.value("notice"); got != "the final text" {
		t.Errorf("got %q", got)
	}
}
