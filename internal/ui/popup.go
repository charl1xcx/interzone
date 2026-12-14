package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"
)

// ── Right-click menus ──────────────────────────────────────────────
//
// A right click on a list's row selects it and opens a small menu by the
// pointer with what can be done to it, each beside its key, so the keys
// are learnt in passing. enter or a click runs one, as its key would.

// rowMenu is a screen whose rows a right click opens a menu on.
type rowMenu interface {
	pickRow(id string) bool // selects the row a "row:N" click is on
	rowKeys() string        // the keys acting on the selected row, by spaces
}

type popup struct {
	open  bool
	x, y  int
	sel   int
	items [][2]string // key, what it does
}

// openPopup opens the menu for the row under a right click at x, y.
func (a *App) openPopup(ids []string, x, y int) {
	rm, ok := a.cur().(rowMenu)
	if !ok || a.cur().typing() || a.gotoOpen || a.sheetOpen || a.inMenu() {
		return
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, "row:") || !rm.pickRow(id) {
			continue
		}
		want := strings.Fields(rm.rowKeys())
		var items [][2]string
		for _, k := range a.cur().keys() { // as they stand for this row now
			if slices.Contains(want, k[0]) {
				items = append(items, k)
			}
		}
		if _, ok := a.cur().(idCopier); ok {
			items = append(items, [2]string{"y", "copy its ID"})
		}
		if id, _, _ := a.onItem(); id != "" {
			pin := map[bool]string{true: "unpin", false: "pin to Overview"}[marksHere()[id].Pin]
			items = append(items, [2]string{"*", pin}, [2]string{"N", "a note only you see"})
		}
		if len(items) > 0 {
			a.pop = popup{open: true, x: x, y: y, items: items}
		}
		return
	}
}

// popupKey handles a key while the menu is open.
func (a *App) popupKey(m tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.String() {
	case "up", "k", "shift+tab":
		a.pop.sel = max(0, a.pop.sel-1)
		return a, nil
	case "down", "j", "tab":
		a.pop.sel = min(len(a.pop.items)-1, a.pop.sel+1)
		return a, nil
	case "enter":
		return a.runPopup(a.pop.sel)
	}
	a.pop.open = false // anything else closes it
	return a, nil
}

func (a *App) runPopup(i int) (tea.Model, tea.Cmd) {
	a.pop.open = false
	if i < 0 || i >= len(a.pop.items) {
		return a, nil
	}
	if k, ok := keyMsg(a.pop.items[i][0]); ok {
		return a.Update(k)
	}
	return a, nil
}

// withPopup draws the menu over the frame, by the pointer and inside it.
func (a *App) withPopup(frame string) string {
	if !a.pop.open {
		return frame
	}
	kw := 0
	for _, it := range a.pop.items {
		kw = max(kw, lipgloss.Width(it[0]))
	}
	var rows []string
	for i, it := range a.pop.items {
		row := sKey.Render(fmt.Sprintf("%-*s", kw, it[0])) + "  " + sTitle.Render(it[1])
		if i == a.pop.sel {
			row = sAccent.Render("▌") + sKey.Render(fmt.Sprintf("%-*s", kw, it[0])) + "  " + sFocus.Render(it[1])
		} else {
			row = " " + row
		}
		rows = append(rows, row)
	}
	w := 0
	for _, r := range rows {
		w = max(w, lipgloss.Width(r))
	}
	for i := range rows {
		rows[i] = mark("pop:"+strconv.Itoa(i), rows[i]+strings.Repeat(" ", w-lipgloss.Width(rows[i])))
	}
	box := strings.Split(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cPurple).
		Render(strings.Join(rows, "\n")), "\n")
	lines := strings.Split(frame, "\n")
	bw := lipgloss.Width(box[0])
	x, y := min(a.pop.x, max(0, a.w-bw)), min(a.pop.y+1, max(0, len(lines)-len(box)))
	for i, b := range box {
		if y+i >= len(lines) {
			break
		}
		l := lines[y+i]
		lines[y+i] = ansi.Truncate(l, x, "") + "\x1b[m" + b + "\x1b[m" + ansi.TruncateLeft(l, x+bw, "")
	}
	return strings.Join(lines, "\n")
}

// scan reads the frame's click zones, with the menu over it.
func (a *App) scan(frame string) string { return zone.Scan(a.withPopup(frame)) }
