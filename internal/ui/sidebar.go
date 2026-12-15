package ui

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Sidebar ────────────────────────────────────────────────────────
//
// A menu on the left showing where you are: the setup wizard's steps, the
// Manage screens, the tools (mirror checks, server tests, IPFS hosting)
// and the saved servers. Each section, and each group inside Manage and
// Tools, folds on its own: clicking a heading opens or closes just that
// one, and going to a screen opens its section and group without closing
// the others. The wheel scrolls it when it's taller than the window. ctrl+b
// folds the whole menu to a narrow rail of icons; narrow terminals always
// get the rail.

const (
	sidebarW     = 26
	sidebarRailW = 5
	sidebarMinW  = 100 // below this terminal width only the rail fits
)

type sideSection int

const (
	sideNone sideSection = iota
	sideSetup
	sideManage
	sideTools
	sideServers
)

var sectionNames = map[sideSection]string{sideSetup: "setup", sideManage: "manage", sideTools: "tools", sideServers: "servers"}

// menuGroups name the groups inside Manage and Tools, by key.
var menuGroups = map[string]string{"community": "Community", "network": "Network", "insights": "Insights", "safety": "Safety",
	"server": "Server", "mirrors": "Mirrors", "test": "Test", "host": "Host"}

func sideOpenFile() string { return filepath.Join(config.Dir(), "sidebar-open") }

// loadSideOpen reads which sections were left open, and which groups
// shut. Before anything was saved only Servers is open, and every group.
func loadSideOpen() (open map[sideSection]bool, shut map[string]bool) {
	b, err := os.ReadFile(sideOpenFile())
	if err != nil {
		return map[sideSection]bool{sideServers: true}, map[string]bool{}
	}
	open, shut = map[sideSection]bool{}, map[string]bool{}
	for _, name := range strings.Fields(string(b)) {
		if g, ok := strings.CutPrefix(name, "shut:"); ok {
			shut[g] = true
		}
		for sec, n := range sectionNames {
			if n == name {
				open[sec] = true
			}
		}
	}
	return open, shut
}

func (a *App) saveSideOpen() {
	var names []string
	for _, sec := range []sideSection{sideSetup, sideManage, sideTools, sideServers} {
		if a.sideOpen[sec] {
			names = append(names, sectionNames[sec])
		}
	}
	for _, g := range slices.Sorted(maps.Keys(menuGroups)) {
		if a.groupShut[g] {
			names = append(names, "shut:"+g)
		}
	}
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = os.WriteFile(sideOpenFile(), []byte(strings.Join(names, "\n")+"\n"), 0o600)
}

// openSection unfolds sec, leaving the others as they are.
func (a *App) openSection(sec sideSection) {
	if sec == sideNone || a.sideOpen[sec] {
		return
	}
	a.sideOpen[sec] = true
	a.saveSideOpen()
}

// toggleGroup folds or unfolds one group of a section.
func (a *App) toggleGroup(g string) {
	a.groupShut[g] = !a.groupShut[g]
	a.saveSideOpen()
}

// groupHere is the group the current screen is in, or "".
func (a *App) groupHere() string {
	switch a.section() {
	case sideManage:
		cur := a.manageCurrent()
		for _, m := range manageMenu {
			if m.screen == cur {
				return m.group
			}
		}
	case sideTools:
		return strings.ToLower(a.cur().name())
	}
	return ""
}

// toggleSection folds or unfolds sec alone.
func (a *App) toggleSection(sec sideSection) {
	a.sideOpen[sec] = !a.sideOpen[sec]
	a.saveSideOpen()
}

// apiOnlyScreens are what a server reached by its admin API only has.
var apiOnlyScreens = map[string]bool{"Manage": true, "Users": true, "Rooms": true, "Spaces": true, "Federations": true, "Reports": true, "Audit": true, "Logs": true}

// manageHidden is whether Manage leaves screen out for c's server.
func manageHidden(c *config.Config, screen string) bool {
	return c.APIOnly && !apiOnlyScreens[screen] ||
		(screen == "Users" || screen == "Rooms" || screen == "Spaces") && !deploy.HasAdminAPI(c) && !deploy.RoomAdmin(c) ||
		screen == "Federations" && !deploy.HasAdminAPI(c) ||
		(screen == "Live" || screen == "Media" || screen == "Reports") && c.Homeserver != "synapse" ||
		screen == "Tokens" && !c.UsesMAS()
}

