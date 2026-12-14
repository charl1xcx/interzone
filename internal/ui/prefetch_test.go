package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// Starting loads the slow lists behind a boot screen that waits for them;
// one back is ticked, with no menu dot, and opening it doesn't load it
// again for 5 minutes. With no admin token, Users signs in first.
func TestPrefetch(t *testing.T) {
	a := demoApp(t, 160, 40)
	clear(fetchedAt)
	clear(arrived)
	a.cfg.APIOnly, a.cfg.AdminToken = true, ""
	a.prefetch(prefetched)
	if !a.background["Users"] || len(a.background) != 1 || len(a.fetchLater) == 0 {
		t.Fatalf("without a token Users isn't first alone: %v, later %v", a.background, a.fetchLater)
	}
	a.bootAt = time.Now().Add(-time.Minute) // past the boot's own moment: it waits for the lists
	if !a.booting() {
		t.Fatal("the boot screen didn't wait")
	}
	f := ansi.Strip(a.frame())
	if !strings.Contains(f, "users       loading…") || !strings.Contains(f, "after users signs in") {
		t.Fatalf("no loading lines:\n%s", f)
	}
	us := a.screens[a.index("Users")].(*usersScreen)
	a.Update(usersMsg{server: config.Active(), gen: us.gen, list: &deploy.UserList{}, token: "tok"})
	if !fresh("Users") || arrived["Users"] || len(a.fetchLater) != 0 || len(a.background) == 0 {
		t.Fatalf("after Users: fresh %v, dot %v, later %v, loading %v", fresh("Users"), arrived["Users"], a.fetchLater, a.background)
	}
	rs := a.screens[a.index("Rooms")].(*roomsScreen)
	a.Update(roomsMsg{server: config.Active(), gen: rs.gen})
	if a.background["Rooms"] || !fresh("Rooms") {
		t.Error("Rooms' result didn't end its wait")
	}
	if f := ansi.Strip(a.frame()); !strings.Contains(f, "✓ users") {
		t.Errorf("users not ticked:\n%s", f)
	}
	a.bootAt = time.Time{} // a key
	gen := us.gen
	if cmd := us.enter(a.cfg); cmd != nil || us.gen != gen {
		t.Error("Users loaded again though fresh")
	}
	fetchedAt[config.Active()]["Users"] = time.Now().Add(-freshFor - time.Second)
	a.Update(prefetchTickMsg{})
	if !a.background["Users"] {
		t.Error("the minute's tick didn't reload a stale list")
	}
}

// saveOld saves data as an hour ago: too old not to load again.
func saveOld[T any](t *testing.T, name string, data T) {
	b, _ := json.Marshal(cached[T]{time.Now().Add(-time.Hour), data})
	_ = os.MkdirAll(filepath.Dir(cachePath(name)), 0o700)
	if err := os.WriteFile(cachePath(name), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Lists saved by a run before show at start: one under 5 minutes old isn't
// loaded again, an older one is, behind, without holding the boot screen.
// A card read before comes back from disk.
func TestSavedLists(t *testing.T) {
	a := demoApp(t, 160, 40)
	clear(fetchedAt)
	a.cfg.APIOnly, a.cfg.AdminToken = true, "tok"
	saveCache("userlist", deploy.UserList{Users: []deploy.MatrixUser{{ID: "@a:example.org"}}})
	saveOld(t, "reports", []deploy.Report{{ID: 7}})
	us := a.screens[a.index("Users")].(*usersScreen)
	rs := a.screens[a.index("Reports")].(*reportsScreen)
	us.server, rs.server = "before", "before" // as at start: nothing read yet
	a.prefetch([]string{"Users", "Reports"})
	if a.background["Users"] || us.list == nil || len(us.list.Users) != 1 {
		t.Errorf("Users loaded again though saved a moment ago: %v", a.background)
	}
	if !a.background["Reports"] || len(rs.all) != 1 {
		t.Errorf("Reports: loading %v, shown %d", a.background["Reports"], len(rs.all))
	}
	if a.waiting() {
		t.Error("the boot screen waits though every list has one saved")
	}
	keepCard("@a:example.org", &deploy.UserDetails{Consent: "v1"}, nil)
	if in, fresh := savedCard[deploy.UserDetails]("@a:example.org"); in == nil || in.d.Consent != "v1" || !fresh {
		t.Errorf("card not saved: %v %v", in, fresh)
	}
}

// Sign-up tokens, Trends and Seen from outside open on what they read last
// time, and don't read it again within 5 minutes.
func TestSavedScreens(t *testing.T) {
	a := demoApp(t, 160, 40)
	clear(fetchedAt)
	a.cfg.Homeserver, a.cfg.AdminToken, a.cfg.Components["mas"] = "synapse", "tok", true
	saveCache("tokens", []deploy.RegToken{{Token: "abc"}})
	saveCache("activity", deploy.Activity{})
	saveCache("outside", []deploy.Finding{{Name: "DNS"}})
	ts := a.screens[a.index("Tokens")].(*tokensScreen)
	if cmd := ts.enter(a.cfg); cmd != nil || len(ts.list) != 1 {
		t.Errorf("Tokens: read again %v, shown %d", cmd != nil, len(ts.list))
	}
	tr := a.screens[a.index("Trends")].(*trendsScreen)
	if cmd := tr.enter(a.cfg); cmd != nil || tr.act == nil {
		t.Errorf("Trends: read again %v, shown %v", cmd != nil, tr.act != nil)
	}
	os := a.screens[a.index("Outside")].(*outsideScreen)
	if cmd := os.enter(a.cfg); cmd != nil || len(os.checks) != 1 {
		t.Errorf("Outside: checked again %v, shown %d", cmd != nil, len(os.checks))
	}
}
