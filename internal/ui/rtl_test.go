package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestVisualRTL(t *testing.T) {
	defer func(was bool) { terminalBidi = was }(terminalBidi)
	terminalBidi = false
	for in, want := range map[string]string{
		"plain text │ stays":    "plain text │ stays",
		"room سلام here":        "room \uFEE1\uFE8E\uFEE0\uFEB3 here",                 // reversed, each letter in its joined form
		"│ abc  علی │ رضا │":    "│ abc  \uFBFD\uFEE0\uFECB │ \uFE8E\uFEBF\uFEAD │",   // cells stay apart
		"گروه ۱۴۰۲ (تست)":       "(\uFE96\uFEB4\uFE97) ۱۴۰۲ \uFEE9\uFEED\uFEAE\uFB94", // numbers keep their order, brackets turn
		"\x1b[1mشب\x1b[0m long": "\x1b[1m\uFE90\uFEB7\x1b[0m long",
		"עברית":                 "תירבע",
	} {
		got := visualRTL(in)
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
		if lipgloss.Width(got) != lipgloss.Width(in) {
			t.Errorf("%q changed width", in)
		}
	}
}

func TestBidiByTerminal(t *testing.T) {
	for env, want := range map[string]bool{
		"TERM=xterm-ghostty":                         false,
		"TERM=xterm-kitty":                           true,
		"TERM=tmux-256color KITTY_WINDOW_ID=3":       true, // tmux in kitty
		"KITTY_WINDOW_ID=3 INTERZONE_BIDI=interzone": false,
		"TERM=xterm-ghostty INTERZONE_BIDI=terminal": true,
	} {
		vars := map[string]string{}
		for _, kv := range strings.Fields(env) {
			k, v, _ := strings.Cut(kv, "=")
			vars[k] = v
		}
		if got := bidiByTerminal(func(k string) string { return vars[k] }); got != want {
			t.Errorf("%s: %v", env, got)
		}
	}
}
