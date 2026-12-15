package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	imgpng "image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/logx"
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

// find runs cmd, batches too, for the first message of type T; commands
// that wait (ticks) aren't run.
func find[T any](cmd tea.Cmd) *T {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var m tea.Msg
	select {
	case m = <-done:
	case <-time.After(50 * time.Millisecond):
		return nil
	}
	if b, ok := m.(tea.BatchMsg); ok {
		for _, c := range b {
			if t := find[T](c); t != nil {
				return t
			}
		}
	}
	if t, ok := m.(T); ok {
		return &t
	}
	return nil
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
	a.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl}) // loud
	a.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl}) // the bell off: the desktop's still told
	defer os.Remove(quietFile())
	d.running = true
	a.runEnded()
	d.running = false
	if raw := fmt.Sprint(a.runEnded()()); strings.Contains(raw, "\a") || !strings.Contains(raw, "]777;notify") {
		t.Errorf("rang with the bell off: %q", raw)
	}
}

// enter on a log entry shows who, which room or which screen it's about;
// f brings in new entries as they're logged.
func TestLogsShowAndFollow(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_LOG", "info")
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	for _, c := range []struct {
		e    logx.Entry
		want showMsg
	}{
		{logx.Entry{Msg: "changed", Attrs: [][2]string{{"what", "deactivated @bob:example.org"}}}, showMsg{user: "@bob:example.org"}},
		{logx.Entry{Msg: "changed", Attrs: [][2]string{{"what", "blocked !abc:example.org"}}}, showMsg{room: "!abc:example.org"}},
		{logx.Entry{Msg: "key", Attrs: [][2]string{{"key", "d"}, {"screen", "Audit"}}}, showMsg{screen: "Audit"}},
		{logx.Entry{Msg: "mail", Attrs: [][2]string{{"to", "x@example.org"}}}, showMsg{screen: "x@example.org"}},
	} {
		if got := about(c.e); got != c.want {
			t.Errorf("%+v: %+v, want %+v", c.e, got, c.want)
		}
	}
	slog.Info("changed", "what", "deactivated @bob:example.org")
	a.cfg.APIOnly = true // as if installed: Users opens
	a.Update(gotoMsg("Logs"))
	ls := a.cur().(*logsScreen)
	ls.cursor = slices.IndexFunc(ls.entries, func(e logx.Entry) bool { return e.Msg == "changed" })
	_, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m := find[showMsg](cmd); m != nil {
		a.Update(*m)
	}
	if us, ok := a.cur().(*usersScreen); !ok || us.search.Value() != "@bob:example.org" {
		t.Fatalf("enter went to %s (%s) %v", a.cur().name(), a.status, find[showMsg](cmd))
	}
	a.Update(gotoMsg("Logs"))
	a.Update(runes("f"))
	slog.Warn("a new thing")
	a.Update(logsFollowMsg(ls.gen))
	if !ls.follow || ls.entries[0].Msg != "a new thing" {
		t.Errorf("following: %v, first %q", ls.follow, ls.entries[0].Msg)
	}
	a.Update(gotoMsg("Audit"))
	if ls.follow {
		t.Error("still following after leaving")
	}
}

// Quitting keeps the screen, tabs, list settings and row; the next start
// comes back to them.
func TestResume(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.APIOnly = true
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	for _, m := range []string{"one", "two", "three"} {
		slog.Warn(m)
	}
	a.Update(gotoMsg("Audit"))
	a.Update(gotoMsg("Logs"))
	a.Update(runes("s"))
	a.cur().(*logsScreen).cursor = 2
	a.SavePlace()

	b := New(a.cfg, true)
	b.Init()
	ls, ok := b.cur().(*logsScreen)
	if !ok {
		t.Fatalf("started on %s", b.cur().name())
	}
	if logSorts[ls.sortBy] != "level" || ls.cursor != 2 || !slices.Contains(b.tabs, "Audit") {
		t.Errorf("sort %s, row %d, tabs %v", logSorts[ls.sortBy], ls.cursor, b.tabs)
	}
}

