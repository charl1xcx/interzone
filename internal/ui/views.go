package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// ── Saved views ────────────────────────────────────────────────────
//
// V on a list keeps its filters, sort and columns under a name, to come
// back to with enter; x forgets one. Kept per server, in the cache.

// viewable is a list whose settings make a view: its filters and sort,
// as text, and back.
type viewable interface {
	colScreen
	viewState() map[string]string
	useView(map[string]string)
}

type savedView struct {
	Name  string
	State map[string]string
	Cols  map[string]int // C's choices: 1 shown, 2 hidden
}

func loadViews() map[string][]savedView {
	v, _, _ := loadCache[map[string][]savedView]("views")
	if v == nil {
		v = map[string][]savedView{}
	}
	return v
}

// viewsPick is V's list: "save this view" first, then the saved ones.
type viewsPick struct {
	open   bool
	cur    int
	naming bool
	name   textinput.Model
}

func (a *App) openViews() {
	in := textinput.New()
	in.Prompt, in.Placeholder, in.CharLimit = "name: ", "inactive with big media…", 40
	a.views = viewsPick{open: true, name: in}
}

func (a *App) viewsKey(m tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	v, ok := a.cur().(viewable)
	if !ok {
		a.views.open = false
		return a, nil
	}
	screen := a.cur().name()
	all := loadViews()
	if a.views.naming {
		switch m.String() {
		case "esc":
			a.views.naming = false
			a.views.name.Blur()
		case "enter":
			name := strings.TrimSpace(a.views.name.Value())
			if name == "" {
				return a, nil
			}
			cols := map[string]int{}
			for _, c := range v.allCols()[1:] {
				cols[c.title] = viewPrefs()["col:"+screen+":"+c.title]
			}
			list := slices.DeleteFunc(all[screen], func(s savedView) bool { return s.Name == name }) // same name: replaced
			all[screen] = append(list, savedView{name, v.viewState(), cols})
			saveCache("views", all)
			a.views.open = false
			a.status = sGood.Render("✓ view “" + name + "” saved: V brings it back")
		default:
			var cmd tea.Cmd
			a.views.name, cmd = a.views.name.Update(m)
			return a, cmd
		}
		return a, nil
	}
	n := len(all[screen]) + 1
	switch m.String() {
	case "esc", "V", "q":
		a.views.open = false
	case "up", "k":
		a.views.cur = (a.views.cur + n - 1) % n
	case "down", "j":
		a.views.cur = (a.views.cur + 1) % n
	case "x":
		if i := a.views.cur - 1; i >= 0 {
			all[screen] = slices.Delete(all[screen], i, i+1)
			saveCache("views", all)
			a.views.cur = min(a.views.cur, len(all[screen]))
		}
	case "enter", "space":
		if a.views.cur == 0 {
			a.views.naming = true
			return a, a.views.name.Focus()
		}
		a.useSaved(v, all[screen][a.views.cur-1])
		a.views.open = false
	}
	return a, nil
}

// useSaved puts a saved view on the current screen, v.
func (a *App) useSaved(v viewable, sv savedView) {
	set := map[string]int{}
	for _, c := range v.allCols()[1:] {
		set["col:"+a.cur().name()+":"+c.title] = sv.Cols[c.title]
	}
	saveViewPrefs(set)
	v.useView(sv.State)
	a.status = sGood.Render("✓ " + sv.Name)
}

// viewEntries are ctrl+k's saved views: the screen opens with it.
func viewEntries() (es []gotoEntry) {
	all := loadViews()
	for _, screen := range slices.Sorted(maps.Keys(all)) {
		for _, sv := range all[screen] {
			es = append(es, gotoEntry{label: screen + " › view: " + sv.Name, id: "side:manage:" + screen, view: sv.Name})
		}
	}
	return es
}

