package ui

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/config"
)

// ── Mouse ──────────────────────────────────────────────────────────
//
// Clickable parts of the view are wrapped with mark(id, text). The final
// frame is scanned for the markers, and a click is resolved to the ids
// under the pointer, smallest zone first:
//
//   key:<name>       a key hint; clicking presses the key
//   side:…           the menu on the left (sidebar.go)
//   app:…            the compact layout's menu button, the layout switch
//   anything else    handled by the screen's click method, or its form
//
// The wheel scrolls by sending ↑ and ↓ to the screen.

// clicker is a screen with clickable parts of its own.
type clicker interface {
	// click handles a click on id and reports whether it did.
	click(id string) (tea.Cmd, bool)
}

// formHolder is a screen showing a form that should take clicks.
type formHolder interface{ activeForm() *form }

// marked lists the zone ids of the frame being drawn. A mark's zone id
// gets the occurrence number appended, so the same id can be marked more
// than once in a frame (a key in the footer and in a dialog).
var marked []string

// drawnOnce is a part of the frame drawn again only when its key changes;
// the click targets it marked are marked again in the same order.
type drawnOnce struct {
	key   string
	at    int // len(marked) when it was drawn: its targets' numbers
	out   string
	marks []string
}

func (d *drawnOnce) draw(key string, f func() string) string {
	key += "\x00" + strconv.Itoa(themeGen)
	if d.key == key && d.at == len(marked) && d.out != "" {
		marked = append(marked, d.marks...)
		return d.out
	}
	at := len(marked)
	out := f()
	d.key, d.at, d.out, d.marks = key, at, out, slices.Clone(marked[at:])
	return out
}

// themeGen counts the themes applied: a drawnOnce from another's colours is stale.
var themeGen int

func mark(id, s string) string {
	if s == "" {
		return s
	}
	zid := id + "#" + strconv.Itoa(len(marked))
	marked = append(marked, zid)
	return zone.Mark(zid, s)
}

// markLines marks every line of s separately with id, so a block that
// is later cut into lines (scrolling) still resolves.
func markLines(id, s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = mark(id, l)
	}
	return strings.Join(lines, "\n")
}

// markRow marks every line of a list row padded to w columns, so a tap
// anywhere across the row hits it, not only on its text.
func markRow(id, s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if gap := w - lipgloss.Width(l); gap > 0 {
			l += strings.Repeat(" ", gap)
		}
		lines[i] = mark(id, l)
	}
	return strings.Join(lines, "\n")
}

// hits returns the ids under the pointer, smallest zone first.
func hits(m tea.MouseMsg) []string {
	type hit struct {
		id   string
		area int
	}
	var hs []hit
	for _, zid := range marked {
		z := zone.Get(zid)
		if !z.InBounds(m) {
			continue
		}
		id := zid[:strings.LastIndex(zid, "#")]
		hs = append(hs, hit{id, (z.EndX - z.StartX + 1) * (z.EndY - z.StartY + 1)})
	}
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].area < hs[j].area })
	var out []string
	seen := map[string]bool{}
	for _, h := range hs {
		if !seen[h.id] {
			seen[h.id] = true
			out = append(out, h.id)
		}
	}
	return out
}

// keyMsg turns a key name as the hints spell it into a key press, or
// reports false for names that aren't one key ("↑↓", "type").
func keyMsg(name string) (tea.KeyPressMsg, bool) {
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"del": tea.KeyDelete, "delete": tea.KeyDelete, "backspace": tea.KeyBackspace,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"↑": tea.KeyUp, "↓": tea.KeyDown, "←": tea.KeyLeft, "→": tea.KeyRight,
		"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	}
	if c, ok := named[name]; ok {
		return tea.KeyPressMsg{Code: c}, true
	}
	switch name {
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, true
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, true
	}
	if c, ok := strings.CutPrefix(name, "ctrl+"); ok && len(c) == 1 && c[0] >= 'a' && c[0] <= 'z' {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}, true
	}
	if r := []rune(name); len(r) == 1 {
		return tea.KeyPressMsg{Code: r[0], Text: name}, true
	}
	return tea.KeyPressMsg{}, false
}

