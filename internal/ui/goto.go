package ui

import (
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// showPerson opens Users narrowed to someone; esc shows everyone.
func (a *App) showPerson(id string) tea.Cmd {
	cmd := a.sideClick("side:manage:Users")
	if us, ok := a.cur().(*usersScreen); ok {
		us.search.SetValue(id)
		us.cursor = 0
	}
	return cmd
}

// showRoom opens Rooms narrowed to a room.
func (a *App) showRoom(id string) tea.Cmd {
	cmd := a.sideClick("side:manage:Rooms")
	if rs, ok := a.cur().(*roomsScreen); ok {
		rs.search.SetValue(id)
		rs.cursor, rs.shape = 0, 0
		rs.sortRooms("")
	}
	return cmd
}

// ── Go to ──────────────────────────────────────────────────────────
//
// ctrl+k, from anywhere: type a few letters of a screen, a Manage action,
// a person or a room, and enter goes there. It goes the way the menu does (sideClick),
// so a running deploy and a server not installed yet stop it the same way.

type gotoEntry struct {
	label string
	id    string // a menu id
	act   string // or a Manage action
	dot   string // drawn before the label: a server's number and health
	user  string // or a person, shown in Users
	room  string // or a room, shown in Rooms
}

func (a *App) openGoto() {
	in := textinput.New()
	in.Prompt = sAccent.Render("› ")
	in.Placeholder = "a screen, an action, a person or a room, e.g. backup"
	inputStyles(&in, lipgloss.NewStyle(), lipgloss.NewStyle().Foreground(cText), lipgloss.NewStyle().Foreground(cFaint))
	in.Focus()
	a.gotoIn, a.gotoSel, a.gotoOpen, a.gotoFind, a.gotoServers = in, 0, true, a.findables(), false
	a.menuOpen, a.sheetOpen, a.sideFocus = false, false, false
}

func (a *App) gotoTitle() string {
	if a.gotoServers {
		return "Switch server"
	}
	return "Go to"
}

func (a *App) gotoEntries() []gotoEntry {
	if a.gotoServers {
		return a.serverEntries()
	}
	var es []gotoEntry
	for i, s := range a.wizard() {
		if s.name() != "Deploy" {
			es = append(es, gotoEntry{label: "Setup › " + s.name(), id: "side:step:" + strconv.Itoa(i+1)})
		}
	}
	for _, m := range manageMenu {
		if manageHidden(a.cfg, m.screen) {
			continue
		}
		es = append(es, gotoEntry{label: "Manage › " + m.label, id: "side:manage:" + m.screen})
	}
	if a.cfg.Installed() {
		ms := a.screens[a.index("Manage")].(*manageScreen)
		ms.cfg = a.cfg
		for _, act := range ms.actions() {
			if act.disabled == "" && actionScreens[act.id] == "" { // those are listed above
				es = append(es, gotoEntry{label: "Manage › " + act.title, act: act.id})
			}
		}
	}
	for i, t := range mirrorsTabs {
		es = append(es, gotoEntry{label: "Mirrors › " + t, id: "side:mirrors:" + strconv.Itoa(i)})
	}
	es = append(es, gotoEntry{label: "Test servers", id: "side:test:"})
	es = append(es, gotoEntry{label: "Host for IPFS", id: "side:host:"})
	for _, p := range config.Profiles() {
		if p.Name != config.Active() {
			es = append(es, gotoEntry{label: "Servers › switch to " + p.Name, id: "side:server:" + p.Name})
		}
	}
	return es
}

// findables are the people and rooms Users and Rooms last loaded for this
// server, read once as the box opens.
func (a *App) findables() []gotoEntry {
	var es []gotoEntry
	if !manageHidden(a.cfg, "Users") {
		us := a.screens[a.index("Users")].(*usersScreen)
		list := us.list
		if us.server != config.Active() || list == nil {
			if l, _, ok := loadCache[deploy.UserList]("userlist"); ok {
				list = &l
			}
		}
		if list != nil {
			for _, u := range list.Users {
				if u.Person() {
					es = append(es, gotoEntry{label: "Person › " + strings.TrimSpace(u.DisplayName+"  "+u.ID), user: u.ID})
				}
			}
		}
	}
	if !manageHidden(a.cfg, "Rooms") {
		rs := a.screens[a.index("Rooms")].(*roomsScreen)
		rooms := rs.all
		if rs.server != config.Active() || !rs.loaded {
			rooms, _, _ = loadCache[[]deploy.Room]("rooms")
		}
		for _, r := range rooms {
			es = append(es, gotoEntry{label: "Room › " + strings.TrimSpace(r.Title()+"  "+r.Alias), room: r.ID})
		}
	}
	return es
}

// gotoMatches are the entries holding every word typed, in any order;
// people and rooms only once something is typed, so they don't bury the rest.
func (a *App) gotoMatches() []gotoEntry {
	words := strings.Fields(strings.ToLower(a.gotoIn.Value()))
	es := a.gotoEntries()
	if len(words) > 0 {
		es = append(es, a.gotoFind...)
	}
	var out []gotoEntry
next:
	for _, e := range es {
		for _, w := range words {
			if !strings.Contains(strings.ToLower(e.label), w) {
				continue next
			}
		}
		out = append(out, e)
	}
	return out
}

func (a *App) gotoKey(m tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ms := a.gotoMatches()
	if n := m.String(); a.gotoServers && len(n) == 1 && n >= "1" && n <= "9" && a.gotoIn.Value() == "" {
		if i := int(n[0] - '1'); i < len(ms) {
			a.gotoSel = i
			return a.gotoKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		return a, nil
	}
	switch m.String() {
	case "esc", "ctrl+k", "alt+s", "ctrl+c":
		a.gotoOpen = false
		return a, nil
	case "up", "ctrl+p", "shift+tab":
		a.gotoSel = max(0, a.gotoSel-1)
		return a, nil
	case "down", "ctrl+n", "tab":
		a.gotoSel = min(len(ms)-1, a.gotoSel+1)
		return a, nil
	case "enter":
		if len(ms) == 0 {
			return a, nil
		}
		a.gotoOpen = false
		e := ms[min(a.gotoSel, len(ms)-1)]
		switch {
		case e.user != "":
			return a, a.showPerson(e.user)
		case e.room != "":
			return a, a.showRoom(e.room)
		case e.id == "side:server:"+config.Active():
			return a, nil // already on it
		case e.act == "":
			return a, a.sideClick(e.id)
		}
		cmd := a.sideClick("side:manage:Manage")
		mg, ok := a.cur().(*manageScreen)
		if !ok {
			return a, cmd // busy, or not installed: sideClick said why
		}
		for i, act := range mg.actions() {
			if act.id != e.act {
				continue
			}
			mg.cursor = i
			if runsAtOnce[act.id] { // changes the server: a second enter runs it
				mg.armed, mg.armedKey = true, "enter"
				return a, cmd
			}
			return a, tea.Batch(cmd, mg.choose(act.id))
		}
		return a, cmd
	}
	var cmd tea.Cmd
	a.gotoIn, cmd = a.gotoIn.Update(m)
	a.gotoSel = 0
	return a, cmd
}

func (a *App) gotoView(w, h int) string {
	a.gotoIn.SetWidth(max(10, min(w, maxFormWidth)-4))
	lines := []string{a.gotoIn.View(), ""}
	ms := a.gotoMatches()
	if len(ms) == 0 {
		lines = append(lines, sMuted.Render("  nothing called that"))
	}
	room := max(1, h-len(lines))
	top := max(0, min(a.gotoSel-room+1, len(ms)-room))
	for i := top; i < min(len(ms), top+room); i++ {
		dot, lw := "", w-2
		if ms[i].dot != "" {
			dot = ms[i].dot + " "
			lw -= lipgloss.Width(dot)
		}
		row := "  " + dot + sTitle.Render(truncate(ms[i].label, lw))
		if i == a.gotoSel {
			row = sAccent.Render("▌ ") + dot + sFocus.Render(truncate(ms[i].label, lw))
		}
		lines = append(lines, markRow("goto:"+strconv.Itoa(i), row, w))
	}
	return strings.Join(lines, "\n")
}
