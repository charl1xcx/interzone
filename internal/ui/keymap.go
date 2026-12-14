package ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// ── Your own keys ──────────────────────────────────────────────────
//
// keys.json in the config folder moves keys: {"x": "d"} makes d do what
// x does, everywhere a key isn't typed into a field. ? and the key bar
// show d in x's place.

// myKeys is keys.json: interzone's key → yours.
var myKeys = loadKeys()

// fromMine is the other way round: your key → interzone's.
var fromMine = flip(myKeys)

func loadKeys() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(config.Dir(), "keys.json")); err == nil {
		_ = json.Unmarshal(b, &m) // a broken file: the usual keys
	}
	return m
}

func flip(m map[string]string) map[string]string {
	r := map[string]string{}
	for k, v := range m {
		r[v] = k
	}
	return r
}

var remapped bool // a moved key is being acted on

// remap is the key interzone acts on for the one pressed.
func remap(m tea.KeyPressMsg) tea.KeyPressMsg {
	if to, ok := fromMine[m.String()]; ok {
		if k, ok := keyMsg(to); ok {
			return k
		}
	}
	return m
}

// shownKey is how a key is labelled: yours, if you moved it.
func shownKey(k string) string {
	if mine, ok := myKeys[k]; ok {
		return mine
	}
	return k
}
