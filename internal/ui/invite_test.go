package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// I on Manage saves the cards to the home folder: the apps' QR code, the
// server, and the sign-up token only when it's MAS's.
func TestInviteCard(t *testing.T) {
	a := demoApp(t, 120, 36)
	home := t.TempDir()
	t.Setenv("HOME", home)
	installed(a)
	a.cfg.Components["mas"], a.cfg.Signup, a.cfg.SignupToken = true, true, "tok-123"
	a.jump(a.index("Manage"))
	keysCatchingRuns(a, tea.KeyPressMsg{Code: 'I', Text: "I"})
	page, err := os.ReadFile(filepath.Join(home, "interzone-invite-example.org.html"))
	if err != nil {
		t.Fatalf("not saved: %v (status %q)", err, a.status)
	}
	for _, want := range []string{"<svg", appsPage, "example.org", "tok-123", "بپیوندید"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the card lacks %q", want)
		}
	}

	a.cfg.Homeserver, a.cfg.AdminPassword = "conduit", "the-admin-password"
	page2, _ := inviteHTML(a.cfg)
	if strings.Contains(page2, "the-admin-password") || !strings.Contains(page2, "Ask the server's admin") {
		t.Error("Conduit's registration token is the admin password: never printed")
	}
}