// manageMenu is the Manage section, by group (a key of menuGroups).
var manageMenu = []struct{ screen, label, icon, group string }{
	{"Manage", "Overview", "⌂", ""},
	{"Users", "Users", "@", "community"},
	{"Rooms", "Rooms", "#", "community"},
	{"Spaces", "Spaces", "◇", "community"},
	{"Reports", "Reports", "⚐", "community"},
	{"Tokens", "Sign-up tokens", "⚿", "community"},
	{"Federations", "Federations", "⇄", "network"},
	{"Live", "Live map", "◉", "network"},
	{"Outside", "Seen from outside", "◎", "network"},
	{"Reach", "Reachability", "⇋", "network"},
	{"Dashboard", "Dashboard", "▦", "insights"},
	{"City", "City", "▟", "insights"},
	{"Trends", "Trends", "∿", "insights"},
	{"Audit", "Audit log", "▥", "insights"},
	{"Logs", "Logs", "≣", "insights"},
	{"Backups", "Backups", "◷", "safety"},
	{"Restore", "Restore", "↺", "safety"},
	{"Rollback", "Roll back", "↶", "safety"},
	{"Alerts", "Alerts", "⚑", "safety"},
	{"Updates", "What's new", "↻", "server"},
	{"Media", "Media", "▧", "server"},
	{"Tuning", "Fine-tune", "✎", "server"},
	{"Maintenance", "Maintenance", "⚒", "server"},
	{"Drift", "Drift check", "≠", "server"},
	{"Move", "Move server", "⇢", "server"},
	{"Servers", "Servers", "▤", "server"},
}

func sidebarStateFile() string { return filepath.Join(config.Dir(), "sidebar-collapsed") }

func loadSidebarCollapsed() bool {
	_, err := os.Stat(sidebarStateFile())
	return err == nil
}

func (a *App) toggleSidebar() {
	a.sideCollapsed = !a.sideCollapsed
	if a.sideCollapsed {
		_ = os.MkdirAll(config.Dir(), 0o700)
		_ = os.WriteFile(sidebarStateFile(), nil, 0o600)
	} else {
		_ = os.Remove(sidebarStateFile())
	}
}

// sidebarRail reports whether only the icon rail is shown.
func (a *App) sidebarRail() bool { return a.sideCollapsed || a.w < sidebarMinW }

func (a *App) sidebarWidth() int {
	if a.sidebarRail() {
		return sidebarRailW
	}
	return sidebarW
}

// section is the menu section the current screen belongs to.
func (a *App) section() sideSection {
	name := a.cur().name()
	switch {
	case a.step == 0:
		return sideNone
	case name == "Servers":
		return sideServers
	case name == "Mirrors", name == "Test", name == "Host":
		return sideTools
	case name == "Manage", a.isTool(a.step):
		return sideManage
	case name == "Deploy":
		if b := a.deployBack; a.screens[b].name() == "Manage" || a.isTool(b) {
			return sideManage
		}
	}
	return sideSetup
}

// arrived is the screens whose load or change ended while another one
// showed: a dot until they're opened.
var arrived = map[string]bool{}

// newser is a screen that knows it has something new: Reports waiting,
// servers met today.
type newser interface{ news() bool }

func (s *reportsScreen) news() bool { return newestReport(s.all) > s.seen }

// newestReport is the highest report ID, which Synapse gives in order.
func newestReport(rs []deploy.Report) (n int64) {
	for _, r := range rs {
		n = max(n, r.ID)
	}
	return n
}
func (s *fedScreen) news() bool { return len(s.fresh) > 0 }

func (a *App) isTool(i int) bool { _, ok := a.screens[i].(toolScreen); return ok }

// manageCurrent is the Manage entry to highlight: the screen itself, or
// the one a running action was started from.
func (a *App) manageCurrent() string {
	if a.cur().name() == "Deploy" {
		return a.screens[a.deployBack].name()
	}
	return a.cur().name()
}

