package ui

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// The screen's commands reach Synapse, so these only look at what the keys set up.
func TestRoomsConfirmAndHistory(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.update(runes("x")) // deleting can't be undone: the word is typed
	if rs.confirm != "delete" || rs.form == nil || !strings.Contains(rs.view(100, 30), "Delete Matrix HQ?") {
		t.Fatalf("confirm %q: %q", rs.confirm, rs.view(100, 30))
	}
	rs.update(runes("y"))
	if cmd := rs.deleteRoom(); cmd != nil || rs.err == nil || rs.busy {
		t.Error("y deleted the room")
	}
	rs.form.get("sure").input.SetValue("Delete")
	if cmd := rs.deleteRoom(); cmd == nil || rs.form != nil {
		t.Error("typing delete didn't delete")
	}
	rs.busy = false
	rs.update(tea.KeyPressMsg{Code: tea.KeyDown})
	rs.update(tea.KeyPressMsg{Code: tea.KeyDown})
	rs.update(tea.KeyPressMsg{Code: tea.KeyDown})
	rs.update(runes("b"))
	if !strings.Contains(rs.footer(100), "Unblock free crypto?") {
		t.Errorf("blocked room offers: %q", rs.footer(100))
	}
	if cmd := rs.update(runes("y")); cmd == nil || !rs.busy || rs.confirm != "" {
		t.Error("y didn't unblock")
	}
	rs.busy = false
	rs.update(runes("h"))
	rs.form.get("days").input.SetValue("0")
	if cmd := rs.purge(); cmd != nil || rs.err == nil || rs.form == nil {
		t.Errorf("took 0 days: %v", rs.err)
	}
	rs.form.get("days").input.SetValue("30")
	if cmd := rs.purge(); cmd == nil || rs.form != nil {
		t.Error("30 days didn't purge")
	}
}

// f shows only rooms needing care; X deletes those none of yours are in,
// once delete is typed.
func TestRoomsCare(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.update(runes("f"))
	if len(rs.list) != 2 || rs.list[1].Name != "Old bridge portal" {
		t.Fatalf("needing care: %v", rs.list)
	}
	rs.update(tea.KeyPressMsg{Code: tea.KeyDown})
	if v := rs.view(120, 34); !strings.Contains(v, "none of your people are in it") || !strings.Contains(v, "quiet for") {
		t.Errorf("the card doesn't say why:\n%s", v)
	}
	rs.update(runes("X"))
	if rs.confirm != "abandoned" || !strings.Contains(rs.view(100, 30), "Delete the 1 room none of your people are in?") {
		t.Fatalf("X: %q", rs.view(100, 30))
	}
	if cmd := rs.deleteRoom(); cmd != nil || rs.err == nil {
		t.Error("deleted without the word")
	}
	rs.form.get("sure").input.SetValue("delete")
	if cmd := rs.deleteRoom(); cmd == nil || rs.form != nil {
		t.Error("typing delete didn't delete")
	}
	rs.busy = false
	rs.update(runes("f"))
	if len(rs.list) != 5 {
		t.Errorf("f again shows all: %d", len(rs.list))
	}
}

// Media's changes need the word typed where they can't be undone.
func TestMediaKeys(t *testing.T) {
	a := demoApp(t, 120, 36)
	openMedia(a)
	ms := a.cur().(*mediaScreen)
	ms.update(runes("x"))
	if ms.confirm != "delete" || !strings.Contains(ms.view(100, 30), "Delete the 1203 files @alice:example.org uploaded?") {
		t.Fatalf("x: %q", ms.view(100, 30))
	}
	if cmd := ms.submit(); cmd != nil || ms.err == nil {
		t.Error("deleted without the word")
	}
	ms.form.get("sure").input.SetValue("delete")
	if cmd := ms.submit(); cmd == nil || ms.form != nil {
		t.Error("typing delete didn't delete")
	}
	ms.busy = false
	ms.update(runes("p"))
	ms.form.get("days").input.SetValue("0")
	if cmd := ms.submit(); cmd != nil || ms.err == nil {
		t.Error("took 0 days")
	}
	ms.form.get("days").input.SetValue("60")
	if cmd := ms.submit(); cmd == nil {
		t.Error("clearing cached copies needs no word")
	}
	ms.busy = false
	ms.update(tea.KeyPressMsg{Code: tea.KeyTab})
	ms.update(runes("q"))
	if ms.confirm != "" {
		t.Error("q on a server")
	}
}

