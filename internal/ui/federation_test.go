package ui

import (
	"context"
	"fmt"
	"interzone/internal/config"
	"interzone/internal/deploy"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestFederationFilters(t *testing.T) {
	a := demoApp(t, 120, 36)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	key := func(k string) { fs.update(runes(k)) }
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
	fs.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := names(); got != "talk" {
		t.Errorf("searching example.ir: %s", got)
	}
	if fs.retryable() {
		t.Error("t offered for a working server")
	}
	fs.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	fs.status = 3 // failing
	if !fs.retryable() {
		t.Error("t not offered for a failing server")
	}
}

// The last list shows at once while a fresh one loads, and is handed
// over so its servers aren't all looked up again.
func TestFederationCache(t *testing.T) {
	a := demoApp(t, 120, 36)
	old := deploy.Federation{Servers: []deploy.FedServer{{Name: "old.example", Software: "Synapse"}}}
	saveOld(t, "federation", old)
	var known *deploy.Federation
	defer func(f func(context.Context, *config.Config, *deploy.AdminLogin, *deploy.Federation) (*deploy.Federation, error)) {
		listFederation = f
	}(listFederation)
	listFederation = func(_ context.Context, _ *config.Config, _ *deploy.AdminLogin, k *deploy.Federation) (*deploy.Federation, error) {
		known = k
		return &deploy.Federation{Servers: append(k.Servers, deploy.FedServer{Name: "new.example"})}, nil
	}
	cmd := a.jump(a.index("Federations"))
	fs := a.cur().(*fedScreen)
	if fs.fed == nil || len(fs.fed.Servers) != 1 || !fs.busy {
		t.Fatalf("cached list not shown while loading: %+v busy %v", fs.fed, fs.busy)
	}
	runner(a)(quick(cmd)...)
	if known == nil || known.Servers[0].Name != "old.example" {
		t.Fatalf("known: %+v", known)
	}
	if len(fs.fed.Servers) != 2 {
		t.Fatalf("fresh list: %+v", fs.fed)
	}
	if f, _, _ := loadCache[deploy.Federation]("federation"); len(f.Servers) != 2 {
		t.Errorf("fresh list not saved: %+v", f)
	}
}

// Beside the graph, the card's bottom edge starts where its top does:
// the graph's legend, its last row and shorter than the rest, pulled it
// left.
func TestGraphCardLinedUp(t *testing.T) {
	a := demoApp(t, 171, 39)
	openFederations(a)
	fs := a.cur().(*fedScreen)
	for i := range 300 { // enough that the card sits at the foot, beside the legend
		fs.fed.Servers = append(fs.fed.Servers, deploy.FedServer{Name: fmt.Sprintf("s%d.example", i), Users: 300 - i})
	}
	fs.pic = 1 // the graph
	top, bottom := -1, -1
	for _, l := range strings.Split(ansi.Strip(fs.body(140, 31)), "\n") {
		if i := strings.LastIndex(l, "╭─"); i >= 0 {
			top = ansi.StringWidth(l[:i])
		}
		if i := strings.LastIndex(l, "╰─"); i >= 0 {
			bottom = ansi.StringWidth(l[:i])
		}
	}
	if top < 0 || top != bottom {
		t.Fatalf("the card's top edge at %d, its bottom at %d", top, bottom)
	}
}
