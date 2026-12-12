package ui

import (
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/bidi"
)

// terminalBidi is set when the terminal reorders right-to-left text and
// joins its letters itself, as kitty does (in tmux too), or when asked
// with INTERZONE_BIDI=terminal: doing it here as well turns it back.
var terminalBidi = bidiByTerminal(os.Getenv)

// OrdersRTL is whether interzone puts right-to-left text in order itself.
func OrdersRTL() bool { return !terminalBidi }

func bidiByTerminal(env func(string) string) bool {
	switch env("INTERZONE_BIDI") {
	case "terminal":
		return true
	case "interzone":
		return false
	}
	return env("KITTY_WINDOW_ID") != "" || env("TERM") == "xterm-kitty"
}

// visualRTL puts the right-to-left text in a frame (Persian, Arabic and
// Hebrew names, rooms, messages) in the order it's read, with Arabic
// letters joined, as most terminals show text only left to right and
// letter by letter. Each run of it is turned in place, so widths, columns
// and clicks stay where they were.
func visualRTL(frame string) string {
	if terminalBidi || !hasRTL(frame) {
		return frame
	}
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		if hasRTL(l) {
			lines[i] = rtlLine(l)
		}
	}
	return strings.Join(lines, "\n")
}

func hasRTL(s string) bool {
	for _, r := range s {
		if r >= 0x590 && (strongRTL(r) || r >= 0xFB1D && r <= 0xFEFC) {
			return true
		}
	}
	return false
}

func strongRTL(r rune) bool {
	p, _ := bidi.LookupRune(r)
	return p.Class() == bidi.R || p.Class() == bidi.AL
}

// rtlLine turns each piece of text between escape codes, box lines and
// column gaps on its own: text in one cell never moves into another.
func rtlLine(l string) string {
	var b strings.Builder
	piece := []rune{}
	flush := func() {
		b.WriteString(string(rtlPiece(piece)))
		piece = piece[:0]
	}
	for i := 0; i < len(l); {
		if l[i] == 0x1b { // escape codes pass as they are
			flush()
			n := escLen(l[i:])
			b.WriteString(l[i : i+n])
			i += n
			continue
		}
		r, n := utf8.DecodeRuneInString(l[i:])
		i += n
		gap := r == ' ' && i < len(l) && l[i] == ' ' || r == ' ' && len(piece) > 0 && piece[len(piece)-1] == ' '
		if r >= 0x2500 && r <= 0x259F || gap {
			flush()
			b.WriteRune(r)
			continue
		}
		piece = append(piece, r)
	}
	flush()
	return b.String()
}

// escLen is the length of the escape code at the start of s: CSI, OSC
// (ended by BEL or ST) or a two-byte one.
func escLen(s string) int {
	if len(s) < 2 {
		return len(s)
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
	case ']':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
	default:
		return 2
	}
	return len(s)
}

// rtlPiece reverses each right-to-left run in p: from a right-to-left
// letter to the last one before a left-to-right letter, as the bidi
// algorithm has it in a left-to-right line.
func rtlPiece(p []rune) []rune {
	out := []rune{}
	for i := 0; i < len(p); {
		if !strongRTL(p[i]) {
			out = append(out, p[i])
			i++
			continue
		}
		end := i // the run's last right-to-left letter
		for j := i; j < len(p); j++ {
			if c, _ := bidi.LookupRune(p[j]); c.Class() == bidi.L {
				break
			}
			if strongRTL(p[j]) {
				end = j
			}
		}
		for end+1 < len(p) && isMark(p[end+1]) { // its marks go with it
			end++
		}
		open := 0 // a bracket opened in the run closes in it
		for _, r := range p[i : end+1] {
			if c, _ := bidi.LookupRune(r); c.IsBracket() {
				open += map[bool]int{true: 1, false: -1}[c.IsOpeningBracket()]
			}
		}
		for ; open > 0 && end+1 < len(p); open-- {
			if c, _ := bidi.LookupRune(p[end+1]); !c.IsBracket() || c.IsOpeningBracket() {
				break
			}
			end++
		}
		out = append(out, reverseRun(shapeArabic(p[i:end+1]))...)
		i = end + 1
	}
	return out
}

func isMark(r rune) bool {
	c, _ := bidi.LookupRune(r)
	return c.Class() == bidi.NSM
}

// reverseRun reverses a run's letters, keeping each letter's marks after
// it, numbers in their own order, and brackets facing the right way.
func reverseRun(run []rune) []rune {
	var tokens [][]rune
	for i := 0; i < len(run); {
		j := i + 1
		c, _ := bidi.LookupRune(run[i])
		if num := func(k int) bool {
			c, _ := bidi.LookupRune(run[k])
			return c.Class() == bidi.EN || c.Class() == bidi.AN
		}; num(i) {
			for j < len(run) && (num(j) || j+1 < len(run) && num(j+1) && strings.ContainsRune(".,:/-", run[j])) {
				j++
			}
		} else {
			for j < len(run) && isMark(run[j]) {
				j++
			}
			if c.IsBracket() {
				run[i] = []rune(bidi.ReverseString(string(run[i])))[0]
			}
		}
		tokens = append(tokens, run[i:j])
		i = j
	}
	out := make([]rune, 0, len(run))
	for i := len(tokens) - 1; i >= 0; i-- {
		out = append(out, tokens[i]...)
	}
	return out
}

// arabicForms are the presentation forms of Arabic and Persian letters:
// isolated, final, then initial and medial for those that join on both sides.
var arabicForms = func() map[rune][]rune {
	m := map[rune][]rune{}
	// Arabic presentation forms B, in the order of the letters.
	at := rune(0xFE80)
	counts := "12222424244444222244444444" + "4444444224" // U+0621–063A, then U+0641–064A
	letters := []rune{}
	for r := rune(0x621); r <= 0x63A; r++ {
		letters = append(letters, r)
	}
	for r := rune(0x641); r <= 0x64A; r++ {
		letters = append(letters, r)
	}
	for i, r := range letters {
		n := rune(counts[i] - '0')
		forms := []rune{}
		for k := rune(0); k < n; k++ {
			forms = append(forms, at+k)
		}
		m[r] = forms
		at += n
	}
	for r, first := range map[rune]rune{0x67E: 0xFB56, 0x686: 0xFB7A, 0x6A9: 0xFB8E, 0x6AF: 0xFB92, 0x6CC: 0xFBFC} {
		m[r] = []rune{first, first + 1, first + 2, first + 3}
	}
	m[0x698] = []rune{0xFB8A, 0xFB8B}
	m[0x640] = []rune{0x640, 0x640, 0x640, 0x640} // tatweel joins both ways
	return m
}()

// shapeArabic gives each Arabic letter the form that joins it to its
// neighbours, as fonts do in text shown right to left.
// shortcut: lam-alef stays two letters, since its ligature is one cell narrower.
func shapeArabic(run []rune) []rune {
	out := append([]rune(nil), run...)
	letter := func(i, step int) []rune { // the neighbouring letter, past marks
		for i += step; i >= 0 && i < len(run); i += step {
			if !isMark(run[i]) {
				return arabicForms[run[i]]
			}
		}
		return nil
	}
	for i, r := range run {
		f := arabicForms[r]
		if len(f) < 2 {
			continue
		}
		prev, next := letter(i, -1), letter(i, 1)
		toPrev := len(prev) == 4
		toNext := len(f) == 4 && len(next) >= 2
		switch {
		case toPrev && toNext:
			out[i] = f[3]
		case toNext:
			out[i] = f[2]
		case toPrev:
			out[i] = f[1]
		default:
			out[i] = f[0]
		}
	}
	return out
}