// Quit on the main menu, it starts there again: on Welcome, or with the
// menu open.
func TestResumeMenu(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.PlaybookDir = t.TempDir()
	vars := filepath.Join(a.cfg.PlaybookDir, "inventory", "host_vars", a.cfg.HostName(), "vars.yml")
	if os.MkdirAll(filepath.Dir(vars), 0o700) != nil || os.WriteFile(vars, nil, 0o600) != nil || !a.cfg.Installed() {
		t.Fatal("no installed server to test with")
	}
	a.Update(gotoMsg("Logs"))
	a.Update(gotoMsg("Welcome"))
	a.SavePlace()
	b := New(a.cfg, true)
	b.Init()
	if b.cur().name() != "Welcome" {
		t.Errorf("quit on Welcome, started on %s", b.cur().name())
	}
	for _, w := range []int{140, 50} { // the sidebar, the compact menu
		a.Update(gotoMsg("Logs"))
		a.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		a.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
		a.SavePlace()
		b := New(a.cfg, true)
		b.Init()
		b.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		if !b.inMenu() || b.cur().name() != "Logs" {
			t.Errorf("%d wide: quit in the menu, started in it %v, on %s", w, b.inMenu(), b.cur().name())
		}
		a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
}

// . presses again the keys that made the last change, on the row now
// selected; one confirmed by typing is repeated to its dialog only.
func TestRepeat(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.Homeserver = "synapse"
	openReports(a)
	rs := a.cur().(*reportsScreen)
	n := changes
	a.Update(runes("b"))
	a.Update(runes("y"))
	if changes != n+1 || len(a.last.keys) != 2 {
		t.Fatalf("no change noted: %d, %v", changes-n, a.last.keys)
	}
	rs.busy = false
	a.Update(runes("j"))
	a.Update(runes("."))
	if changes != n+2 || rs.cursor != 1 {
		t.Errorf(". didn't block the second room: %d changes, row %d", changes-n, rs.cursor)
	}
	rs.busy = false
	a.last.typed = true
	a.Update(runes("."))
	if changes != n+2 || rs.confirm != "block" {
		t.Errorf("a typed confirmation was repeated: %d changes, confirm %q", changes-n, rs.confirm)
	}
}

// Space marks reports and uploaders; their keys then act on all marked.
func TestMarkBatches(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.Homeserver = "synapse"
	openReports(a)
	rs := a.cur().(*reportsScreen)
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if len(rs.picked) != 2 || len(rs.rooms()) != 2 || len(rs.senders()) != 1 {
		t.Fatalf("marked %v: rooms %d, local senders %d", rs.picked, len(rs.rooms()), len(rs.senders()))
	}
	a.Update(runes("b"))
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "Block 2 rooms?") {
		t.Errorf("no batch confirm:\n%s", v)
	}
	n := changes
	a.Update(runes("y"))
	if changes != n+1 || rs.picked != nil {
		t.Errorf("block on the marked didn't start, or kept the marks")
	}

	openMedia(a)
	ms := a.cur().(*mediaScreen)
	ms.sortBy = slices.Index(mediaSorts, "size")
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	a.Update(runes("q"))
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "Quarantine the 4,093 files 2 people uploaded?") && !strings.Contains(v, "Quarantine the 4093 files 2 people uploaded?") {
		t.Errorf("no batch quarantine:\n%s", v)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(ms.picked) != 0 {
		t.Error("esc didn't unmark")
	}
}

