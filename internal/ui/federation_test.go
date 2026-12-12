package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestFederationFilters(t *testing.T) {
	a := demoApp(t, 120, 36)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	key := func(k string) { fs.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	names := func() string {
		var out []string
		for _, r := range fs.rows() {
			out = append(out, strings.Split(r.Name, ".")[0])
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "matrix,chat,talk,tuwunel,home,gone,old" {
		t.Fatalf("by users: %s", got)
	}
	steps := []struct{ keys, want string }{
		{"s", "matrix,chat,talk,tuwunel,home"}, // working
		{"s", "gone"},                          // backing off
		{"s", "old"},                           // failing
		{"s", "matrix,chat,talk,tuwunel,home,gone,old"},
		{"c", "old"}, // AU: one server in each country, so by name
		{"ccccccc", "matrix,chat,talk,tuwunel,home,gone,old"}, // back to any
		{"v", "matrix,chat"}, // Synapse, the most common
		{"v", "home"},
		{"vvv", "matrix,chat,talk,tuwunel,home,gone,old"},
	}
	for _, st := range steps {
		for _, k := range st.keys {
			key(string(k))
		}
		if got := names(); got != st.want {
			t.Errorf("after %s: %s, want %s", st.keys, got, st.want)
		}
	}
	key("/")
	for _, r := range "example.ir" {
		key(string(r))
	}
	fs.update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := names(); got != "talk" {
		t.Errorf("searching example.ir: %s", got)
	}
	if fs.retryable() {
		t.Error("t offered for a working server")
	}
	fs.update(tea.KeyMsg{Type: tea.KeyEsc})
	fs.status = 3 // failing
	if !fs.retryable() {
		t.Error("t not offered for a failing server")
	}
}
