package ui

import (
	"errors"
	"interzone/internal/config"
	"interzone/internal/deploy"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/catalog"
)

// The bottom bar's buttons are the keys they stand for.
func TestCompactBar(t *testing.T) {
	a := demoApp(t, 48, 20)
	a.jump(a.index("Server"))
	bar := ansi.Strip(a.compactBar(48))
	for _, want := range []string{"‹ back", "≡ menu", "next ›", "⋯"} {
		if !strings.Contains(bar, want) {
			t.Errorf("bar has no %q: %q", want, bar)
		}
	}
	a.tap([]string{"key:esc"})
	if a.cur().name() != "Welcome" {
		t.Errorf("‹ back led to %s", a.cur().name())
	}
	a.tap([]string{"app:menu"})
	if !a.menuOpen {
		t.Fatal("≡ menu didn't open the menu")
	}
	if bar := ansi.Strip(a.compactBar(48)); !strings.Contains(bar, "✕ close") {
		t.Errorf("an open menu's bar should only close it: %q", bar)
	}
	a.tap([]string{"key:esc"})
	if a.menuOpen {
		t.Error("✕ close left the menu open")
	}
}

// A row of the ⋯ sheet presses its key and puts the sheet away.
func TestSheetRunsKey(t *testing.T) {
	a := demoApp(t, 48, 20)
	a.jump(a.index("Manage"))
	a.tap([]string{"app:sheet"})
	if !a.sheetOpen {
		t.Fatal("⋯ didn't open the sheet")
	}
	view := ansi.Strip(a.frame())
	if !strings.Contains(view, "ctrl+l") || strings.Contains(view, "Update the server") {
		t.Errorf("the sheet should cover the screen and list the keys:\n%s", view)
	}
	before := a.layoutName()
	a.tap([]string{"key:ctrl+l"})
	if a.sheetOpen {
		t.Error("the sheet stayed open")
	}
	if a.layoutName() == before {
		t.Errorf("tapping ctrl+l left the layout on %s", before)
	}
}

// With the keyboard up, a form shows the field being typed in and a line
// for each of the others.
func TestTightForm(t *testing.T) {
	a := demoApp(t, 48, 20)
	a.jump(a.index("Server"))
	view := ansi.Strip(a.frame())
	if !strings.Contains(view, "› example.org") {
		t.Errorf("the focused field isn't shown in full:\n%s", view)
	}
	if !strings.Contains(view, "Install where?  This machine") {
		t.Errorf("the other fields should be one line each:\n%s", view)
	}
	if n := len(strings.Split(view, "\n")); n > 20 {
		t.Errorf("%d lines on a 20-line screen", n)
	}
}

