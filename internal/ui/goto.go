package ui

import (
	"fmt"
	"slices"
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
		us.cursor = max(0, slices.IndexFunc(us.rows(), func(r userRow) bool { return r.u != nil && r.u.ID == id }))
	}
	return cmd
}

// showRoom opens Rooms narrowed to a room.
func (a *App) showRoom(id string) tea.Cmd {
	cmd := a.sideClick("side:manage:Rooms")
	if rs, ok := a.cur().(*roomsScreen); ok {
		rs.search.SetValue(id)
		rs.shape = 0
		rs.sortRooms("")
		rs.cursor = max(0, slices.IndexFunc(rs.list, func(r deploy.Room) bool { return r.ID == id }))
	}
	return cmd
}

// ── Go to ──────────────────────────────────────────────────────────
//
// ctrl+k, from anywhere: type a few letters of a screen, a Manage action,
// a person or a room, and enter goes there. It goes the way the menu does (sideClick),
// so a running deploy and a server not installed yet stop it the same way.

type gotoEntry struct {
	label  string
	id     string             // a menu id
	act    string             // or a Manage action
	dot    string             // drawn before the label: a server's number and health
	user   string             // or a person, shown in Users
	room   string             // or a room, shown in Rooms
	key    string             // then pressed there, on it
	recipe string             // or a recipe's verb and name (recipes.go)
	view   string             // or a saved view of the screen (views.go)
	pu     *deploy.MatrixUser // the person or room, for the preview
	pr     *deploy.Room
}

// on is the person or room under the cursor, for an entry's key to act on.
func (a *App) on() string {
	switch s := a.cur().(type) {
	case *usersScreen:
		if r, ok := s.current(); ok && r.u != nil {
			return r.u.ID
		}
	case *roomsScreen:
		if r, ok := s.current(); ok {
			return r.ID
		}
	}
	return ""
}

// press presses an entry's key once it got where it meant: want is the
// person or room it's about, or the screen.
func (a *App) press(cmd tea.Cmd, key, want string) (tea.Model, tea.Cmd) {
	k, ok := keyMsg(key)
	if !ok || a.on() != want && a.cur().name() != want {
		return a, cmd
	}
	m, c := a.Update(k)
	return m, tea.Batch(cmd, c)
}

func (a *App) openGoto() {
	in := textinput.New()
	in.Prompt = sAccent.Render("› ")
	in.Placeholder = "a screen, an action, a person or a room, e.g. backup"
	inputStyles(&in, lipgloss.NewStyle(), lipgloss.NewStyle().Foreground(cText), lipgloss.NewStyle().Foreground(cFaint))
	in.Focus()
	a.gotoIn, a.gotoSel, a.gotoOpen, a.gotoFind, a.gotoServers, a.noting = in, 0, true, a.findables(), false, ""
	a.menuOpen, a.sheetOpen, a.sideFocus = false, false, false
}

func (a *App) gotoTitle() string {
	if a.noting != "" {
		return "Note on " + a.noting
	}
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
	for _, e := range []gotoEntry{{label: "Users › new person", id: "side:manage:Users", key: "n"},
		{label: "Users › server notice", id: "side:manage:Users", key: "m"},
		{label: "Sign-up tokens › new token", id: "side:manage:Tokens", key: "n"}} {
		if !manageHidden(a.cfg, strings.TrimPrefix(e.id, "side:manage:")) {
			es = append(es, e)
		}
	}
	if a.recording != nil { // saving it is what ctrl+k is opened for now
		es = append(a.recipeEntries(), es...)
	} else {
		es = append(es, a.recipeEntries()...)
	}
	es = append(es, viewEntries()...)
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
					who := strings.TrimSpace(u.DisplayName + "  " + u.ID)
					es = append(es, gotoEntry{label: "Person › " + who, user: u.ID, pu: &u},
						gotoEntry{label: map[bool]string{true: "Reactivate › ", false: "Deactivate › "}[u.Deactivated] + who, user: u.ID, key: "d", pu: &u},
						gotoEntry{label: "Sign out › " + who, user: u.ID, key: "s", pu: &u},
						gotoEntry{label: "Rename › " + who, user: u.ID, key: "e", pu: &u})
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
			what := strings.TrimSpace(r.Title() + "  " + r.Alias)
			es = append(es, gotoEntry{label: "Room › " + what, room: r.ID, pr: &r},
				gotoEntry{label: map[bool]string{true: "Unblock › ", false: "Block › "}[r.Blocked] + what, room: r.ID, key: "b", pr: &r},
				gotoEntry{label: "Rename › " + what, room: r.ID, key: "e", pr: &r},
				gotoEntry{label: "Delete old history › " + what, room: r.ID, key: "h", pr: &r})
		}
	}
	return es
}