// keyLink renders a key name as a clickable hint. Combined hints are
// split into their keys: "↑↓" → ↑ and ↓, "tab/↑↓" → tab, ↑ and ↓.
func keyLink(name string) string {
	if strings.Contains(name, "/") && len(name) > 1 {
		parts := strings.Split(name, "/")
		for i, p := range parts {
			parts[i] = keyLink(p)
		}
		return strings.Join(parts, sKey.Render("/"))
	}
	if r := []rune(name); len(r) == 2 && strings.ContainsRune("↑←", r[0]) {
		return keyLink(string(r[0])) + keyLink(string(r[1]))
	}
	if _, ok := keyMsg(name); !ok {
		return sKey.Render(name)
	}
	return mark("key:"+name, sKey.Render(shownKey(name)))
}

// rowClick handles a click on a list row id "<prefix><n>": it moves the
// cursor to the row and reports whether the row was already selected.
func rowClick(id, prefix string, cursor *int, n int) (row int, again, ok bool) {
	rest, found := strings.CutPrefix(id, prefix)
	if !found {
		return 0, false, false
	}
	i, err := strconv.Atoi(rest)
	if err != nil || i < 0 || i >= n {
		return 0, false, false
	}
	again = *cursor == i
	*cursor = i
	return i, again, true
}

func (a *App) mouse(m tea.MouseMsg) (tea.Model, tea.Cmd) {
	ids := hits(m)
	onSide := false
	for _, id := range ids {
		onSide = onSide || strings.HasPrefix(id, "side:")
	}
	b := m.Mouse().Button
	switch m.(type) {
	case tea.MouseReleaseMsg:
		a.dragging, a.globeX = false, -1
		return a, nil
	case tea.MouseMotionMsg:
		if a.dragging && b == tea.MouseLeft { // dragging the scrollbar's thumb
			b := lastBar
			size, _ := b.thumb(0)
			was := tops[b.key].top
			b.scrollTo(((m.Mouse().Y-a.dragY)*(b.n-b.fit) + (b.h-size)/2) / max(1, b.h-size))
			a.sameView = tops[b.key].top == was // moved within a row's worth: nothing to draw
			return a, nil
		}
		if fs, ok := a.cur().(*fedScreen); ok && b == tea.MouseLeft && fedPics[fs.pic] == "globe" {
			if a.globeX >= 0 {
				globeSpin -= 3 * float64(m.Mouse().X-a.globeX) // the globe follows the hand
			}
			a.globeX = m.Mouse().X
		}
		if b == tea.MouseNone {
			a.hover = a.hoverText(ids)
		}
		return a, nil
	case tea.MouseWheelMsg:
		if b != tea.MouseWheelUp && b != tea.MouseWheelDown {
			return a, nil
		}
		if a.menuOpen && a.compact() {
			if b == tea.MouseWheelUp {
				a.menuTop = max(0, a.menuTop-3)
			} else {
				a.menuTop += 3
			}
			return a, nil
		}
		if onSide && !a.compact() {
			if b == tea.MouseWheelUp {
				a.sideTop = max(0, a.sideTop-3)
			} else {
				a.sideTop += 3 // the sidebar keeps it in range
			}
			a.sideWheeled = true
			return a, nil
		}
		if onSide || a.menuOpen || a.sheetOpen || a.cur().typing() && !a.wheelOK() {
			return a, nil
		}
		if sc, ok := a.cur().(cardScroller); ok && firstWith(ids, "card:") != "" { // over the card: it scrolls, not the list
			sc.scrollCard(map[bool]int{true: -3, false: 3}[b == tea.MouseWheelUp])
			return a, nil
		}
		if lastBar.n > 0 && (firstWith(ids, "row:") != "" || firstWith(ids, "sbar:") != "") { // over a list that scrolls: the view moves, not the cursor
			lastBar.scrollTo(tops[lastBar.key].top + map[bool]int{true: -3, false: 3}[b == tea.MouseWheelUp])
			return a, nil
		}
		k := tea.KeyPressMsg{Code: tea.KeyDown}
		if b == tea.MouseWheelUp {
			k.Code = tea.KeyUp
		}
		return a, a.cur().update(k)
	case tea.MouseClickMsg:
		if a.pop.open {
			if n, ok := strings.CutPrefix(firstWith(ids, "pop:"), "pop:"); ok && b == tea.MouseLeft {
				i, _ := strconv.Atoi(n)
				return a.runPopup(i)
			}
			a.pop.open = false // a click elsewhere closes it
			if b == tea.MouseLeft {
				return a, nil
			}
		}
		if b == tea.MouseRight {
			a.openPopup(ids, m.Mouse().X, m.Mouse().Y)
			return a, nil
		}
		if k, ok := strings.CutPrefix(firstWith(ids, "sbar:"), "sbar:"); ok && b == tea.MouseLeft {
			i, _ := strconv.Atoi(k)
			size, at := lastBar.thumb(tops[lastBar.key].top)
			grab := i - at // held where it was grabbed, as in other apps
			if grab < 0 || grab >= size {
				grab = size / 2 // off the thumb: it jumps there, centred
			}
			a.dragging, a.dragY = true, m.Mouse().Y-i+grab // the bar's top and the grab: the thumb's top is the mouse less dragY
			return a.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: m.Mouse().X, Y: m.Mouse().Y})
		}
		if b == tea.MouseLeft && a.rangeClick(ids, m.Mouse()) {
			return a, nil
		}
		if b == tea.MouseLeft {
			return a.tap(mapCells(ids, m))
		}
	}
	return a, nil
}

