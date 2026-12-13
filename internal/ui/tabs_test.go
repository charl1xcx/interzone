package ui

import (
	"interzone/internal/config"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Manage screens opened get tabs: alt+N goes back to one, ctrl+w closes
// the one shown, and the last closed goes back to Manage.
func TestTabs(t *testing.T) {
	a := demoApp(t, 120, 36)
	for _, name := range []string{"Users", "Rooms", "Users"} {
		a.jump(a.index(name))
	}
	if got := strings.Join(a.tabs, ","); got != "Users,Rooms" {
		t.Fatalf("tabs %s", got)
	}
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "1 Users  │  2 Rooms") {
		t.Fatalf("no tab strip:\n%s", v)
	}
	key := func(k tea.KeyPressMsg) { a.Update(k) }
	key(tea.KeyPressMsg{Code: '2', Mod: tea.ModAlt})
	if a.cur().name() != "Rooms" {
		t.Fatalf("alt+2 went to %s", a.cur().name())
	}
	key(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if a.cur().name() != "Users" || len(a.tabs) != 1 {
		t.Fatalf("ctrl+w: at %s, tabs %v", a.cur().name(), a.tabs)
	}
	if strings.Contains(ansi.Strip(a.frame()), "1 Users") {
		t.Error("a strip for one tab")
	}
	key(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if a.cur().name() != "Manage" || len(a.tabs) != 0 {
		t.Errorf("last ctrl+w: at %s, tabs %v", a.cur().name(), a.tabs)
	}
}

// The tabs are one server's screens: switching servers starts with none.
func TestTabsClearOnSwitch(t *testing.T) {
	a := demoApp(t, 120, 36)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a.jump(a.index("Users"))
	a.jump(a.index("Rooms"))
	c := config.Default()
	c.Domain = "other.org"
	a.switchServer(switchServerMsg{name: "other", cfg: c})
	if len(a.tabs) != 0 || strings.Contains(ansi.Strip(a.frame()), "2 Rooms") {
		t.Fatalf("tabs %v after switching", a.tabs)
	}
}