// p replays the last day on Live: the maps take the chosen ten minutes'
// rates, [ ] step, space plays, esc goes back to live.
func TestLiveReplay(t *testing.T) {
	a := demoApp(t, 120, 36)
	openLive(a)
	ls := a.cur().(*liveScreen)
	if ls.update(runes("p")) == nil || ls.live.replay == nil || !ls.handlesEsc() {
		t.Fatal("p didn't start reading the day")
	}
	if !strings.Contains(ls.view(120, 34), "reading the last day") {
		t.Error("no word while it reads")
	}
	ip := netip.MustParseAddr("2.176.0.9")
	last := time.Now().Truncate(deploy.ReplayBucket)
	ls.update(replayMsg{to: "Live", server: ls.server, read: &deploy.TrafficRead{Hits: []deploy.Hit{
		{At: last.Add(-time.Hour), IP: ip, Who: "@sara:example.org", N: 300},
		{At: last.Add(-50 * time.Minute), IP: ip, Who: "@sara:example.org", N: 20},
	}}})
	if got := ls.live.rpm(ls.userKey)["@sara:example.org"]; got != 2 {
		t.Errorf("at the last busy bucket sara makes %v a minute, want 2", got)
	}
	ls.update(runes("["))
	if got := ls.live.rpm(ls.userKey)["@sara:example.org"]; got != 30 {
		t.Errorf("a step back sara makes %v a minute, want 30", got)
	}
	if v := ls.view(120, 34); !strings.Contains(v, "⏮ replay") || !strings.Contains(v, "30 a minute") {
		t.Errorf("timeline: %s", v)
	}
	if ls.update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) == nil || !ls.live.replay.playing {
		t.Error("space didn't play")
	}
	n := ls.live.replay.ticks
	ls.update(replayTickMsg{"Live", n})
	if got := ls.live.rpm(ls.userKey)["@sara:example.org"]; got != 2 {
		t.Errorf("playing didn't move on: %v", got)
	}
	ls.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if ls.live.replay != nil {
		t.Error("esc didn't go back to live")
	}
}

// k on Users exposes the admin API from the next Update and keeps the
// pasted token; off forgets the token.
func TestUsersAdminAPI(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Users"))
	us := a.cur().(*usersScreen)
	us.mode = usersList
	us.update(runes("k"))
	if us.mode != usersAPI || us.form.get("token").visible() {
		t.Fatalf("k: mode %v, token shown before turning it on", us.mode)
	}
	us.form.get("open").on = true
	us.form.get("token").input.SetValue(" syt_abc ")
	us.update(formDoneMsg{})
	if a.cfg.Overrides[deploy.SynapseAdminAPIVar] != "true" || a.cfg.APIToken != "syt_abc" || !strings.Contains(us.info, "next Update") {
		t.Errorf("saved %q %q, said %q", a.cfg.Overrides[deploy.SynapseAdminAPIVar], a.cfg.APIToken, us.info)
	}
	us.update(runes("k"))
	us.form.get("open").on = false
	us.update(formDoneMsg{})
	if _, on := a.cfg.Overrides[deploy.SynapseAdminAPIVar]; on || a.cfg.APIToken != "" {
		t.Error("turning it off kept it")
	}
}

