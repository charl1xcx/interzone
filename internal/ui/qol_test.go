package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// clip is what a command puts on the clipboard, "" if it doesn't.
func clip(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	m := cmd()
	if b, ok := m.(tea.BatchMsg); ok {
		for _, c := range b {
			if s := clip(c); s != "" {
				return s
			}
		}
		return ""
	}
	if fmt.Sprintf("%T", m) == "tea.setClipboardMsg" {
		return fmt.Sprint(m)
	}
	return ""
}

// alt+← then alt+→ comes back; a new way taken forgets what was ahead.
func TestForward(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.Update(gotoMsg("Manage"))
	a.Update(gotoMsg("Logs"))
	a.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if a.cur().name() != "Manage" {
		t.Fatalf("alt+← went to %s", a.cur().name())
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if a.cur().name() != "Logs" {
		t.Fatalf("alt+→ went to %s", a.cur().name())
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	a.Update(gotoMsg("Audit"))
	a.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if a.cur().name() != "Audit" {
		t.Errorf("alt+→ after a new way went to %s", a.cur().name())
	}
}

// y copies the selected row's ID on a list; alt+c the screen as text.
func TestCopy(t *testing.T) {
	a := demoApp(t, 150, 48)
	openFederations(a)
	want := a.cur().(*fedScreen).selectedID()
	_, cmd := a.Update(runes("y"))
	if got := clip(cmd); want == "" || got != want {
		t.Errorf("y copied %q, want %q", got, want)
	}
	_, cmd = a.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
	if got := clip(cmd); !strings.Contains(got, want) || strings.Contains(got, "\x1b") {
		t.Errorf("alt+c copied:\n%s", got)
	}
}

// The title names the server and how it is; a run that ends while the
// terminal is away rings, and not while it's looked at.
func TestTitleAndRunEnd(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.health = &deploy.Health{Up: true, CertLeft: 5 * 24 * time.Hour}
	if got := a.windowTitle(); got != "interzone · example.org · ● cert 5d" {
		t.Errorf("title %q", got)
	}
	d := a.deployer()
	d.running, d.started = true, time.Now().Add(-time.Minute)
	a.runEnded()
	d.running = false
	if a.runEnded() != nil {
		t.Error("rang while looked at")
	}
	a.Update(tea.BlurMsg{})
	d.running = true
	a.runEnded()
	d.running = false
	cmd := a.runEnded()
	if cmd == nil {
		t.Fatal("didn't ring while away")
	}
	if raw := fmt.Sprint(cmd()); !strings.Contains(raw, "\a") || !strings.Contains(raw, "]777;notify;interzone;") {
		t.Errorf("rang %q", raw)
	}
}