func (a *App) viewsView(w, h int) string {
	screen := a.cur().name()
	saved := loadViews()[screen]
	lines := []string{sTitle.Render("Views of "+screen) + sMuted.Render("  enter uses one · x forgets it · esc closes"), ""}
	row := func(i int, s string) {
		line := "  " + s
		if i == a.views.cur {
			line = sAccent.Render("▸ ") + s
		}
		lines = append(lines, markRow("viewpick:"+fmt.Sprint(i), line, w))
	}
	if a.views.naming {
		row(0, a.views.name.View())
	} else {
		row(0, sAccent.Render("+ save this view"))
	}
	for i, sv := range saved {
		row(i+1, sTitle.Render(sv.Name)+"  "+sFaint.Render(viewSummary(sv)))
	}
	if len(saved) == 0 {
		lines = append(lines, "", sFaint.Render(truncate("A view keeps the list's filters, sort and columns, to come back to them in two keys.", w)))
	}
	return strings.Join(lines[:min(len(lines), max(1, h))], "\n")
}

// viewSummary is what a view sets, in short.
func viewSummary(sv savedView) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(sv.State)) {
		if v := sv.State[k]; v != "" && v != "0" && v != "false" {
			parts = append(parts, k+" "+v)
		}
	}
	return strings.Join(parts, " · ")
}

// Each list's view: what's in it, and taking it back.

func itoa(n int) string { return strconv.Itoa(n) }

func atoi(s string, n int) int { // s as a number below n, else 0
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 || v >= n {
		return 0
	}
	return v
}

func (s *usersScreen) viewState() map[string]string {
	return map[string]string{"filter": userFilters[s.filter], "sort": userSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev)}
}

func (s *usersScreen) useView(v map[string]string) {
	s.filter, s.sortBy = max(0, slices.Index(userFilters, v["filter"])), max(0, slices.Index(userSorts, v["sort"]))
	s.rev, s.cursor = v["reversed"] == "true", 0
}

func (s *roomsScreen) viewState() map[string]string {
	return map[string]string{"sort": roomSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev), "needing care": strconv.FormatBool(s.care), "picture": itoa(s.shape)}
}

func (s *roomsScreen) useView(v map[string]string) {
	s.sortBy, s.rev = max(0, slices.Index(roomSorts, v["sort"])), v["reversed"] == "true"
	s.care, s.shape, s.cursor = v["needing care"] == "true", atoi(v["picture"], len(roomViews)), 0
	s.sortRooms("")
}

func (s *fedScreen) viewState() map[string]string {
	return map[string]string{"sort": fedSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev), "status": fedStatuses[s.status],
		"country": s.countries.String(), "software": s.software, "picture": fedPics[s.pic]}
}

func (s *fedScreen) useView(v map[string]string) {
	s.sortBy, s.rev = max(0, slices.Index(fedSorts, v["sort"])), v["reversed"] == "true"
	s.status, s.countries, s.software = max(0, slices.Index(fedStatuses, v["status"])), parseCountries(v["country"]), v["software"]
	s.pic, s.cursor = max(0, slices.Index(fedPics, v["picture"])), 0
}

func (s *liveScreen) viewState() map[string]string {
	return map[string]string{"sort": liveSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev), "picture": fedPics[s.pic]}
}

func (s *liveScreen) useView(v map[string]string) {
	s.sortBy, s.rev, s.pic = max(0, slices.Index(liveSorts, v["sort"])), v["reversed"] == "true", max(0, slices.Index(fedPics, v["picture"]))
	if v["charts"] == "true" { // saved before the graph
		s.pic = slices.Index(fedPics, "charts")
	}
}

func (s *mediaScreen) viewState() map[string]string {
	return map[string]string{"sort": mediaSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev), "servers": strconv.FormatBool(s.servers)}
}

func (s *mediaScreen) useView(v map[string]string) {
	s.sortBy, s.rev = max(0, slices.Index(mediaSorts, v["sort"])), v["reversed"] == "true"
	s.servers, s.cursor = v["servers"] == "true", 0
}