func (a *App) sidebar(h int) string {
	if a.sidebarRail() {
		sec := a.section()
		icon := func(s sideSection, glyph string) string {
			if s == sec {
				return sAccent.Render("▌" + glyph)
			}
			return sFaint.Render(" " + glyph)
		}
		lines := []string{mark("side:head:setup", icon(sideSetup, "◇")), "", mark("side:head:manage", icon(sideManage, "◆")), "",
			mark("side:head:tools", icon(sideTools, "◈")), "", mark("side:head:servers", icon(sideServers, "▤"))}
		if !a.sideCollapsed {
			lines = append(lines, "", "", sFaint.Render(" ⋯")) // too narrow; ctrl+b does nothing here
		} else {
			lines = append(lines, "", "", mark("side:fold", sFaint.Render(" ›")))
		}
		return a.rail().Padding(0).Width(sidebarRailW).Height(h + 2).Render(strings.Join(lines, "\n"))
	}

	lines, here := a.menuLines(sidebarW - 4)
	// Taller than the window with many sections open: show the part
	// around where you are (or the selection), or where the wheel moved
	// it, rather than push the screen's header off the top.
	if room, n := h-3, len(lines); n > room && room >= 3 {
		top := max(0, min(here-room/2, n-room))
		if a.sideWheeled {
			top = max(0, min(a.sideTop, n-room))
		}
		a.sideTop = top
		lines = slices.Clone(lines[top : top+room])
		if top > 0 {
			lines[0] = sFaint.Render("  ▲ more")
		}
		if top+room < n {
			lines[room-1] = sFaint.Render("  ▼ more")
		}
	}
	// The layout switch and the fold hint sit at the bottom.
	body := strings.Join(lines, "\n")
	if gap := h - lipgloss.Height(body) - 3; gap > 0 {
		body += strings.Repeat("\n", gap)
	}
	body += "\n" + a.menuLink("app:layout", "◫", a.layoutName(), "  ctrl+l") + "\n" + a.menuLink("app:theme", "◐", themeName, "  ctrl+y") +
		"\n" + a.menuLink("side:fold", "◂", "fold", "") + sFaint.Render("   ctrl+b menu")
	return a.sideMemo.draw(body+strconv.Itoa(h), func() string { return a.rail().Padding(0, 1).Width(sidebarW).Height(h + 2).Render(body) })
}

// menuItem is one entry of the menu: its zone id, an icon already
// coloured, its label, a note under it, and whether it's where you are.
type menuItem struct {
	id, icon, label, sub string
	on, news             bool   // news: its screen has something new, a dot in the margin
	group                string // the group it's in, or that it heads
	head                 bool   // a group's heading
}

// grouped puts a group's heading before each run of items in one group,
// and drops the items of a shut group.
func (a *App) grouped(items []menuItem) []menuItem {
	var out []menuItem
	for i, it := range items {
		if it.group != "" && (i == 0 || items[i-1].group != it.group) {
			out = append(out, menuItem{id: "side:group:" + it.group, label: menuGroups[it.group], group: it.group, head: true})
		}
		if it.group == "" || !a.groupShut[it.group] {
			out = append(out, it)
		}
	}
	return out
}

// menuSection is a heading of the menu and, when it's open, its entries.
type menuSection struct {
	sec         sideSection
	icon, title string
	items       []menuItem
}

