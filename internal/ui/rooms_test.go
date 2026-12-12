package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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
	rs.update(tea.KeyMsg{Type: tea.KeyDown})
	rs.update(tea.KeyMsg{Type: tea.KeyDown})
	rs.update(tea.KeyMsg{Type: tea.KeyDown})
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
	rs.update(tea.KeyMsg{Type: tea.KeyDown})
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
	ms.update(tea.KeyMsg{Type: tea.KeyTab})
	ms.update(runes("q"))
	if ms.confirm != "" {
		t.Error("q on a server")
	}
}
