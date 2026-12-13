package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// The Backups screen sends to a friend's invite with a key it keeps, and
// keeps friends' backups under invites it shows; Restore's b brings the
// newest copy back from the friend.
func TestBuddies(t *testing.T) {
	a := demoApp(t, 120, 40)
	c := a.cfg
	c.BuddyGuests = map[string]string{"sara": "kept-password"}
	s := newBackupsScreen()
	s.enter(c)
	key := s.form.value("key")
	if len(key) != 32 {
		t.Fatalf("a new key should be offered, got %q", key)
	}
	s.form.get("on").on = true
	set := func(k, v string) { s.form.get(k).input.SetValue(v) }

	set("buddy", "https://example.org")
	if s.apply(); !strings.Contains(s.err, "invite") {
		t.Fatalf("a bad invite should be refused, got %q", s.err)
	}
	set("buddy", "rest:https://me:pw@friend.example/interzone-buddy/me/")
	set("guests", "Sara, omid")
	set("space", "20")
	s.err = ""
	cmd := s.apply()
	if s.err != "" || cmd == nil {
		t.Fatalf("apply failed: %q", s.err)
	}
	if m, ok := cmd().(runActionMsg); !ok || m.opts.Action != deploy.ActionSchedule {
		t.Fatalf("apply should run the schedule, got %#v", cmd())
	}
	saved, err := config.LoadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if saved.BuddyKey != key || saved.BuddySpace != 20 || saved.BuddyGuests["sara"] != "kept-password" || len(saved.BuddyGuests["omid"]) != 24 {
		t.Fatalf("saved %q %d %v", saved.BuddyKey, saved.BuddySpace, saved.BuddyGuests)
	}
	if v := ansi.Strip(s.view(120, 40)); !strings.Contains(v, "rest:https://omid:"+saved.BuddyGuests["omid"]+"@") {
		t.Fatalf("omid's invite isn't shown:\n%s", v)
	}

	set("guests", "bad/name")
	if s.apply(); !strings.Contains(s.err, "bad/name") {
		t.Fatalf("a bad name should be refused, got %q", s.err)
	}

	r := newRestoreScreen()
	r.enter(c)
	if m, ok := r.update(tea.KeyPressMsg{Code: 'b', Text: "b"})().(runActionMsg); !ok || m.opts.Action != deploy.ActionBuddyFetch {
		t.Fatal("b should fetch from the friend")
	}
}

func TestValidBuddyRepo(t *testing.T) {
	c := &config.Config{Domain: "example.org", BuddyGuests: map[string]string{"sara": "pw"}}
	if inv := c.BuddyInvite("sara"); deploy.ValidBuddyRepo(inv) != "" || inv != "rest:https://sara:pw@matrix.example.org/interzone-buddy/sara/" {
		t.Fatalf("own invite %q isn't valid", inv)
	}
}
