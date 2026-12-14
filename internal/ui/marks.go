package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// ── Pins and notes ─────────────────────────────────────────────────
//
// In Users and Rooms, * pins the person or room under the cursor and N
// writes a private note on it. Pins head Overview and ctrl+k; a note shows
// on the card. Kept per server in marks.json beside the config, never sent
// anywhere.

type idMark struct {
	Pin   bool   `json:",omitempty"`
	Note  string `json:",omitempty"`
	Label string `json:",omitempty"` // as ctrl+k lists it: "Person › …" or "Room › …"
	Room  bool   `json:",omitempty"`
}

func marksFile() string { return filepath.Join(config.Dir(), "marks.json") }

func loadMarks() map[string]map[string]idMark {
	out := map[string]map[string]idMark{}
	if b, err := os.ReadFile(marksFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// marksHere are this server's marks, by id; read again only when the file
// changed, as every row asks.
func marksHere() map[string]idMark {
	st, err := os.Stat(marksFile())
	if err != nil {
		return nil
	}
	if k := config.Active() + st.ModTime().String() + fmt.Sprint(st.Size()); k != marksMemo.key {
		marksMemo.key, marksMemo.here = k, loadMarks()[config.Active()]
	}
	return marksMemo.here
}

var marksMemo struct {
	key  string
	here map[string]idMark
}

// setMark changes id's mark, dropping it once there's nothing on it.
func setMark(id string, f func(*idMark)) error {
	all := loadMarks()
	here := all[config.Active()]
	if here == nil {
		here = map[string]idMark{}
	}
	m := here[id]
	f(&m)
	if m.Pin || m.Note != "" {
		here[id] = m
	} else {
		delete(here, id)
	}
	all[config.Active()] = here
	b, _ := json.MarshalIndent(all, "", "  ")
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(marksFile(), b, 0o600)
}

// onItem is the person or room under the cursor in Users or Rooms, with its
// ctrl+k label.
func (a *App) onItem() (id, label string, room bool) {
	switch s := a.cur().(type) {
	case *usersScreen:
		if r, ok := s.current(); ok && r.u != nil {
			return r.u.ID, "Person › " + strings.TrimSpace(r.u.DisplayName+"  "+r.u.ID), false
		}
	case *roomsScreen:
		if r, ok := s.current(); ok {
			return r.ID, "Room › " + strings.TrimSpace(r.Title()+"  "+r.Alias), true
		}
	}
	return "", "", false
}

// markKey answers * and N on Users and Rooms; false if it wasn't one.
func (a *App) markKey(k string) (bool, tea.Cmd) {
	if k != "*" && k != "N" || a.cur().typing() {
		return false, nil
	}
	id, label, room := a.onItem()
	if id == "" {
		return false, nil
	}
	if k == "N" {
		a.openGoto()
		a.noting = id
		a.gotoIn.Placeholder = "a note only you see, e.g. warned twice; empty removes it"
		a.gotoIn.SetValue(marksHere()[id].Note)
		a.gotoIn.CursorEnd()
		return true, nil
	}
	pin := !marksHere()[id].Pin
	if err := setMark(id, func(m *idMark) { m.Pin, m.Label, m.Room = pin, label, room }); err != nil {
		a.status = sBad.Render("✗ " + err.Error())
		return true, nil
	}
	a.status = sGood.Render(map[bool]string{true: "★ pinned: on Overview and atop ctrl+k", false: "unpinned"}[pin])
	return true, nil
}

// saveNote keeps what the note box holds on the id it was opened for.
func (a *App) saveNote() {
	id, label, room := a.onItem()
	if id != a.noting {
		label = marksHere()[a.noting].Label
	}
	note := strings.TrimSpace(a.gotoIn.Value())
	if err := setMark(a.noting, func(m *idMark) { m.Note, m.Label, m.Room = note, label, room }); err != nil {
		a.status = sBad.Render("✗ " + err.Error())
	} else if note == "" {
		a.status = sMuted.Render("note removed")
	} else {
		a.status = sGood.Render("✎ noted")
	}
	a.noting = ""
}

// pinnedEntries are the pins as ctrl+k entries, starred, by label.
func pinnedEntries() []gotoEntry {
	var es []gotoEntry
	for id, m := range marksHere() {
		if !m.Pin {
			continue
		}
		e := gotoEntry{label: m.Label, user: id, dot: sWarn.Render("★")}
		if m.Room {
			e.user, e.room = "", id
		}
		es = append(es, e)
	}
	slices.SortFunc(es, func(a, b gotoEntry) int { return strings.Compare(a.label, b.label) })
	return es
}

// pinsLine is Overview's line of pins, each a link to its card; "" with none.
func pinsLine(w int) string {
	es := pinnedEntries()
	if len(es) == 0 {
		return ""
	}
	out := sWarn.Render("★") + sMuted.Render(" Pinned ")
	for i, e := range es {
		name := e.label[strings.Index(e.label, "›")+len("› "):]
		if j := strings.Index(name, "  "); j > 0 {
			name = name[:j]
		}
		if i > 0 {
			out += sFaint.Render(" · ")
		}
		out += mark("pin:"+e.user+e.room, sTitle.Render(name))
	}
	return truncateANSI(out, w)
}

// noteLines are the card's lines for a note on id; none without one.
func noteLines(id string, w int) []string {
	n := marksHere()[id].Note
	if n == "" {
		return nil
	}
	return []string{"   " + sWarn.Render("✎ ") + sTitle.Render(truncate(n, max(4, w-5)))}
}