// gotoMatches are the entries holding every word typed, in any order;
// people and rooms only once something is typed, so they don't bury the rest.
func (a *App) gotoMatches() []gotoEntry {
	if a.noting != "" {
		return nil
	}
	words := strings.Fields(strings.ToLower(a.gotoIn.Value()))
	es := a.gotoEntries()
	if len(words) > 0 {
		es = append(es, a.gotoFind...)
	} else if !a.gotoServers && a.recording == nil {
		es = append(pinnedEntries(), withRecent(es, a.gotoFind)...)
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
	if a.noting != "" && m.String() == "enter" {
		a.gotoOpen = false
		a.saveNote()
		return a, nil
	}
	switch m.String() {
	case "esc", "ctrl+k", "alt+s", "ctrl+c":
		a.gotoOpen, a.noting = false, ""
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
		e := ms[min(a.gotoSel, len(ms)-1)]
		if e.recipe == "save:" {
			return a, nil // a name first
		}
		a.gotoOpen = false
		if !a.gotoServers {
			noteVisit(e.label)
		}
		switch {
		case e.recipe != "":
			return a.runRecipeEntry(e)
		case e.view != "":
			cmd := a.sideClick(e.id)
			screen := strings.TrimPrefix(e.id, "side:manage:")
			if v, ok := a.cur().(viewable); ok && a.cur().name() == screen {
				if i := slices.IndexFunc(loadViews()[screen], func(s savedView) bool { return s.Name == e.view }); i >= 0 {
					a.useSaved(v, loadViews()[screen][i])
				}
			}
			return a, cmd
		case e.user != "":
			return a.press(a.showPerson(e.user), e.key, e.user)
		case e.room != "":
			return a.press(a.showRoom(e.room), e.key, e.room)
		case e.id == "side:server:"+config.Active():
			return a, nil // already on it
		case e.act == "":
			return a.press(a.sideClick(e.id), e.key, strings.TrimPrefix(e.id, "side:manage:"))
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
	ms := a.gotoMatches()
	if a.gotoSel < len(ms) && w >= 90 { // the person or room picked, as their screen's card shows them
		cw, card := min(52, w*2/5), ""
		switch e := ms[a.gotoSel]; {
		case e.pu != nil:
			card = a.screens[a.index("Users")].(*usersScreen).card(userRow{u: e.pu}, cw, h)
		case e.pr != nil:
			card = a.screens[a.index("Rooms")].(*roomsScreen).card(*e.pr, cw, h)
		}
		if card != "" {
			const rest = "More comes once the cursor rests here." // not here: enter goes to where it does
			card = strings.Replace(card, rest, fmt.Sprintf("%-*s", len(rest), "enter shows more there."), 1)
			return lipgloss.JoinHorizontal(lipgloss.Top, a.gotoList(ms, w-cw-2, h), "  ", card)
		}
	}
	return a.gotoList(ms, w, h)
}

// gotoList is the box and the matches, w wide.
func (a *App) gotoList(ms []gotoEntry, w, h int) string {
	a.gotoIn.SetWidth(max(10, min(w, maxFormWidth)-4))
	lines := []string{a.gotoIn.View(), ""}
	switch {
	case a.noting != "":
		lines = append(lines, sMuted.Render("  enter keeps it, on this machine only"))
	case len(ms) == 0:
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