// m turns server notices on first, then sends one to whom it's asked;
// X deactivates everyone a "gone" filter shows but admins, once the word
// is typed; Reports asks before acting on a sender of this server's.
func TestNoticesBulkAndReports(t *testing.T) {
	a := demoApp(t, 120, 36)
	openUsers(a)
	us := a.cur().(*usersScreen)
	us.mode, us.busy = usersList, false
	us.update(runes("m"))
	if us.mode != usersNotice || us.form.get("on") == nil {
		t.Fatalf("m with notices off: mode %v", us.mode)
	}
	us.update(formDoneMsg{})
	if !deploy.NoticesOn(a.cfg) || !strings.Contains(us.info, "next Update") {
		t.Fatalf("notices not turned on: %q", us.info)
	}
	us.update(runes("m"))
	us.form.get("text").area.SetValue("down at 22:00")
	if cmd := us.update(formDoneMsg{}); cmd == nil || !us.busy {
		t.Fatal("the notice wasn't sent")
	}
	us.busy = false

	old := time.Now().AddDate(-1, 0, 0)
	us.list.Users = append(us.list.Users, deploy.MatrixUser{ID: "@gone:example.org", LastSeen: old, Rooms: -1, Devices: -1},
		deploy.MatrixUser{ID: "@goneadmin:example.org", Admin: true, LastSeen: old, Rooms: -1, Devices: -1},
		deploy.MatrixUser{ID: "@neverseen:example.org", Created: old, Rooms: -1, Devices: -1})
	if active, all := us.noticeTo("active"), us.noticeTo("everyone"); slices.Contains(active, "@gone:example.org") || !slices.Contains(all, "@gone:example.org") || len(active) == 0 {
		t.Errorf("seen in 30 days: %v of %v", active, all)
	}
	us.list.Users = append(us.list.Users, deploy.MatrixUser{ID: "@raid1:example.org", Created: time.Now().Add(-time.Hour), Rooms: -1, Devices: -1},
		deploy.MatrixUser{ID: "@newadmin:example.org", Admin: true, Created: time.Now().Add(-time.Hour), Rooms: -1, Devices: -1})
	for userFilters[us.filter] != "new in a day" {
		us.update(runes("f"))
	}
	if got := us.stale(); !slices.Equal(got, []string{"@raid1:example.org"}) {
		t.Errorf("new in a day, for X: %v", got)
	}
	us.list.Users = us.list.Users[:len(us.list.Users)-2]
	for userFilters[us.filter] != "gone 6 months" {
		us.update(runes("f"))
	}
	stale := us.stale()
	for _, id := range stale {
		for _, u := range us.list.Users {
			if u.ID == id && (u.Admin || u.Deactivated || !gone(&u, 6)) {
				t.Errorf("%s would be deactivated", id)
			}
		}
	}
	if !slices.Contains(stale, "@gone:example.org") || !slices.Contains(stale, "@neverseen:example.org") || slices.Contains(stale, "@goneadmin:example.org") {
		t.Fatalf("stale: %v", stale)
	}
	us.update(runes("X"))
	if us.mode != usersBulk {
		t.Fatalf("X: mode %v", us.mode)
	}
	if cmd := us.update(formDoneMsg{}); cmd != nil || us.err == nil {
		t.Error("deactivated without the word")
	}
	us.form.get("sure").input.SetValue("deactivate")
	if cmd := us.update(formDoneMsg{}); cmd == nil || held == nil || us.busy {
		t.Error("typing deactivate didn't hold the deactivation")
	}
	held.at = time.Time{} // its time is up
	if onHeld(heldMsg{held.id}); !us.busy {
		t.Error("the deactivation didn't go ahead")
	}

	openReports(a)
	rs := a.cur().(*reportsScreen)
	rs.update(runes("d"))
	if rs.confirm != "deactivate" || !strings.Contains(rs.view(100, 34), "Deactivate @spammer:example.org?") {
		t.Fatalf("d: %q", rs.view(100, 34))
	}
	rs.update(runes("n"))
	if rs.confirm != "" || rs.busy {
		t.Error("n didn't cancel")
	}
	rs.update(runes("j"))
	rs.update(tea.KeyPressMsg{Code: tea.KeyDown})
	rs.update(runes("d"))
	if rs.confirm != "" {
		t.Error("d on another server's sender")
	}
}

// A server added by its admin API gets only what the API can do: no
// setup, and Manage with Users, Rooms, Federations and Reports.
func TestAPIOnlyServer(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Servers"))
	ss := a.cur().(*serversScreen)
	ss.update(runes("a"))
	if !ss.remote || ss.form.get("token") == nil {
		t.Fatal("a didn't open the form")
	}
	ss.form.get("name").input.SetValue("work")
	cmd := ss.addRemote(remoteMsg{name: "work", base: "https://matrix.work.example", token: "t",
		r: &deploy.Remote{Domain: "work.example", Homeserver: "synapse", Admin: true}})
	if cmd == nil {
		t.Fatalf("not added: %s", ss.err)
	}
	a.Update(cmd())
	if !a.cfg.APIOnly || a.cfg.Domain != "work.example" || a.cur().name() != "Manage" {
		t.Fatalf("switched to %+v on %s", a.cfg.APIOnly, a.cur().name())
	}
	a.sideOpen[sideManage] = true
	for _, sec := range a.menu() {
		if sec.sec == sideSetup {
			t.Error("Setup is offered")
		}
		if sec.sec != sideManage {
			continue
		}
		var got []string
		for _, it := range sec.items {
			got = append(got, strings.TrimPrefix(it.id, "side:manage:"))
		}
		if strings.Join(got, ",") != "Manage,side:group:community,Users,Rooms,Spaces,Reports,side:group:network,Federations,side:group:insights,Audit,Logs" {
			t.Errorf("Manage lists %v", got)
		}
	}
	for _, act := range a.screens[a.index("Manage")].(*manageScreen).actions() {
		if !apiOnlyScreens[actionScreens[act.id]] {
			t.Errorf("Manage offers %s", act.id)
		}
	}
	if err := ss.addRemote(remoteMsg{name: "x", r: &deploy.Remote{Domain: "y", Homeserver: "synapse"}}); err != nil || ss.err == "" {
		t.Error("a non-admin's token was taken")
	}
}

