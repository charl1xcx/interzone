package ui

import (
	"reflect"
	"slices"
	"unsafe"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// ── Where you left off ─────────────────────────────────────────────
//
// Each server's screen, tabs, list settings (as V saves them: sort,
// filters, search) and selected row are kept on quitting and on
// switching away, and come back the next time.

type place struct {
	Screen string
	Tabs   []string          `json:",omitempty"`
	View   map[string]string `json:",omitempty"`
	Cursor int               `json:",omitempty"`
	Menu   bool              `json:",omitempty"` // quit in the menu
}

// cursorOf is a screen's selected row, nil if it has none.
func cursorOf(s screen) *int {
	v := reflect.ValueOf(s)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil
	}
	f := v.Elem().FieldByName("cursor")
	if !f.IsValid() || f.Kind() != reflect.Int {
		return nil
	}
	return (*int)(unsafe.Pointer(f.UnsafeAddr()))
}

// SavePlace keeps where the active server's screens are, for next time.
func (a *App) SavePlace() {
	if a.simple || !(a.cfg.Installed() || a.cfg.APIOnly) {
		return
	}
	p := place{Screen: a.cur().name(), Tabs: a.tabs, Menu: a.inMenu()}
	if v, ok := a.cur().(viewable); ok {
		p.View = v.viewState()
	}
	if c := cursorOf(a.cur()); c != nil {
		p.Cursor = *c
	}
	saveCache("place", p)
}

// placeFor is a server's kept place, if it can still be gone to.
func (a *App) placeFor(server string, c *config.Config) (place, bool) {
	p, _, ok := loadCacheOf[place](server, "place")
	if !ok || p.Screen == "" || p.Screen == "Servers" || !c.Installed() && !c.APIOnly || manageHidden(c, p.Screen) {
		return p, false
	}
	if i := a.index(p.Screen); a.screens[i].name() != p.Screen || !a.isTool(i) && p.Screen != "Manage" && p.Screen != "Welcome" {
		return p, false
	}
	p.Tabs = slices.DeleteFunc(slices.Clone(p.Tabs), func(s string) bool { return manageHidden(c, s) || a.screens[a.index(s)].name() != s })
	return p, true
}

// resume opens the active server where it was left; Init calls it.
func (a *App) resume() tea.Cmd {
	p, ok := a.placeFor(config.Active(), a.cfg)
	a.menuNext = p.Menu && !a.simple
	if a.simple || !ok {
		return a.cur().enter(a.cfg)
	}
	a.step, a.tabs = a.index(p.Screen), p.Tabs
	a.openSection(a.section())
	cmd := a.cur().enter(a.cfg)
	a.usePlace(p)
	return cmd
}

// usePlace puts the screen just entered back as p left it: its list's
// settings and selected row.
func (a *App) usePlace(p place) {
	if a.cur().name() != p.Screen {
		return
	}
	if v, ok := a.cur().(viewable); ok && p.View != nil {
		v.useView(p.View)
	}
	if c := cursorOf(a.cur()); c != nil {
		*c = p.Cursor // lists clamp it to what they hold when they load
	}
}