// q quits, except where a screen's own q does something (Media's quarantines).
func TestQKeptByMedia(t *testing.T) {
	a := demoApp(t, 140, 40)
	openMedia(a)
	if _, cmd := a.Update(runes("q")); find[tea.QuitMsg](cmd) != nil {
		t.Error("q on Media quit")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(gotoMsg("Logs"))
	if _, cmd := a.Update(runes("q")); find[tea.QuitMsg](cmd) == nil {
		t.Error("q on Logs didn't quit")
	}
}

// u on a change that can be undone asks, and y undoes it; one that
// can't offers nothing.
func TestUndo(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.APIOnly = true
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	slog.Info("changed", "what", "deleted the room !gone:example.org")
	slog.Info("changed", "what", "@bob:example.org: made an admin")
	a.Update(gotoMsg("Logs"))
	ls := a.cur().(*logsScreen)
	ls.cursor = slices.IndexFunc(ls.entries, func(e logx.Entry) bool { return e.Msg == "changed" })
	if ls.changed() != "@bob:example.org: made an admin" {
		t.Fatalf("selected %q", ls.changed())
	}
	a.Update(runes("u"))
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "Undo this?") || !strings.Contains(v, "@bob:example.org no longer an admin") {
		t.Fatalf("no question:\n%s", v)
	}
	_, cmd := a.Update(runes("y"))
	if !ls.undo.busy || cmd == nil {
		t.Error("y didn't undo")
	}
	ls.undo.busy = false
	a.Update(runes("j"))
	a.Update(runes("u"))
	if ls.undo.ask != "" {
		t.Error("asked to undo deleting a room")
	}
}

// Overview's card tells what's new since the last visit and what needs a
// look; Z snoozes a problem out of it, the header and the title.
func TestSinceAndSnooze(t *testing.T) {
	a := demoApp(t, 140, 44)
	a.cfg.APIOnly, a.cfg.Homeserver = true, "synapse"
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	logx.Setup()
	defer slog.SetDefault(slog.New(slog.DiscardHandler))
	saveCache("lastseen", time.Now().Add(-48*time.Hour))
	slog.Error("run failed", "action", "update the server", "err", "ssh: no route")
	a.Update(healthMsg{a.healthGen, &deploy.Health{Up: true, CertLeft: 5 * 24 * time.Hour}})
	a.Update(gotoMsg("Manage"))
	ms := a.cur().(*manageScreen)
	var users []deploy.MatrixUser
	for i := range 12 {
		users = append(users, deploy.MatrixUser{ID: fmt.Sprintf("@new%d:example.org", i), Created: time.Now().Add(-time.Hour)})
	}
	ms.update(sinceMsg{server: ms.since.server, users: &deploy.UserList{Users: users},
		reports: []deploy.Report{{At: time.Now()}}})
	v := ansi.Strip(a.frame())
	for _, want := range []string{"Since you were last here, 2d ago", "The certificate expires in 5 days", "A burst of sign-ups: 12 accounts", "12 new people", "1 new report", "1 run failed"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in\n%s", want, v)
		}
	}
	a.Update(runes("Z"))
	a.Update(runes("3")) // the certificate, until it changes
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if v := ansi.Strip(a.frame()); strings.Contains(v, "certificate expires") || !strings.Contains(v, "1 snoozed") {
		t.Errorf("the snoozed certificate still shows:\n%s", v)
	}
	if strings.Contains(a.windowTitle(), "cert") {
		t.Errorf("title %q", a.windowTitle())
	}
	if !snoozed("cert", "expiring") || snoozed("cert", "expired") {
		t.Error("until it changes doesn't follow the state")
	}
}