func TestRoomsSearch(t *testing.T) {
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	all := len(rs.list)
	rs.update(runes("/"))
	for _, r := range "hq" {
		rs.update(runes(string(r)))
	}
	if !rs.typing() || len(rs.list) != 1 || rs.list[0].Name != "Matrix HQ" {
		t.Fatalf("searching hq: %d rooms", len(rs.list))
	}
	rs.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if rs.typing() || len(rs.list) != 1 || !strings.Contains(ansi.Strip(rs.view(100, 30)), "/ hq") {
		t.Errorf("enter: %v %d", rs.typing(), len(rs.list))
	}
	rs.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if len(rs.list) != all || rs.search.Value() != "" {
		t.Errorf("esc left %d of %d", len(rs.list), all)
	}
}

// A paste lands in the field being typed in, and nowhere else.
func TestPaste(t *testing.T) {
	a := demoApp(t, 120, 36)
	a.jump(a.index("Servers"))
	ss := a.cur().(*serversScreen)
	a.Update(runes("a"))
	for ss.form.current().key != "token" {
		a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	a.Update(tea.PasteMsg{Content: "syt_secret"})
	if got := ss.form.value("token"); got != "syt_secret" {
		t.Errorf("token field has %q", got)
	}
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	a.Update(tea.PasteMsg{Content: "x"})
	if rs.confirm != "" {
		t.Error("a paste pressed x")
	}
	a.Update(runes("/"))
	a.Update(tea.PasteMsg{Content: "Matrix HQ"})
	if len(rs.list) != 1 {
		t.Errorf("pasted search shows %d rooms", len(rs.list))
	}
}

func TestSpaces(t *testing.T) {
	a := demoApp(t, 140, 40)
	openSpaces(a)
	ss := a.cur().(*roomsScreen)
	if ss.name() != "Spaces" || len(ss.list) != 2 || !ss.list[0].Space() {
		t.Fatalf("Spaces lists %v", ss.list)
	}
	ss.cursor = slices.IndexFunc(ss.list, func(r deploy.Room) bool { return r.Name == "Readers" })
	_, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, m := range quick(cmd) {
		if _, ok := m.(spaceRoomsMsg); ok {
			a.Update(m)
		}
	}
	rs, ok := a.cur().(*roomsScreen)
	if !ok || rs.spaces || len(rs.list) != 2 || rs.inSpace != "Readers" || !strings.Contains(ansi.Strip(a.frame()), "in Readers") {
		t.Fatalf("enter on a space: %T %v", a.cur(), rs.list)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if rs.within != nil || len(rs.list) < 5 {
		t.Errorf("esc keeps %v", rs.list)
	}
}

// Rooms opens on the last list at once, and says the fresh one is coming.
func TestRoomsFromCache(t *testing.T) {
	a := demoApp(t, 140, 40)
	saveOld(t, "rooms", []deploy.Room{{ID: "!a:example.org", Name: "Kept from last time", Members: 3, MediaCount: -1, DataBytes: -1}})
	a.jump(a.index("Rooms"))
	rs := a.cur().(*roomsScreen)
	frame := ansi.Strip(a.frame())
	if !rs.loaded || rs.busy || !rs.syncing || !strings.Contains(frame, "Kept from last time") || !strings.Contains(frame, "updating the list") {
		t.Errorf("loaded %v busy %v syncing %v\n%s", rs.loaded, rs.busy, rs.syncing, frame)
	}
	rs.update(roomsMsg{server: rs.server, gen: rs.gen, list: []deploy.Room{{ID: "!b:example.org", Name: "Fresh", MediaCount: -1, DataBytes: -1}}})
	if rs.syncing || len(rs.list) != 1 || rs.list[0].Name != "Fresh" {
		t.Errorf("after loading: syncing %v, %v", rs.syncing, rs.list)
	}
}

// A letter that does nothing shows the keys; one that does something doesn't.
func TestDeadKeyShowsKeys(t *testing.T) {
	a := demoApp(t, 140, 40)
	openRooms(a)
	a.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	if a.sheetOpen {
		t.Fatal("o sorts, yet the keys opened")
	}
	a.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if !a.sheetOpen || !strings.Contains(ansi.Strip(a.frame()), "z does nothing here") {
		t.Fatalf("z: sheet %v", a.sheetOpen)
	}
	a.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if a.sheetOpen {
		t.Error("any key closes it")
	}
}

// A right click on a row selects it and opens its menu; enter runs the
// picked action as its key would.
func TestRightClickMenu(t *testing.T) {
	a := demoApp(t, 140, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	a.frame()
	a.openPopup([]string{"row:2"}, 30, 12)
	if !a.pop.open || rs.cursor != 2 {
		t.Fatalf("open %v cursor %d", a.pop.open, rs.cursor)
	}
	var keys []string
	for _, it := range a.pop.items {
		keys = append(keys, it[0])
	}
	if strings.Join(keys, " ") != "b e h x i space y * N" {
		t.Errorf("menu %v", keys)
	}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "delete old history") || !strings.Contains(f, "copy its ID") {
		t.Errorf("menu not drawn:\n%s", f)
	}
	a.pop.sel = 0 // b: block
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.pop.open || rs.confirm == "" {
		t.Errorf("enter: open %v confirm %q", a.pop.open, rs.confirm)
	}
}

// e renames in place: the form starts with what's there, and enter
// sends only what changed.
func TestRename(t *testing.T) {
	a := demoApp(t, 140, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	r, _ := rs.current()
	a.Update(runes("e"))
	if rs.confirm != "rename" || rs.form.value("name") != r.Name {
		t.Fatalf("form %q %v", rs.confirm, rs.form)
	}
	if rs.update(formDoneMsg{}) != nil || rs.form != nil {
		t.Error("nothing changed, yet something's sent")
	}
	a.Update(runes("e"))
	rs.form.get("name").input.SetValue("Lounge 2")
	if rs.update(formDoneMsg{}) == nil || !rs.busy {
		t.Error("the new name isn't sent")
	}
	openUsers(a)
	us := a.cur().(*usersScreen)
	a.Update(runes("e"))
	if us.mode != usersRename {
		t.Errorf("Users' e: mode %v", us.mode)
	}
}

// Read again, the rooms that changed are lit, then not.
func TestFlashChanged(t *testing.T) {
	a := demoApp(t, 140, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	list := slices.Clone(rs.all)
	list[1].Members++
	if cmd := rs.update(roomsMsg{to: "Rooms", server: rs.server, gen: rs.gen, list: list}); cmd == nil || len(rs.lit) != 1 || !rs.lit[list[1].ID] {
		t.Fatalf("lit %v", rs.lit)
	}
	rs.update(flashOffMsg{"Rooms"})
	if rs.lit != nil {
		t.Error("still lit")
	}
}

// Sorted by week, the rooms growing most come first; the column says how
// many messages and which way.
func TestRoomPulse(t *testing.T) {
	a := demoApp(t, 220, 40)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.sortBy = slices.Index(roomSorts, "week")
	rs.sortRooms("")
	if rs.list[0].Name != "Lounge" || rs.list[len(rs.list)-1].Week != -1 {
		t.Errorf("first %s, last %d", rs.list[0].Name, rs.list[len(rs.list)-1].Week)
	}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "340 ↑") || !strings.Contains(f, "1200 ↓") {
		t.Errorf("no week column:\n%s", f)
	}
}

// Room search takes letters in order, like fzf, and marks the ones found.
func TestFuzzyRooms(t *testing.T) {
	for _, c := range []struct {
		q, s string
		at   []int
	}{{"hq", "Matrix HQ", []int{7, 8}}, {"mhq", "Matrix HQ", []int{0, 7, 8}}, {"mxh", "Matrix HQ", []int{0, 5, 7}}, {"qh", "Matrix HQ", nil}, {"é", "Café", []int{3}}} {
		if got := fuzzy(c.q, c.s); !slices.Equal(got, c.at) {
			t.Errorf("fuzzy(%q, %q) = %v, want %v", c.q, c.s, got, c.at)
		}
	}
	a := demoApp(t, 120, 36)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	rs.update(runes("/"))
	for _, r := range "mxhq" {
		rs.update(runes(string(r)))
	}
	if len(rs.list) != 1 || rs.list[0].Name != "Matrix HQ" {
		t.Fatalf("mxhq: %d rooms", len(rs.list))
	}
	if v := rs.rowCells(rs.list[0], []col{{w: 30}}, false)[0]; !strings.Contains(v, sPink.Bold(true).Underline(true).Render("x")) { // off the cursor: its bar is one colour
		t.Error("the matched letters aren't marked")
	}
}
