package ui

import (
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