// In a terminal that draws images, the card of the person under the
// cursor gets their picture once it rests there: sent once, then drawn
// with placeholders.
func TestPicture(t *testing.T) {
	if picturesBy(func(k string) string { return map[string]string{"TERM": "xterm-kitty", "TMUX": "/tmp/x"}[k] }) ||
		!picturesBy(func(k string) string { return map[string]string{"TERM_PROGRAM": "ghostty"}[k] }) {
		t.Error("which terminals draw pictures")
	}
	picturesOK = true
	defer func() { picturesOK = false }()
	a := demoApp(t, 140, 44)
	a.cfg.APIOnly = true
	openUsers(a)
	id, _ := a.cur().(pictured).pictureOf()
	if id != "@alice:example.org" || a.wantRest() == nil || a.wantRest() != nil {
		t.Fatalf("asked for %q, or twice", id)
	}
	if a.onPicture(restMsg{id}) == nil { // fetches it
		t.Fatal("not fetched once the cursor rested")
	}
	var png bytes.Buffer
	_ = imgpng.Encode(&png, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	cmd := a.onPicture(picMsg{config.Active(), id, png.Bytes()})
	if cmd == nil || strings.Count(fmt.Sprint(cmd()), "\x1b_Ga=T,U=1,f=100") != 2 {
		t.Fatal("the image wasn't sent at both sizes")
	}
	if w := lipgloss.Width(pictureRows(id, 60)[0]); w != 16 {
		t.Errorf("a wide card's picture is %d wide", w)
	}
	if w := lipgloss.Width(pictureRows(id, 40)[0]); w != 8 {
		t.Errorf("a narrower card's picture is %d wide", w)
	}
	if pictureRows(id, 30) != nil {
		t.Error("a picture squeezed into a narrow card")
	}
	if !strings.Contains(a.frame(), "\U0010EEEE") {
		t.Error("the card doesn't draw it")
	}
}

// Switching to another server and back comes back to the row and the
// list's settings, not only the screen.
func TestPlaceAcrossSwitch(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.APIOnly = true
	home, back := config.Active(), *a.cfg.Clone()
	openRooms(a)
	a.Update(runes("o"))
	sorted := a.cur().(*roomsScreen).sortBy
	a.cur().(*roomsScreen).cursor = 2
	other := config.Default()
	other.Domain, other.APIOnly = "other.org", true
	a.switchServer(switchServerMsg{name: "other", cfg: other})
	a.jump(a.index("Rooms")) // its own rooms, there
	a.switchServer(switchServerMsg{name: home, cfg: &back})
	rs, ok := a.cur().(*roomsScreen)
	if !ok || rs.sortBy != sorted || rs.cursor != 2 {
		t.Fatalf("at %s", a.cur().name())
	}
}

// W puts an update off to the quiet hour; a change confirmed meanwhile
// doesn't start it, ctrl+z calls it off.
func TestQuietHour(t *testing.T) {
	now := time.Date(2026, 3, 1, 22, 0, 0, 0, time.Local)
	a := demoApp(t, 140, 40) // first: quietAt reads the config directory's Trends
	if at := quietAt(now); at.Hour() != 4 || at.Day() != 2 {
		t.Errorf("no Trends: %v", at)
	}
	a.jump(a.index("Manage"))
	ms := a.cur().(*manageScreen)
	ms.cursor = slices.IndexFunc(ms.actions(), func(x manageAction) bool { return x.id == "update" })
	a.Update(runes("W"))
	if planned == nil || !strings.Contains(ansi.Strip(a.footer(140)), "at 04:00") {
		t.Fatalf("no plan: %q", ansi.Strip(a.footer(140)))
	}
	ran := false
	hold("Rooms", "Deleting a room", func() tea.Cmd { return nil })
	hold("Rooms", "Deleting another", func() tea.Cmd { ran = true; return nil })
	if planned == nil || ran {
		t.Error("a held change disturbed the plan")
	}
	held = nil
	a.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if planned != nil {
		t.Error("ctrl+z didn't call it off")
	}
}

// enter in Reports goes through them one at a time; dealing with one
// moves on to the next, esc goes back to the list.
func TestReportQueue(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.cfg.Homeserver = "synapse"
	openReports(a)
	rs := a.cur().(*reportsScreen)
	a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v := ansi.Strip(a.frame()); !rs.queue || !strings.Contains(v, "Report 1 of") {
		t.Fatalf("no queue:\n%s", v)
	}
	a.Update(runes("n"))
	if rs.cursor != 1 {
		t.Fatalf("n didn't skip: %d", rs.cursor)
	}
	rs.cursor = 0
	a.Update(runes("b"))
	if !strings.Contains(ansi.Strip(a.frame()), "Block ") {
		t.Fatalf("no confirm:\n%s", ansi.Strip(a.frame()))
	}
	a.Update(runes("y"))
	if rs.cursor != 1 {
		t.Errorf("after block, at %d of %d, confirm %q busy %v", rs.cursor, len(rs.reports), rs.confirm, rs.busy)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if rs.queue {
		t.Error("esc stayed in the queue")
	}
}

// Going to a screen in another group of the menu opens that group and
// leaves the one left open.
func TestMenuKeepsGroupLeft(t *testing.T) {
	a := demoApp(t, 140, 40)
	a.jump(a.index("Users"))
	if a.groupShut["community"] {
		t.Fatalf("on Users: %v", a.groupShut)
	}
	a.jump(a.index("Trends"))
	if a.groupShut["community"] || a.groupShut["insights"] {
		t.Errorf("on Trends: %v", a.groupShut)
	}
}

// alt+r turns read-only on and off, the header saying so.
func TestReadOnlyKey(t *testing.T) {
	a := demoApp(t, 140, 40)
	defer func() { deploy.ReadOnly = false }()
	a.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	if f := ansi.Strip(a.frame()); !deploy.ReadOnly || !strings.Contains(f, "READ-ONLY") {
		t.Fatal("no read-only after alt+r")
	}
	a.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	if deploy.ReadOnly || strings.Contains(ansi.Strip(a.frame()), "READ-ONLY") {
		t.Error("still read-only")
	}
}

// alt+z lists this session's changes that can be undone, and alt+z on it
// all of them again.
func TestSessionUndo(t *testing.T) {
	a := demoApp(t, 140, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var lines []string
	for _, e := range []deploy.AuditEntry{
		{At: started.Add(-time.Hour), What: "@old:example.org: made an admin"},
		{At: time.Now(), What: "@new:example.org: made an admin"},
		{At: time.Now(), What: "deleted the room !r:example.org"},
	} {
		e.Server = config.Active()
		b, _ := json.Marshal(e)
		lines = append(lines, string(b))
	}
	os.MkdirAll(filepath.Dir(deploy.AuditFile()), 0o700)
	os.WriteFile(deploy.AuditFile(), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	a.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt})
	f := ansi.Strip(a.frame())
	if a.cur().name() != "Audit" || !strings.Contains(f, "@new:example.org") || strings.Contains(f, "@old:") || strings.Contains(f, "deleted the room") {
		t.Fatalf("not this session's undoable:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt})
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "@old:") {
		t.Errorf("alt+z again didn't show all:\n%s", f)
	}
}

// alt+a reloads Users every two minutes, counting down in the key bar;
// a screen with nothing to reload says so.
func TestAutoRefresh(t *testing.T) {
	a := demoApp(t, 160, 40)
	defer clear(refreshAt)
	a.jump(a.index("Manage"))
	a.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	if len(refreshAt) != 0 || !strings.Contains(ansi.Strip(a.status), "nothing to reload") {
		t.Fatalf("Overview took it: %q", ansi.Strip(a.status))
	}
	openUsers(a)
	a.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	a.status = "" // as the next key does
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "⟳ 1:5") && !strings.Contains(f, "⟳ 2:00") {
		t.Fatalf("no countdown:\n%s", f)
	}
	refreshAt["Users"] = time.Now().Add(-time.Second)
	if _, cmd := a.Update(refreshTickMsg{}); cmd == nil || time.Until(refreshAt["Users"]) < time.Minute {
		t.Error("didn't reload when due")
	}
	a.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	if len(refreshAt) != 0 {
		t.Error("alt+a didn't stop it")
	}
}

// A pasted ID or matrix.to link opens the person or room; a list pasted
// on Users marks those on the server.
func TestPasteToJump(t *testing.T) {
	a := demoApp(t, 160, 40)
	a.cfg.APIOnly = true // as if installed: Users opens
	a.jump(a.index("Manage"))
	a.Update(tea.PasteMsg{Content: "https://matrix.to/#/%40alice%3Aexample.org"})
	us, ok := a.cur().(*usersScreen)
	if !ok || us.search.Value() != "@alice:example.org" {
		t.Fatalf("a pasted link didn't open alice: %s %q", a.cur().name(), ansi.Strip(a.status))
	}
	a.jump(a.index("Manage"))
	a.Update(tea.PasteMsg{Content: "#lounge:example.org"})
	if rs, ok := a.cur().(*roomsScreen); !ok || rs.search.Value() != "#lounge:example.org" {
		t.Fatalf("a pasted alias didn't open Rooms: %s", a.cur().name())
	}
	openUsers(a)
	us = a.cur().(*usersScreen)
	us.search.SetValue("")
	a.Update(tea.PasteMsg{Content: "@alice:example.org\n@bob:example.org\n@nobody:else.org\n"})
	if !us.picked["@alice:example.org"] || !us.picked["@bob:example.org"] || len(us.picked) != 2 ||
		!strings.Contains(ansi.Strip(a.status), "2 of the 3 pasted marked · 1 aren't on this server") {
		t.Errorf("marked %v, status %q", us.picked, ansi.Strip(a.status))
	}
}

// A shift-click on Users marks every person from the cursor to the row
// clicked; a plain click still opens the row.
func TestShiftClickRange(t *testing.T) {
	a := demoApp(t, 160, 40)
	openUsers(a)
	us := a.cur().(*usersScreen)
	x, y, ok := zoneAt(a, "row:3#")
	if !ok {
		t.Fatal("no row 3 on screen")
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 2, Y: y, Mod: tea.ModShift})
	want := 0
	for _, r := range us.rows()[:4] {
		if r.u != nil && r.u.Person() {
			want++
		}
	}
	if len(us.picked) != want || want == 0 || us.cursor != 3 {
		t.Errorf("marked %v (want %d), cursor %d", us.picked, want, us.cursor)
	}
}

// keys.json moves a key: the new one acts and is what ? shows; a swap
// doesn't loop.
func TestMyKeys(t *testing.T) {
	a := demoApp(t, 160, 40)
	myKeys, fromMine = map[string]string{"?": "h", "h": "?"}, map[string]string{"h": "?", "?": "h"}
	defer func() { myKeys, fromMine = map[string]string{}, map[string]string{} }()
	a.jump(a.index("Manage"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "h all keys") {
		t.Errorf("the key bar doesn't show h:\n%s", f)
	}
	a.Update(runes("h"))
	if !a.sheetOpen {
		t.Fatal("h didn't open the key sheet")
	}
	if loadKeys() == nil {
		t.Error("no keys.json is no moves, not nil")
	}
}

// alt+m lists what the status line said, newest first; a key closes it.
func TestMessageLog(t *testing.T) {
	a := demoApp(t, 160, 40)
	said = nil
	a.jump(a.index("Manage"))
	a.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt}) // screen-share on: says so
	a.frame()
	a.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
	a.frame()
	a.Update(tea.KeyPressMsg{Code: 'm', Mod: tea.ModAlt})
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "Messages") || len(said) < 2 {
		t.Fatalf("no messages (%d said):\n%s", len(said), f)
	}
	if strings.Index(f, ansi.Strip(said[1].text)) > strings.Index(f, ansi.Strip(said[0].text)) {
		t.Error("not newest first")
	}
	a.Update(runes("j"))
	if a.saidOpen {
		t.Error("a key didn't close it")
	}
}