// The compact menu's tiles go where the sidebar's entries do, and the
// menu scrolls when it's taller than the screen.
func TestMenuTiles(t *testing.T) {
	a := demoApp(t, 48, 20)
	a.jump(a.index("Manage"))
	a.tap([]string{"app:menu"})
	view := ansi.Strip(a.frame())
	if !strings.Contains(view, "@  Users") || !strings.Contains(view, "▾ Community") || !strings.Contains(view, "▼ more below") {
		t.Fatalf("expected Manage's tiles and a scroll hint:\n%s", view)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if a.frame(); a.menuTop == 0 || a.menuSel != "app:theme" {
		t.Errorf("the menu didn't scroll to the selection (top %d, selected %q)", a.menuTop, a.menuSel)
	}
	a.tap([]string{"side:mirrors:1"})
	if a.menuOpen || a.cur().name() != "Mirrors" {
		t.Errorf("the Mirrors tile led to %s (menu open: %v)", a.cur().name(), a.menuOpen)
	}
}

// A preset's components are grouped by category, in the catalog's order.
func TestPresetGroups(t *testing.T) {
	var p catalog.Preset
	for _, x := range catalog.Presets {
		if x.ID == "family" {
			p = x
		}
	}
	n := 0
	for _, g := range presetGroups(p) {
		n += len(g.items)
		if g.label == "" {
			t.Errorf("a group without a label: %v", g.items)
		}
	}
	if n != len(p.Components) {
		t.Errorf("%d of %d components grouped", n, len(p.Components))
	}
}

// The menu works from the keyboard: ctrl+b, the arrows, enter.
func TestMenuKeys(t *testing.T) {
	key := func(a *App, k tea.KeyPressMsg) { a.Update(k) }

	a := demoApp(t, 120, 36) // wide: the keys go to the sidebar
	a.jump(a.index("Manage"))
	key(a, tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !a.sideFocus || a.menuSel != "side:manage:Manage" {
		t.Fatalf("ctrl+b: focus %v, selected %q", a.sideFocus, a.menuSel)
	}
	if !strings.Contains(ansi.Strip(a.frame()), "esc back to Manage") {
		t.Error("the footer doesn't show the menu's keys")
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyDown}) // the Community heading, then Users
	key(a, tea.KeyPressMsg{Code: tea.KeyDown})
	if a.menuSel != "side:manage:Users" {
		t.Errorf("↓↓ selected %q", a.menuSel)
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyLeft}) // to the group's heading, then fold it
	key(a, tea.KeyPressMsg{Code: tea.KeyLeft})
	if a.menuSel != "side:group:community" || !a.groupShut["community"] {
		t.Errorf("←←: selected %q, Community shut %v", a.menuSel, a.groupShut["community"])
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyRight})
	if a.groupShut["community"] {
		t.Error("→ didn't unfold Community")
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyLeft}) // fold it, to the section's heading, fold that
	key(a, tea.KeyPressMsg{Code: tea.KeyLeft})
	key(a, tea.KeyPressMsg{Code: tea.KeyLeft})
	if a.menuSel != "side:head:manage" || a.sideOpen[sideManage] {
		t.Errorf("←←: selected %q, Manage open %v", a.menuSel, a.sideOpen[sideManage])
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyRight})
	if !a.sideOpen[sideManage] {
		t.Error("→ didn't unfold Manage")
	}
	a.menuSel = "side:mirrors:1"
	a.sideOpen[sideTools] = true
	key(a, tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.sideFocus || a.cur().name() != "Mirrors" {
		t.Errorf("enter led to %s (focus %v)", a.cur().name(), a.sideFocus)
	}
	key(a, tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	key(a, tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.sideFocus || a.cur().name() != "Mirrors" {
		t.Errorf("esc should only leave the menu (on %s, focus %v)", a.cur().name(), a.sideFocus)
	}

	a = demoApp(t, 46, 40) // compact: the tiles, two across
	a.jump(a.index("Manage"))
	key(a, tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	a.frame()
	if !a.menuOpen || a.menuSel != "side:manage:Manage" {
		t.Fatalf("ctrl+b: open %v, selected %q", a.menuOpen, a.menuSel)
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyDown})
	key(a, tea.KeyPressMsg{Code: tea.KeyDown})
	key(a, tea.KeyPressMsg{Code: tea.KeyRight})
	if a.menuSel != "side:manage:Rooms" {
		t.Errorf("↓↓→ selected %q, want the tile beside Users", a.menuSel)
	}
	key(a, tea.KeyPressMsg{Code: tea.KeyDown})
	if a.menuSel != "side:manage:Reports" {
		t.Errorf("↓ selected %q, want the tile under them", a.menuSel)
	}
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "›  Reports") {
		t.Errorf("the selected tile isn't marked:\n%s", v)
	}
}

// ? lists every key, Manage's action shortcuts too, and any key closes it.
func TestQuestionMarkSheet(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Manage"))
	a.Update(runes("?"))
	view := ansi.Strip(a.frame())
	if !a.sheetOpen || !strings.Contains(view, "Anywhere") || !strings.Contains(view, "Vacuum the database") {
		t.Fatalf("? should list the keys:\n%s", view)
	}
	a.Update(runes("x"))
	if a.sheetOpen {
		t.Error("a key left the sheet open")
	}
}

// A screen with something new has a dot in the sidebar's margin, until
// it's the one open.
func TestSidebarNews(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.jump(a.index("Federations"))
	a.cur().(*fedScreen).fresh = map[string]bool{"home.example.fi": true}
	a.jump(a.index("Users"))
	dot := func(label string) bool {
		for _, l := range strings.Split(ansi.Strip(a.frame()), "\n") {
			if side, _, _ := strings.Cut(l, "│"); strings.Contains(side, label) {
				return strings.HasSuffix(strings.TrimRight(side, " "), "•")
			}
		}
		return false
	}
	if !dot("Federations") || dot("Users") {
		t.Error("the dot isn't on Federations alone")
	}
	a.jump(a.index("Federations"))
	if dot("Federations") {
		t.Error("the dot stays while Federations is open")
	}
	// Reports: a dot for reports not yet seen, gone once Reports is looked at.
	rs := a.screens[a.index("Reports")].(*reportsScreen)
	rs.all, rs.loaded = []deploy.Report{{ID: 3}}, true
	if !dot("Reports") {
		t.Error("no dot for a new report")
	}
	a.jump(a.index("Reports"))
	a.frame()
	a.jump(a.index("Users"))
	if dot("Reports") {
		t.Error("the dot stays for reports already seen")
	}
	rs.all = append(rs.all, deploy.Report{ID: 4})
	if !dot("Reports") {
		t.Error("no dot for a report after those seen")
	}
	// Rooms: a load that ends while Users shows dots it, until it's opened.
	clear(arrived)
	a.Update(roomsMsg{server: config.Active(), err: errors.New("x")})
	if !dot("Rooms") {
		t.Error("no dot for a load that ended elsewhere")
	}
	a.jump(a.index("Rooms"))
	a.frame()
	a.jump(a.index("Users"))
	if dot("Rooms") {
		t.Error("the dot stays once Rooms was seen")
	}
}

// | shows the last screen beside this one, its clicks taken out, and
// | again closes it.
func TestSplit(t *testing.T) {
	a := demoApp(t, 190, 40)
	openUsers(a)
	openRooms(a)
	a.Update(runes("|"))
	f := ansi.Strip(a.frame())
	if !a.split || !strings.Contains(f, "Alice Liddell") || !strings.Contains(f, "Matrix HQ") {
		t.Fatalf("Users isn't beside Rooms:\n%s", f)
	}
	for _, id := range marked {
		if strings.HasPrefix(id, "user:") || strings.HasPrefix(id, "row:") {
			if z := zone.Get(id); z != nil && !z.IsZero() && z.StartX > 190/2+10 {
				t.Errorf("the right side has a click: %s", id)
			}
		}
	}
	a.Update(runes("|"))
	if f := ansi.Strip(a.frame()); strings.Contains(f, "Alice Liddell") {
		t.Error("| didn't close it")
	}
}