// menu is what the menu shows, for the sidebar's list and the compact
// layout's tiles alike.
func (a *App) menu() []menuSection {
	sec := a.section()
	setup := menuSection{sec: sideSetup, icon: "◇", title: "Setup"}
	if a.sideOpen[sideSetup] {
		for i, s := range a.wizard() {
			idx := i + 1
			it := menuItem{id: "side:step:" + strconv.Itoa(idx), icon: sFaint.Render("○"), label: s.name()}
			switch {
			case idx == a.step && sec == sideSetup:
				it.icon, it.on = sAccent.Render("◉"), true
			case idx < a.step && sec == sideSetup, sec != sideSetup && a.cfg.Installed():
				it.icon = sGood.Render("●")
			}
			setup.items = append(setup.items, it)
		}
	}

	title := "Manage"
	if a.cfg.Domain != "" {
		title = "Manage " + a.cfg.Domain
	}
	manage := menuSection{sec: sideManage, icon: "◆", title: title}
	if a.sideOpen[sideManage] {
		cur := ""
		if sec == sideManage {
			cur = a.manageCurrent()
		}
		for _, m := range manageMenu {
			if manageHidden(a.cfg, m.screen) {
				continue
			}
			it := menuItem{id: "side:manage:" + m.screen, icon: sMuted.Render(m.icon), label: m.label, on: m.screen == cur, group: m.group}
			if n, ok := a.screens[a.index(m.screen)].(newser); ok && m.screen != cur {
				it.news = n.news()
			}
			if m.screen == cur {
				delete(arrived, cur) // seen
			} else {
				it.news = it.news || arrived[m.screen]
			}
			if it.on {
				it.icon = sAccent.Render(m.icon)
				if a.cur().name() == "Deploy" {
					it.sub = a.deployLabel()
				}
			}
			manage.items = append(manage.items, it)
		}
		manage.items = a.grouped(manage.items)
	}

	tools := menuSection{sec: sideTools, icon: "◈", title: "Tools"}
	if a.sideOpen[sideTools] {
		here := a.cur().name()
		ms := a.screens[a.index("Mirrors")].(*mirrorsScreen)
		for i, t := range mirrorsTabs {
			it := menuItem{id: "side:mirrors:" + strconv.Itoa(i), icon: sFaint.Render("·"), label: t, on: here == "Mirrors" && ms.tab == i, group: "mirrors"}
			if ok, n := ms.tally(i); n > 0 {
				it.icon = sGood.Render("✓")
				if ok < n {
					it.icon = sBad.Render("✗")
				}
			}
			tools.items = append(tools.items, it)
		}
		ps := a.screens[a.index("Test")].(*probeScreen)
		tools.items = append(tools.items, menuItem{id: "side:test:", icon: sFaint.Render("·"), label: "Test servers", on: here == "Test", group: "test"})
		for _, r := range ps.results {
			it := menuItem{id: "side:test:" + r.name, icon: sFaint.Render("·"), label: r.name, group: "test"}
			if lv, done := r.tally(); done {
				it.icon = map[deploy.Level]string{deploy.Pass: sGood.Render("✓"), deploy.Warn: sWarn.Render("!"), deploy.Fail: sBad.Render("✗")}[lv]
			}
			tools.items = append(tools.items, it)
		}
		hs := a.screens[a.index("Host")].(*hostScreen)
		it := menuItem{id: "side:host:", icon: sFaint.Render("·"), label: "Host for IPFS", on: here == "Host", group: "host"}
		switch {
		case hs.running:
			it.icon = hs.spin.View()
		case hs.err != nil:
			it.icon = sBad.Render("✗")
		case hs.done:
			it.icon = sGood.Render("✓")
		}
		tools.items = a.grouped(append(tools.items, it))
	}

	servers := menuSection{sec: sideServers, icon: "▤", title: "Servers"}
	if a.sideOpen[sideServers] {
		profiles := savedServers()
		if len(profiles) == 0 {
			profiles = []config.Profile{{Name: config.DefaultProfile, Domain: a.cfg.Domain}}
		}
		for _, p := range profiles {
			active := p.Name == config.Active()
			it := menuItem{id: "side:server:" + p.Name, icon: sFaint.Render("○"), label: p.Name, on: active && sec == sideServers}
			if active {
				it.icon = sGood.Render("●")
				if a.health != nil && !a.health.Up { // its dot is the header's: red while it's down
					it.icon = sBad.Render("●")
				}
			}
			if p.Domain != "" && p.Name == config.DefaultProfile {
				it.label = p.Domain
			}
			servers.items = append(servers.items, it)
		}
	}
	if a.cfg.APIOnly {
		return []menuSection{manage, tools, servers} // nothing to set up or deploy
	}
	return []menuSection{setup, manage, tools, servers}
}

// menuHead is a section's heading: an arrow showing whether it's open.
func (a *App) menuHead(m menuSection, w int) string {
	arrow := "▸ "
	if a.sideOpen[m.sec] {
		arrow = "▾ "
	}
	title := truncate(m.title, w-2)
	if m.sec == a.section() {
		return sSection.Render(arrow + title)
	}
	return sFaint.Render(arrow) + sMuted.Render(title)
}

// menuLines are the sidebar's entries, inner columns wide, and the line
// of the selection, else of where you are.
func (a *App) menuLines(inner int) (lines []string, here int) {
	here = -1
	for i, m := range a.menu() {
		if i > 0 {
			lines = append(lines, "")
		}
		head := a.menuHead(m, inner)
		if id := "side:head:" + sectionNames[m.sec]; a.focused(id) {
			head = menuMarker() + a.menuHead(m, inner-1)
			here = len(lines)
		}
		lines = append(lines, mark("side:head:"+sectionNames[m.sec], head))
		for _, it := range m.items {
			if it.head {
				arrow := "▾ "
				if a.groupShut[it.group] {
					arrow = "▸ "
				}
				line := " " + sFaint.Render(arrow) + sFaint.Render(truncate(strings.ToUpper(it.label), inner-3)) // a heading, quieter than what it heads
				if a.focused(it.id) {
					line = menuMarker() + sFaint.Render(arrow) + sFocus.Render(truncate(it.label, inner-3))
					here = len(lines)
				}
				lines = append(lines, markRow(it.id, line, inner))
				continue
			}
			label := truncate(it.label, inner-4)
			if it.news { // room for " •", or the line wraps and the dot alone is the click target
				label = truncate(it.label, inner-6)
			}
			line := "  " + it.icon + " " + sMuted.Render(label)
			switch {
			case a.focused(it.id):
				line = menuMarker() + " " + it.icon + " " + sFocus.Render(label)
				here = len(lines)
			case it.on:
				line = sAccent.Render("▌") + " " + it.icon + " " + sTitle.Render(label)
				if here < 0 || !a.menuKeys {
					here = len(lines)
				}
			}
			if it.news {
				line += strings.Repeat(" ", max(1, inner-1-lipgloss.Width(line))) + sPink.Render("•")
			}
			lines = append(lines, markRow(it.id, line, inner))
			if it.sub != "" {
				lines = append(lines, "    "+sPink.Render("↳ ")+sSub.Render(truncate(it.sub, inner-6)))
			}
		}
	}
	return lines, max(here, 0)
}

