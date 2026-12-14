package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestShare(t *testing.T) {
	sharing = true
	defer func() { sharing = false }()
	for in, want := range map[string]string{
		"@alice:example.org":         "@a•••e:example.org",
		"mail bob.smith@mail.com ok": "mail b••.••••h@mail.com ok",
		"from 203.0.113.77":          "from 203.•.•••.••",
		"at 2001:db8::1 now":         "at 2001:•••::• now",
		"token syt_YWxpY2U_abcdef":   "token syt_YW••••••••••••",
		"15:04:05 and v1.2.3":        "15:04:05 and v1.2.3",
	} {
		if got := share(in); got != want || len([]rune(got)) != len([]rune(in)) {
			t.Errorf("share(%q) = %q, want %q", in, got, want)
		}
	}
}

// alt+p hides IDs on a real screen, and shows them again.
func TestShareKey(t *testing.T) {
	a := demoApp(t, 140, 40)
	openUsers(a)
	before := ansi.Strip(a.frame())
	a.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
	defer func() { sharing = false }()
	after := ansi.Strip(a.frame())
	if !strings.Contains(after, "SHARING") || !strings.Contains(after, "•••") || strings.Count(after, "\n") != strings.Count(before, "\n") {
		t.Errorf("not hidden:\n%s", after)
	}
	a.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
	if strings.Contains(ansi.Strip(a.frame()), "•••") {
		t.Error("still hidden")
	}
}
