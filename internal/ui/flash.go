package ui

import (
	"reflect"
	"time"

	tea "charm.land/bubbletea/v2"
)

// ── What changed ───────────────────────────────────────────────────
//
// When a list is read again, the rows that are new or changed are lit for
// a few seconds, so a refresh shows what it brought.

const flashFor = 3 * time.Second

type flashOffMsg struct{ to string }

func (m flashOffMsg) owner() string { return m.to }

// changed are the ids of the rows in now that are new or differ from was;
// none when there was nothing before, or everything would light up.
func changed[T any](was, now []T, id func(T) string) map[string]bool {
	if len(was) == 0 {
		return nil
	}
	old := make(map[string]T, len(was))
	for _, r := range was {
		old[id(r)] = r
	}
	out := map[string]bool{}
	for _, r := range now {
		if o, ok := old[id(r)]; !ok || !reflect.DeepEqual(o, r) {
			out[id(r)] = true
		}
	}
	return out
}

// flashOff ends the lighting, unless plain draws none.
func flashOff(to string, lit map[string]bool) tea.Cmd {
	if len(lit) == 0 {
		return nil
	}
	return tea.Tick(flashFor, func(time.Time) tea.Msg { return flashOffMsg{to} })
}
