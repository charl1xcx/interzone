package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"interzone/internal/config"
)

// ── Cache ──────────────────────────────────────────────────────────
//
// What the Dashboard, Users and the logs picker last loaded from a server
// is kept on disk per server, so opening them shows it at once while the
// fresh copy loads.

type cached[T any] struct {
	Taken time.Time
	Data  T
}

func cachePath(name string) string { return cachePathOf(config.Active(), name) }

func cachePathOf(server, name string) string {
	return filepath.Join(config.Dir(), "cache", server, name+".json")
}

// loadCache reads what was saved under name for the active server.
func loadCache[T any](name string) (T, time.Time, bool) { return loadCacheOf[T](config.Active(), name) }

// loadCacheOf reads what was saved under name for a server.
func loadCacheOf[T any](server, name string) (data T, taken time.Time, ok bool) {
	b, err := os.ReadFile(cachePathOf(server, name))
	if err != nil {
		return data, taken, false
	}
	var c cached[T]
	if json.Unmarshal(b, &c) != nil {
		return data, taken, false
	}
	return c.Data, c.Taken, true
}

func saveCache[T any](name string, data T) { saveCacheOf(config.Active(), name, data) }

// saveCacheOf saves data under name for a server.
func saveCacheOf[T any](server, name string, data T) {
	b, err := json.Marshal(cached[T]{time.Now(), data})
	if err != nil {
		return
	}
	p := cachePathOf(server, name)
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		_ = os.WriteFile(p, b, 0o600)
	}
}

// ago says how long ago t was, roughly: "just now", "5m ago", "3h ago",
// "4d ago", "3mo ago".
func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d/(30*24*time.Hour)))
	}
	return fmt.Sprintf("%dy ago", int(d/(365*24*time.Hour)))
}

// viewPrefs are how the screens were last set to show this server (sort
// orders, filters, which picture), kept between runs.
func viewPrefs() map[string]int {
	key := cachePath("view")
	if prefsMemo.key != key {
		m, _, _ := loadCache[map[string]int]("view")
		prefsMemo.key, prefsMemo.m = key, m
	}
	if prefsMemo.m == nil {
		return map[string]int{}
	}
	return maps.Clone(prefsMemo.m)
}

// prefsMemo is the view settings as last read or saved: screens ask for
// them every frame, and reading the file each time cost a frame 2%.
var prefsMemo struct {
	key string
	m   map[string]int
}

// savedServers is config.Profiles, read again at most every 2 seconds:
// the sidebar and header ask every frame, and it reads every server's file.
func savedServers() []config.Profile {
	if serversMemo.dir != config.Dir() || time.Since(serversMemo.at) > 2*time.Second {
		serversMemo.dir, serversMemo.at, serversMemo.list = config.Dir(), time.Now(), config.Profiles()
	}
	return serversMemo.list
}

var serversMemo struct {
	dir  string
	at   time.Time
	list []config.Profile
}

// saveViewPrefs keeps a screen's settings among the others'.
func saveViewPrefs(set map[string]int) {
	m := viewPrefs()
	for k, v := range set {
		m[k] = v
	}
	saveCache("view", m)
	prefsMemo.key, prefsMemo.m = cachePath("view"), m
}

// pref is a saved setting n can hold, 0 if there's none or it's out of range.
func pref(m map[string]int, key string, n int) int {
	if v := m[key]; v >= 0 && v < n {
		return v
	}
	return 0
}
