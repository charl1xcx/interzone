package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// The screen's commands reach MAS, so these tests only look at what the
// keys set up, not run what they return.
func TestTokensRevokeConfirms(t *testing.T) {
	a := demoApp(t, 120, 36)
	openTokens(a)
	ts := a.cur().(*tokensScreen)
	ts.update(tea.KeyPressMsg{Code: tea.KeyDown})
	ts.update(runes("x"))
	if !ts.confirm || !strings.Contains(ts.footer(100), "book-club") {
		t.Fatalf("confirm %v: %q", ts.confirm, ts.footer(100))
	}
	// Moving away cancels, as does esc.
	ts.update(tea.KeyPressMsg{Code: tea.KeyDown})
	if ts.confirm || ts.cursor != 2 {
		t.Fatalf("confirm %v cursor %d", ts.confirm, ts.cursor)
	}
	ts.update(runes("x"))
	ts.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if ts.confirm || ts.busy {
		t.Fatal("esc didn't cancel")
	}
	ts.update(runes("x"))
	if cmd := ts.update(runes("y")); cmd == nil || !ts.busy || ts.confirm {
		t.Error("y didn't revoke")
	}
}

func TestTokensFormChecksNumbers(t *testing.T) {
	a := demoApp(t, 120, 36)
	openTokens(a)
	ts := a.cur().(*tokensScreen)
	ts.update(runes("n"))
	if ts.form == nil || len(ts.form.value("token")) != 12 {
		t.Fatal("no form with a token")
	}
	ts.form.get("uses").input.SetValue("two")
	if cmd := ts.create(); cmd != nil || ts.err == nil || ts.form == nil {
		t.Errorf("took uses %q: %v", "two", ts.err)
	}
	ts.form.get("uses").input.SetValue("2")
	ts.form.get("days").input.SetValue("0")
	if cmd := ts.create(); cmd != nil || ts.err == nil {
		t.Errorf("took days 0: %v", ts.err)
	}
}

func TestConfirmKey(t *testing.T) {
	for _, tc := range []struct {
		key    string
		yes    bool
		cursor int
	}{{"y", true, 1}, {"enter", true, 1}, {"n", false, 1}, {"esc", false, 1}, {"down", false, 2}, {"q", false, 1}} {
		cursor, confirm := 1, true
		if yes := confirmKey(tc.key, &cursor, &confirm, 3); yes != tc.yes || confirm || cursor != tc.cursor {
			t.Errorf("%s: yes %v confirm %v cursor %d", tc.key, yes, confirm, cursor)
		}
	}
}

// An imported server has no deploy to compare with, but x still switches
// between what changes and the whole vars.yml.
func TestReviewToggleImported(t *testing.T) {
	s := newReviewScreen()
	s.imported, s.showDiff = true, true
	s.update(runes("x"))
	if s.showDiff {
		t.Error("x didn't switch to the whole vars.yml")
	}
}

// i makes a one-use token, and its QR opens once the list has it.
func TestInviteOneKey(t *testing.T) {
	a := demoApp(t, 120, 36)
	openTokens(a)
	ts := a.cur().(*tokensScreen)
	if cmd := ts.update(runes("i")); cmd == nil || ts.qrFor == "" {
		t.Fatal("i made nothing")
	}
	list := append(slices.Clone(ts.list), deploy.RegToken{Token: ts.qrFor})
	ts.update(tokensMsg{server: ts.server, gen: ts.gen, list: list})
	if !ts.qr || ts.list[ts.cursor].Token != list[len(list)-1].Token {
		t.Errorf("qr %v at %d", ts.qr, ts.cursor)
	}
}