// The first start of a new version shows its notes, once; a first start
// ever shows nothing.
func TestWhatsNew(t *testing.T) {
	a := demoApp(t, 160, 40)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("no_proxy", "127.0.0.1")
	t.Setenv("NO_PROXY", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tags/v0.11.0" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v0.11.0","body":"- **paste** to jump"}`)
	}))
	defer srv.Close()
	api, ver := deploy.ReleasesAPI, deploy.Version
	defer func() { deploy.ReleasesAPI, deploy.Version = api, ver }()
	deploy.ReleasesAPI, deploy.Version = srv.URL, "v0.10.0"
	if whatsNew() != nil {
		t.Fatal("a first start fetched notes")
	}
	deploy.Version = "v0.11.0"
	cmd := whatsNew()
	if cmd == nil {
		t.Fatal("no notes after an update")
	}
	a.Update(cmd())
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "What's new in interzone v0.11.0") || !strings.Contains(f, "paste to jump") {
		t.Fatalf("notes not shown:\n%s", f)
	}
	a.Update(runes("j"))
	if a.news != nil || whatsNew() != nil {
		t.Error("shown again")
	}
}

// The header has a dot for each other server checked; a click on them
// opens alt+s.
func TestOtherServersStrip(t *testing.T) {
	a := demoApp(t, 160, 40)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("INTERZONE_HEALTH", "off")
	_ = a.cfg.Save()
	for _, n := range []string{"two", "three"} {
		c := config.Default()
		c.Domain = n + ".org"
		_ = config.SetActive(n)
		_ = c.Save()
	}
	_ = config.SetActive(config.DefaultProfile)
	a.Update(serverHealthMsg{"two", deploy.Health{Up: true}})
	a.Update(serverHealthMsg{"three", deploy.Health{}})
	if got := ansi.Strip(a.otherDots()); got != "••" {
		t.Fatalf("strip %q", got)
	}
	x, y, ok := zoneAt(a, "tip:others#")
	if !ok {
		t.Fatal("the strip isn't in the header")
	}
	a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if !a.gotoOpen || !a.gotoServers {
		t.Error("a click didn't open the switcher")
	}
}

// A bulk confirmation names who and what it's about, not only how many.
func TestConfirmNames(t *testing.T) {
	a := demoApp(t, 160, 40)
	openReports(a)
	rs := a.cur().(*reportsScreen)
	rs.all = append(rs.all, deploy.Report{ID: 10, Room: "!kQx:example.org", RoomName: "Lounge", Sender: "@eve:example.org"})
	rs.refilter()
	for range rs.reports { // mark them all
		a.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	}
	a.Update(runes("d"))
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "Deactivate 2 people?") || !strings.Contains(f, "@spammer:example.org, @eve:example.org") && !strings.Contains(f, "@eve:example.org, @spammer:example.org") {
		t.Errorf("no names:\n%s", f)
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a.Update(runes("b"))
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "Lounge, Matrix HQ") && !strings.Contains(f, "Matrix HQ, Lounge") {
		t.Errorf("no room names:\n%s", f)
	}
}

// A mouse move with no button held reuses the last frame.
func TestIdleMoveSameFrame(t *testing.T) {
	a := demoApp(t, 160, 40)
	deploy.ReadOnly = true
	defer func() { deploy.ReadOnly = false }()
	a.View()
	a.lastView.Content = "kept"
	a.Update(tea.MouseMotionMsg{Button: tea.MouseNone, X: 80, Y: 39})
	if v := a.View(); v.Content != "kept" {
		t.Fatal("an idle move drew the frame again")
	}
}

// Keys faster than frameGap don't each draw a frame: the next one after
// the gap shows where they got to.
func TestHeldKeyDrawsLater(t *testing.T) {
	a := demoApp(t, 160, 40)
	openUsers(a)
	a.View()
	a.lastView.Content = "kept"
	_, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if v := a.View(); v.Content != "kept" || !a.redrawSet {
		t.Fatal("a key right after a frame drew one, or no redraw is on its way")
	}
	if cmd == nil {
		t.Fatal("no command for the redraw")
	}
	a.Update(redrawMsg{})
	if v := a.View(); v.Content == "kept" {
		t.Fatal("the redraw didn't draw")
	}
}

// The cursor's rest timer for a row it has left draws nothing: a held
// arrow left one behind for every row, each a whole frame.
func TestStaleRestNoFrame(t *testing.T) {
	a := demoApp(t, 160, 40)
	openUsers(a)
	a.View()
	a.lastView.Content, a.resting = "kept", "@now:example.org"
	a.Update(restMsg{"@before:example.org"})
	if v := a.View(); v.Content != "kept" {
		t.Fatal("a stale rest drew a frame")
	}
}

// Users' rows are worked out once until what they come from changes.
func TestUserRowsMemo(t *testing.T) {
	a := demoApp(t, 160, 40)
	openUsers(a)
	us := a.cur().(*usersScreen)
	first := us.rows()
	if &us.rows()[0] != &first[0] {
		t.Error("rows worked out again with nothing changed")
	}
	us.search.SetValue("alice")
	if r := us.rows(); len(r) != 1 || r[0].u.ID != "@alice:example.org" {
		t.Errorf("a search didn't change the rows: %d", len(r))
	}
}

// The key hints and the menu, drawn once and kept, still answer clicks:
// their targets are marked again on the frames that reuse them.
func TestDrawnOnceKeepsClicks(t *testing.T) {
	a := demoApp(t, 160, 40)
	a.frame()
	kx, ky, ok1 := zoneAt(a, "key:?")
	sx, sy, ok2 := zoneAt(a, "side:")
	if !ok1 || !ok2 {
		t.Fatalf("no targets drawn: key %v, menu %v", ok1, ok2)
	}
	if x, y, ok := zoneAt(a, "key:?"); !ok || x != kx || y != ky {
		t.Errorf("? from the kept footer: %d,%d %v, was %d,%d", x, y, ok, kx, ky)
	}
	if x, y, ok := zoneAt(a, "side:"); !ok || x != sx || y != sy {
		t.Errorf("the kept menu: %d,%d %v, was %d,%d", x, y, ok, sx, sy)
	}
}

// Resting on a row reads the card of the next one the way the cursor
// moves, so it's there when the cursor gets to it.
func TestCardAhead(t *testing.T) {
	a := demoApp(t, 160, 40)
	a.cfg.Homeserver = "synapse"
	openUsers(a)
	us := a.cur().(*usersScreen)
	us.cursor = 1
	rows := us.rows()
	at, below, above := rows[1].u.ID, rows[2].u.ID, rows[0].u.ID
	a.resting = at
	a.Update(restMsg{at})
	if !us.asked(at) || !us.asked(below) || us.asked(above) {
		t.Fatalf("going down: here %v, below %v, above %v", us.asked(at), us.asked(below), us.asked(above))
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	a.Update(tea.KeyPressMsg{Code: tea.KeyUp}) // on the second row again, going up
	if us.selectedID() != at {
		t.Fatalf("on %s, not %s", us.selectedID(), at)
	}
	delete(us.details, at)
	a.resting = at
	a.Update(restMsg{at})
	if !us.asked(above) {
		t.Errorf("going up: the row above wasn't read ahead")
	}
}

// ctrl+f shows how long frames take in the header, and hides it again.
func TestFrameTimes(t *testing.T) {
	a := demoApp(t, 160, 40)
	a.View()
	a.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	a.sameView = false // a key this soon after a frame waits for the next
	if got := ansi.Strip(a.View().Content); !strings.Contains(strings.SplitN(got, "\n", 2)[0], "ms · ") {
		t.Fatalf("no frame time in the header:\n%s", strings.SplitN(got, "\n", 2)[0])
	}
	a.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	a.sameView = false // a key this soon after a frame waits for the next
	if got := ansi.Strip(a.View().Content); strings.Contains(strings.SplitN(got, "\n", 2)[0], "ms · ") {
		t.Fatal("ctrl+f again left the frame time")
	}
}
