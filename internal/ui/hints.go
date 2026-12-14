package ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"interzone/internal/config"
)

// ── Tips ───────────────────────────────────────────────────────────
//
// The first few times a screen shows, its title line has a tip on its
// most useful key; once that key is used, or after tipVisits, it's gone.
// Kept for this computer, not per server.

const tipVisits = 5

type tip struct{ key, text string }

var tips = map[string]tip{
	"Manage":      {"ctrl+k", "ctrl+k finds any screen, person or room · alt+s switches server"},
	"Users":       {"space", "space marks people, to act on several at once"},
	"Rooms":       {"g", "g shows the rooms as pictures · space marks several"},
	"Spaces":      {"enter", "enter shows a space's rooms in Rooms"},
	"Federations": {"g", "g shows the servers as a graph, then as charts, then on a globe to drag round"},
	"Live":        {"g", "g shows who's using it as a graph, then as charts"},
	"Trends":      {"+", "+ and - plan for more people"},
	"Audit":       {"/", "/ searches the changes · e saves them as CSV"},
	"Logs":        {"v", "v shows more or fewer levels · L records more or fewer"},
	"Reports":     {"/", "/ searches the reports"},
}

type tipState struct {
	Visits map[string]int
	Used   map[string]bool
}

var tipsSeen *tipState

func tipsFile() string { return filepath.Join(config.Dir(), "tips.json") }

func loadTips() *tipState {
	if tipsSeen == nil {
		tipsSeen = &tipState{Visits: map[string]int{}, Used: map[string]bool{}}
		if b, err := os.ReadFile(tipsFile()); err == nil {
			_ = json.Unmarshal(b, tipsSeen)
		}
		if tipsSeen.Visits == nil || tipsSeen.Used == nil {
			tipsSeen = &tipState{Visits: map[string]int{}, Used: map[string]bool{}}
		}
	}
	return tipsSeen
}

func saveTips() {
	if b, err := json.Marshal(tipsSeen); err == nil && os.MkdirAll(config.Dir(), 0o700) == nil {
		_ = os.WriteFile(tipsFile(), b, 0o600)
	}
}

// visited counts a screen's showing, for the screens with a tip.
func visited(screen string) {
	if _, ok := tips[screen]; ok && !loadTips().Used[screen] {
		tipsSeen.Visits[screen]++
		saveTips()
	}
}

// keyUsed retires the screen's tip once its key is pressed there.
func keyUsed(screen, key string) {
	if t, ok := tips[screen]; ok && t.key == key && !loadTips().Used[screen] {
		tipsSeen.Used[screen] = true
		saveTips()
	}
}

// tipFor is the screen's tip while it's still worth showing, or "".
func tipFor(screen string) string {
	t, ok := tips[screen]
	if !ok || loadTips().Used[screen] || tipsSeen.Visits[screen] > tipVisits {
		return ""
	}
	return t.text
}