// mapCells puts the column clicked into a map row's id: "mapc:<row>"
// becomes "mapc:<row>:<col>", in cells from the map's left.
func mapCells(ids []string, m tea.MouseMsg) []string {
	for _, zid := range marked {
		if !strings.HasPrefix(zid, "mapc:") {
			continue
		}
		if z := zone.Get(zid); z.InBounds(m) {
			id := zid[:strings.LastIndex(zid, "#")]
			if i := slices.Index(ids, id); i >= 0 {
				ids[i] = id + ":" + strconv.Itoa(m.Mouse().X-z.StartX)
			}
		}
	}
	return ids
}

// firstWith is the first of ids starting with prefix, or "".
func firstWith(ids []string, prefix string) string {
	for _, id := range ids {
		if strings.HasPrefix(id, prefix) {
			return id
		}
	}
	return ""
}

// tap acts on a click on ids, smallest first.
func (a *App) tap(ids []string) (tea.Model, tea.Cmd) {
	for _, id := range ids {
		switch id {
		case "tip:others":
			return a, a.openSwitcher()
		case "app:menu":
			a.menuOpen, a.sheetOpen, a.menuTop, a.menuKeys = !a.menuOpen, false, 0, false
			return a, nil
		case "app:sheet":
			a.sheetOpen, a.menuOpen = !a.sheetOpen, false
			return a, nil
		case "app:layout":
			a.cycleLayout()
			return a, nil
		case "app:theme":
			cycleTheme()
			return a, nil
		}
		if id == "drawer" && !a.gotoOpen && !a.menuOpen && !a.sheetOpen {
			return a, a.jump(a.index("Deploy"))
		}
		if screen, ok := strings.CutPrefix(id, "change:"); ok && !a.gotoOpen && !a.menuOpen && !a.sheetOpen {
			return a, a.jump(a.index(screen))
		}
		if n, ok := strings.CutPrefix(id, "tab:"); ok && !a.gotoOpen && !a.menuOpen && !a.sheetOpen {
			if i, _ := strconv.Atoi(n); i < len(a.tabs) {
				return a, a.jump(a.index(a.tabs[i]))
			}
		}
		if pin, ok := strings.CutPrefix(id, "pin:"); ok && !a.gotoOpen && !a.menuOpen && !a.sheetOpen {
			if marksHere()[pin].Room {
				return a, a.showRoom(pin)
			}
			return a, a.showPerson(pin)
		}
		if n, ok := strings.CutPrefix(id, "goto:"); ok && a.gotoOpen {
			a.gotoSel, _ = strconv.Atoi(n)
			return a.gotoKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if n, ok := strings.CutPrefix(id, "viewpick:"); ok && a.views.open && !a.views.naming {
			a.views.cur, _ = strconv.Atoi(n)
			return a.viewsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if n, ok := strings.CutPrefix(id, "colpick:"); ok && a.colsOpen {
			a.colsCur, _ = strconv.Atoi(n)
			return a.colsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if a.gotoOpen && !strings.HasPrefix(id, "key:") {
			continue
		}
		if (a.menuOpen || a.sheetOpen) && !strings.HasPrefix(id, "side:") && !strings.HasPrefix(id, "key:") {
			continue // the screen under the menu isn't shown
		}
		if !strings.HasPrefix(id, "side:") {
			a.sideFocus = false // a click on the screen takes the keys back to it
		}
		if name, ok := strings.CutPrefix(id, "key:"); ok {
			if k, ok := keyMsg(name); ok {
				return a.Update(k)
			}
		}
		if strings.HasPrefix(id, "side:") {
			return a, a.sideClick(id)
		}
		if c, ok := a.cur().(clicker); ok {
			if cmd, done := c.click(id); done {
				return a, cmd
			}
		}
		if fh, ok := a.cur().(formHolder); ok {
			if f := fh.activeForm(); f != nil {
				if cmd, done := f.click(id); done {
					return a, cmd
				}
			}
		}
	}
	return a, nil
}

// wheelOK reports whether ↑↓ only move around on the current screen even
// while it takes typing (a form's text field), so the wheel can send them.
func (a *App) wheelOK() bool {
	if fh, ok := a.cur().(formHolder); ok {
		return fh.activeForm() != nil // in a box, ↓ runs down its lines and on out
	}
	return false
}

func (a *App) sideClick(id string) tea.Cmd {
	inMenu, focus := a.menuOpen, a.sideFocus
	a.menuOpen, a.sideFocus = false, false
	if id == "side:fold" {
		a.toggleSidebar()
		return nil
	}
	rest := strings.TrimPrefix(id, "side:")
	kind, arg, _ := strings.Cut(rest, ":")
	switch kind {
	case "step":
		n, err := strconv.Atoi(arg)
		if err != nil || a.screens[n].name() == "Deploy" {
			return nil // a deploy starts from Review
		}
		return a.jump(n)
	case "manage":
		if !a.cfg.Installed() && !a.cfg.APIOnly && arg != "Servers" {
			a.status = sWarn.Render("! set up and deploy the server first; Manage works on an installed server")
			return nil
		}
		return a.jump(a.index(arg))
	case "server":
		if arg == config.Active() {
			return a.jump(a.index("Servers"))
		}
		c, err := config.LoadFile(config.ProfilePath(arg))
		if err != nil {
			a.status = sBad.Render("✗ " + err.Error())
			return nil
		}
		return a.switchServer(switchServerMsg{name: arg, cfg: c})
	case "test":
		return a.jump(a.index("Test"))
	case "host":
		return a.jump(a.index("Host"))
	case "mirrors":
		n, _ := strconv.Atoi(arg)
		a.screens[a.index("Mirrors")].(*mirrorsScreen).show(n)
		return a.jump(a.index("Mirrors"))
	case "group":
		a.toggleGroup(arg)
		a.menuOpen, a.sideFocus = inMenu, focus
		return nil
	case "head":
		if inMenu || !a.compact() && !a.sidebarRail() {
			// The full menu: the heading folds or unfolds its section alone.
			for sec, name := range sectionNames {
				if name == arg {
					a.toggleSection(sec)
				}
			}
			a.menuOpen, a.sideFocus = inMenu, focus
			return nil
		}
		switch arg {
		case "setup":
			if a.section() != sideSetup {
				return a.jump(a.index("Server"))
			}
		case "manage":
			return a.sideClick("side:manage:Manage")
		case "tools":
			if a.section() != sideTools {
				return a.jump(a.index("Mirrors"))
			}
		case "servers":
			return a.jump(a.index("Servers"))
		}
	}
	return nil
}