// menuTiles is the compact layout's menu: each heading a full-width row
// to tap, and an open section's entries as tiles, two across when they
// fit.
func (a *App) menuTiles(inner int) string {
	cols := 1
	if inner >= 32 {
		cols = 2
	}
	a.menuCols, a.menuFocusLine = cols, -1
	var parts []string
	lines := func() int { return lipgloss.Height(strings.Join(parts, "\n")) }
	for _, m := range a.menu() {
		arrow := sFaint.Render("▸")
		if a.sideOpen[m.sec] {
			arrow = sFaint.Render("▾")
		}
		icon, title := sMuted.Render(m.icon), sMuted.Render(truncate(m.title, inner-6))
		if m.sec == a.section() {
			icon, title = sAccent.Render(m.icon), sSection.Render(truncate(m.title, inner-6))
		}
		id := "side:head:" + sectionNames[m.sec]
		if a.focused(id) {
			icon, title = menuMarker(), sFocus.Render(truncate(m.title, inner-6))
			a.menuFocusLine = lines()
		}
		head := icon + "  " + title
		head += strings.Repeat(" ", max(1, inner-lipgloss.Width(head)-1)) + arrow
		parts = append(parts, markRow(id, head, inner))
		if len(m.items) == 0 {
			continue
		}
		for _, run := range tileRuns(m.items) {
			if run[0].head {
				it := run[0]
				arrow, label := "▾ ", sSub.Render(it.label)
				if a.groupShut[it.group] {
					arrow = "▸ "
				}
				if a.focused(it.id) {
					a.menuFocusLine, label = lines(), sFocus.Render(it.label)
				}
				parts = append(parts, markRow(it.id, " "+sFaint.Render(arrow)+label, inner))
				continue
			}
			// A row of tiles at a time, so the selected one's line is known.
			for i := 0; i < len(run); i += cols {
				var tiles []func(w, h int) string
				for _, it := range run[i:min(len(run), i+cols)] {
					if a.focused(it.id) {
						a.menuFocusLine = lines()
					}
					tiles = append(tiles, menuTile(it.id, it.icon, it.label, it.sub, it.on, a.focused(it.id)))
				}
				parts = append(parts, tileGrid(tiles, inner, cols))
			}
		}
		parts = append(parts, "")
	}
	if a.focused("app:layout") || a.focused("app:theme") {
		a.menuFocusLine = lines()
	}
	return strings.Join(parts, "\n")
}

// tileRuns splits items at group headings: each heading alone, and the
// items between them together.
func tileRuns(items []menuItem) [][]menuItem {
	var runs [][]menuItem
	start := 0
	for i, it := range items {
		if it.head {
			if i > start {
				runs = append(runs, items[start:i])
			}
			runs = append(runs, items[i:i+1])
			start = i + 1
		}
	}
	if start < len(items) {
		runs = append(runs, items[start:])
	}
	return runs
}

// deployLabel names what the Deploy screen is running, for the sidebar.
func (a *App) deployLabel() string {
	ds, ok := a.cur().(*deployScreen)
	if !ok {
		return ""
	}
	t := actionTitles[ds.opts.Action]
	switch {
	case ds.running:
		return strings.TrimSuffix(t[0], "…")
	case ds.err != nil:
		return t[2]
	}
	return t[1]
}

// rail frames the sidebar with one rule on its right, in the accent while
// the keys go to it; the same size as a box, so nothing moves.
func (a *App) rail() lipgloss.Style {
	b := lipgloss.HiddenBorder()
	b.Right = "│"
	c := cFaint
	if a.sideFocus {
		c = cPurple
	}
	return lipgloss.NewStyle().Border(b).BorderForeground(c)
}
