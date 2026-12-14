package ui

import (
	"fmt"
	"interzone/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// ctrl+k finds people and rooms Users and Rooms loaded, and enter opens the
// screen narrowed to the one picked.
func TestGotoFindsPeopleAndRooms(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.cfg.PlaybookDir = t.TempDir() // installed: the menu opens Users and Rooms
	vars := filepath.Join(a.cfg.PlaybookDir, "inventory", "host_vars", a.cfg.HostName(), "vars.yml")
	if os.MkdirAll(filepath.Dir(vars), 0o700) != nil || os.WriteFile(vars, nil, 0o600) != nil {
		t.Fatal("no vars.yml")
	}
	openUsers(a)
	openRooms(a)
	a.jump(a.index("Manage"))
	find := func(q string) {
		a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		for _, r := range q {
			a.Update(runes(string(r)))
		}
	}
	find("liddell")
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "Person › Alice Liddell  @alice:example.org") {
		t.Fatalf("no person:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	us, ok := a.cur().(*usersScreen)
	if !ok || us.search.Value() != "@alice:example.org" || len(us.rows()) != 1 {
		t.Fatalf("at %s", a.cur().name())
	}
	find("matrix hq")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	rs, ok := a.cur().(*roomsScreen)
	if !ok || len(rs.list) != 1 || rs.list[0].Name != "Matrix HQ" {
		t.Fatalf("at %s", a.cur().name())
	}
	// An action on one: done there, asking first as its key does.
	find("deactivate liddell")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if us := a.cur().(*usersScreen); us.mode != usersConfirm || us.op.user != "@alice:example.org" {
		t.Fatalf("deactivate: mode %v op %+v", us.mode, us.op)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	find("block matrix hq")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if rs := a.cur().(*roomsScreen); rs.confirm != "block" {
		t.Fatalf("block: confirm %q", rs.confirm)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	find("users new person")
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if us := a.cur().(*usersScreen); us.mode != usersNew {
		t.Fatalf("new person: mode %v", us.mode)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	// With nothing typed, the box lists screens and what was gone to, not everyone.
	a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if f := ansi.Strip(a.frame()); strings.Contains(f, "Person › Bob") || !strings.Contains(f, "Person › Alice") {
		t.Errorf("before typing:\n%s", f)
	}
}

// A change left running on another screen shows at the panel's foot;
// ctrl+e goes back to it, and its end is told on the status line.
func TestChangeElsewhere(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	_ = rs.do("2 rooms blocked", nil) // the command isn't run
	a.jump(a.index("Users"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "Rooms is making a change  0:00") {
		t.Fatalf("no change line:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if a.cur().name() != "Rooms" {
		t.Fatalf("ctrl+e went to %s", a.cur().name())
	}
	a.jump(a.index("Users"))
	a.Update(roomOpMsg{info: "2 rooms blocked"})
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "✓ Rooms: 2 rooms blocked") || strings.Contains(f, "making a change") {
		t.Fatalf("no ending:\n%s", f)
	}
}

// alt+s lists the servers with a number each; picking one switches, and
// switching back returns to the screen and tabs left there.
func TestServerSwitcher(t *testing.T) {
	a := demoApp(t, 120, 36)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_HEALTH", "off")
	installed := func(c *config.Config) {
		c.PlaybookDir = t.TempDir()
		vars := filepath.Join(c.PlaybookDir, "inventory", "host_vars", c.HostName(), "vars.yml")
		_ = os.MkdirAll(filepath.Dir(vars), 0o700)
		_ = os.WriteFile(vars, nil, 0o600)
	}
	installed(a.cfg)
	_ = a.cfg.Save()
	other := config.Default()
	other.Domain = "other.org"
	installed(other)
	_ = config.SetActive("other")
	_ = other.Save()
	_ = config.SetActive(config.DefaultProfile)

	a.jump(a.index("Users"))
	a.jump(a.index("Rooms"))
	a.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "Switch server") || !strings.Contains(f, "2 ○ other  other.org") {
		t.Fatalf("switcher:\n%s", f)
	}
	a.Update(runes("2"))
	if config.Active() != "other" || a.cur().name() != "Manage" || len(a.tabs) != 0 {
		t.Fatalf("on %s at %s, tabs %v", config.Active(), a.cur().name(), a.tabs)
	}
	a.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
	a.Update(runes("1"))
	if config.Active() != config.DefaultProfile || a.cur().name() != "Rooms" || strings.Join(a.tabs, ",") != "Users,Rooms" {
		t.Fatalf("back on %s at %s, tabs %v", config.Active(), a.cur().name(), a.tabs)
	}
}

// alt+← goes back through the screens shown, each as it was left.
func TestRetrace(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	a.cur().(*usersScreen).cursor = 3
	openRooms(a)
	a.jump(a.index("Federations"))
	back := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	a.Update(back)
	if a.cur().name() != "Rooms" {
		t.Fatalf("first alt+← at %s", a.cur().name())
	}
	a.Update(back)
	if us, ok := a.cur().(*usersScreen); !ok || us.cursor != 3 {
		t.Fatalf("second alt+← at %s", a.cur().name())
	}
}

// Deleting a room waits, counting down on the status line; ctrl+z calls it
// off, and left alone it goes ahead.
func TestHeldChange(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	del := func() {
		rs.cursor = 0
		a.Update(runes("x"))
		for _, r := range "delete" {
			a.Update(runes(string(r)))
		}
		a.Update(formDoneMsg{})
	}
	del()
	if f := ansi.Strip(a.frame()); held == nil || !strings.Contains(f, "Deleting "+rs.list[0].Title()+" in 5s · ctrl+z calls it off") || rs.busy {
		t.Fatalf("not held:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if f := ansi.Strip(a.frame()); held != nil || !strings.Contains(f, "✓ called off: Deleting") {
		t.Fatalf("not called off:\n%s", f)
	}
	del()
	held.at = time.Now() // its time is up
	a.Update(heldMsg{held.id})
	if held != nil || !rs.busy {
		t.Fatalf("didn't go ahead: held %v, busy %v", held, rs.busy)
	}
}

// Sort orders, filters and pictures come back after a restart.
func TestViewPrefsKept(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	us.sortBy, us.filter = 2, 1
	openRooms(a) // leaving Users keeps its settings
	rs := a.cur().(*roomsScreen)
	rs.sortBy, rs.shape, rs.care = 3, 4, true
	a.jump(a.index("Manage"))

	us2, rs2 := newUsersScreen(), newRoomsScreen() // as after a restart
	us2.enter(a.cfg)
	rs2.enter(a.cfg)
	if us2.sortBy != 2 || us2.filter != 1 || rs2.sortBy != 3 || rs2.shape != 4 || !rs2.care {
		t.Fatalf("users %d/%d, rooms %d/%d/%v", us2.sortBy, us2.filter, rs2.sortBy, rs2.shape, rs2.care)
	}
}

// A screen's tip goes once its key is used, or after a few visits.
func TestTipsFade(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	if !strings.Contains(ansi.Strip(a.frame()), "✦ g shows the rooms") {
		t.Fatal("no tip on Rooms")
	}
	a.Update(runes("g"))
	if strings.Contains(ansi.Strip(a.frame()), "✦") {
		t.Error("the tip stayed after g")
	}
	for range tipVisits + 1 {
		a.jump(a.index("Federations"))
		a.jump(a.index("Manage"))
	}
	a.jump(a.index("Federations"))
	if strings.Contains(ansi.Strip(a.frame()), "✦") {
		t.Error("the tip stayed past its visits")
	}
}

// A recipe keeps the keys pressed while it's recorded, and presses them
// again from ctrl+k, stopping at a form.
func TestRecipe(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	pick := func(q string) {
		a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		for _, r := range q {
			a.Update(runes(string(r)))
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	pick("record a recipe")
	if !strings.Contains(ansi.Strip(a.frame()), "recording a recipe") {
		t.Fatal("no recording line")
	}
	a.Update(runes("j"))
	a.Update(runes("h")) // a form: the recipe stops there
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	pick("clean")
	if r := loadRecipes()["clean"]; len(r) != 3 || a.recording != nil {
		t.Fatalf("saved %v", r)
	}
	rs.cursor = 0
	pick("recipe clean")
	if rs.cursor != 1 || rs.form == nil || !strings.Contains(ansi.Strip(a.frame()), "stopped at a form") {
		t.Errorf("ran: row %d, form %v", rs.cursor, rs.form != nil)
	}
}

// ctrl+k opens on what's gone to most, marked; typing searches as before.
func TestGotoRemembers(t *testing.T) {
	a := demoApp(t, 120, 36)
	pick := func(q string) {
		a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		for _, r := range q {
			a.Update(runes(string(r)))
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	pick("spaces")
	pick("spaces")
	pick("reports")
	a.openGoto()
	ms := a.gotoMatches()
	if len(ms) < 2 || !strings.HasSuffix(ms[0].label, "Spaces") || !strings.HasSuffix(ms[1].label, "Reports") || ms[0].dot == "" {
		t.Fatalf("opens on %q, %q", ms[0].label, ms[1].label)
	}
	n := 0
	for _, e := range ms {
		if strings.HasSuffix(e.label, "Spaces") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Spaces listed %d times", n)
	}
}

// * pins the person under the cursor, N notes on them: the row is
// starred, the card shows the note, Overview and ctrl+k lead with the pin.
func TestPinsAndNotes(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	r, _ := us.current()
	id := r.u.ID
	a.Update(runes("*"))
	if !marksHere()[id].Pin || !strings.Contains(ansi.Strip(a.frame()), "★") {
		t.Fatal("not pinned")
	}
	a.Update(runes("N"))
	for _, c := range "warned twice" {
		a.Update(runes(string(c)))
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.gotoOpen || !strings.Contains(ansi.Strip(a.frame()), "✎ warned twice") {
		t.Fatalf("no note on the card:\n%s", ansi.Strip(a.frame()))
	}
	a.jump(a.index("Manage"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "★ Pinned "+userName(r.u)) {
		t.Errorf("Overview:\n%s", f)
	}
	a.openGoto()
	if ms := a.gotoMatches(); len(ms) == 0 || ms[0].user != id {
		t.Errorf("ctrl+k leads with %+v", ms[0])
	}
	a.gotoOpen = false
	openUsers(a)
	a.Update(runes("*"))
	if _, ok := marksHere()[id]; !ok || marksHere()[id].Pin {
		t.Error("unpinning dropped the note or kept the pin")
	}
}

// Y copies the row as a matrix.to link, then Markdown, then CSV.
func TestCopyAs(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	r, _ := us.current()
	want := []string{"https://matrix.to/#/" + r.u.ID, "[" + userName(r.u) + "](https://matrix.to/#/" + r.u.ID + ")", "name,"}
	for i, w := range want {
		cmd, ok := a.copyAs()
		if !ok || cmd == nil {
			t.Fatalf("press %d copied nothing", i)
		}
		got := fmt.Sprint(cmd())
		if !strings.Contains(got, w) {
			t.Errorf("press %d: %q, want %q", i, got, w)
		}
	}
	if !strings.Contains(fmt.Sprint(must(a.copyAs())), "matrix.to") {
		t.Error("didn't come round again")
	}
}

func must(c tea.Cmd, _ bool) tea.Msg { return c() }

// A click on a figure atop Users filters or sorts the list by it; on
// the same figure again, back to everyone.
func TestClickFigure(t *testing.T) {
	a := demoApp(t, 140, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	click := func(id string) {
		x, y, ok := zoneAt(a, id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		deliver(a, tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 1, Y: y})
	}
	click("ustat:f:admins")
	if userFilters[us.filter] != "admins" {
		t.Fatalf("filter %q", userFilters[us.filter])
	}
	for _, r := range us.rows() {
		if r.u != nil && !r.u.Admin {
			t.Errorf("%s shown", r.u.ID)
		}
	}
	click("ustat:f:admins")
	if us.filter != 0 {
		t.Errorf("again: filter %q", userFilters[us.filter])
	}
	click("ustat:o:media")
	if userSorts[us.sortBy] != "media" {
		t.Errorf("sort %q", userSorts[us.sortBy])
	}
}

// With room for it, ctrl+k shows the picked person's card beside the
// matches, as Users does.
func TestGotoPreview(t *testing.T) {
	a := demoApp(t, 170, 40)
	a.cfg.PlaybookDir = t.TempDir()
	vars := filepath.Join(a.cfg.PlaybookDir, "inventory", "host_vars", a.cfg.HostName(), "vars.yml")
	if os.MkdirAll(filepath.Dir(vars), 0o700) != nil || os.WriteFile(vars, nil, 0o600) != nil {
		t.Fatal("no vars.yml")
	}
	openUsers(a)
	a.jump(a.index("Manage"))
	a.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	for _, r := range "liddell" {
		a.Update(runes(string(r)))
	}
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "Person › Alice Liddell") || !strings.Contains(f, "Last seen") || !strings.Contains(f, "enter shows more there.") {
		t.Fatalf("no card beside the matches:\n%s", f)
	}
}
