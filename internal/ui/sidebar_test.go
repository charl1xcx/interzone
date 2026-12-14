package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
)

// Opening one section of the menu leaves the others as they were.
func TestSectionsFoldAlone(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.sideClick("side:head:manage")
	a.sideClick("side:head:setup")
	if !a.sideOpen[sideManage] || !a.sideOpen[sideSetup] {
		t.Fatalf("opening Setup closed Manage: %v", a.sideOpen)
	}
	a.sideClick("side:head:setup")
	if a.sideOpen[sideSetup] || !a.sideOpen[sideManage] {
		t.Fatalf("closing Setup should leave Manage open: %v", a.sideOpen)
	}
	view := ansi.Strip(a.frame())
	if !strings.Contains(view, "Overview") || strings.Contains(view, "Homeserver") {
		t.Errorf("menu doesn't match the folds:\n%s", view)
	}
	a.sideClick("side:group:safety")
	if strings.Contains(ansi.Strip(a.frame()), "Roll back") {
		t.Error("Safety didn't fold")
	}
	if got, shut := loadSideOpen(); !got[sideManage] || got[sideSetup] || !shut["safety"] || shut["community"] {
		t.Errorf("folds weren't kept: %v %v", got, shut)
	}

	// Going to a screen opens its section and nothing else changes.
	a.jump(a.index("Mirrors"))
	if !a.sideOpen[sideTools] || !a.sideOpen[sideManage] || a.sideOpen[sideSetup] {
		t.Errorf("after going to Mirrors: %v", a.sideOpen)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.cur().name() != "Welcome" {
		t.Errorf("esc from Mirrors led to %s", a.cur().name())
	}
}

func TestThemeCycles(t *testing.T) {
	demoApp(t, 120, 36)
	defer applyTheme(themes[0])
	for range themes {
		before := themeName
		cycleTheme()
		if themeName == before {
			t.Fatalf("ctrl+y stayed on %s", before)
		}
	}
	if themeName != themes[0].name {
		t.Errorf("a full cycle ends on %s", themeName)
	}
	if _, err := os.Stat(themeFile()); err == nil {
		t.Error("the default theme should leave no file behind")
	}
	cycleTheme()
	b, _ := os.ReadFile(themeFile())
	applyTheme(themes[0])
	loadTheme()
	if themeName != strings.TrimSpace(string(b)) {
		t.Errorf("saved %q, loaded %s", b, themeName)
	}
}

// Synapse comes with MAS on a new server, and MAS can be unticked.
func TestMASByDefault(t *testing.T) {
	if !config.Fresh().Components["mas"] {
		t.Fatal("a fresh setup should have MAS")
	}
	a := demoApp(t, 120, 36)
	a.cfg.Homeserver = "tuwunel"
	delete(a.cfg.Components, "mas")
	hs := a.screens[a.index("Homeserver")].(*homeserverScreen)
	a.jump(a.index("Homeserver"))
	hs.hs = 0 // Synapse
	hs.leave(a.cfg)
	if !a.cfg.Components["mas"] {
		t.Error("switching to Synapse should tick MAS")
	}
	a.cfg.Components["mas"] = false // unticked on Components
	hs.leave(a.cfg)
	if a.cfg.Components["mas"] {
		t.Error("staying on Synapse brought MAS back after it was unticked")
	}
}

// A left click on a menu entry opens it; other buttons don't.
func TestClick(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.sideOpen[sideManage] = true
	a.cfg.APIOnly, a.cfg.APIBase = true, "https://matrix.example.org" // Manage opens without an install
	a.frame()
	x, y, _ := zoneAt(a, "side:manage:Users#")
	a.Update(tea.MouseClickMsg{Button: tea.MouseRight, X: x, Y: y})
	if a.cur().name() == "Users" {
		t.Error("a right click opened Users")
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if a.cur().name() != "Users" {
		t.Errorf("clicking Users opened %s", a.cur().name())
	}
}

// The wheel scrolls the sidebar when it's taller than the window, and
// going somewhere brings it back to where you are.
func TestSidebarWheel(t *testing.T) {
	a := demoApp(t, 120, 24)
	a.jump(a.index("Manage"))
	a.sideOpen[sideManage], a.sideOpen[sideTools] = true, true
	if !strings.Contains(ansi.Strip(a.frame()), "Overview") {
		t.Fatal("Overview isn't shown at first")
	}
	x, y, ok := zoneAt(a, "side:manage:Users")
	if !ok {
		t.Fatal("Users isn't in the sidebar")
	}
	for range 10 {
		deliver(a, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: x, Y: y})
	}
	if v := ansi.Strip(a.frame()); strings.Contains(v, "Overview") || !strings.Contains(v, "Host for IPFS") || !strings.Contains(v, "▲ more") {
		t.Errorf("the wheel didn't scroll to the end:\n%s", v)
	}
	a.jump(a.index("Users"))
	if !strings.Contains(ansi.Strip(a.frame()), "@ Users") {
		t.Error("going to Users didn't bring the sidebar back to it")
	}
}

// A screen's news dot sits on its row, inside the sidebar, however long
// the name: past the edge it wrapped, and only the dot took clicks.
func TestNewsDotFits(t *testing.T) {
	a := demoApp(t, 171, 39)
	a.jump(a.index("Manage"))
	for _, m := range manageMenu {
		arrived[m.screen] = true
	}
	t.Cleanup(func() { clear(arrived) })
	lines, _ := a.menuLines(sidebarW - 4)
	for _, l := range lines {
		if w := lipgloss.Width(l); w > sidebarW-4 {
			t.Errorf("%d wide, past %d: %q", w, sidebarW-4, ansi.Strip(l))
		}
	}
}
