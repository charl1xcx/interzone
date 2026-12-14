package ui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// searchBox is a list's / search, as Rooms has it: / opens it, typing
// narrows the list, enter or ↑↓ keep it, esc clears it.
type searchBox struct {
	in textinput.Model
	on bool // typing in it
}

func newSearchBox(placeholder string) searchBox {
	in := textinput.New()
	in.Prompt = "/ "
	inputStyles(&in, sAccent, lipgloss.NewStyle(), sFaint)
	in.Placeholder = placeholder
	return searchBox{in: in}
}

// active is whether it's open or narrowing the list: esc is then its.
func (b *searchBox) active() bool { return b.on || b.in.Value() != "" }

// update takes the keys that are its; used says the screen should not act
// on the key, and the list should be filtered again.
func (b *searchBox) update(msg tea.Msg) (cmd tea.Cmd, used bool) {
	k, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		if b.on { // the cursor's blink
			b.in, cmd = b.in.Update(msg)
		}
		return cmd, false
	case !b.on && k.String() == "/":
		b.on = true
		return b.in.Focus(), true
	case !b.on && k.String() == "esc" && b.in.Value() != "":
		b.in.SetValue("")
		return nil, true
	case !b.on:
		return nil, false
	}
	switch k.String() {
	case "esc":
		b.in.SetValue("")
		fallthrough
	case "enter", "up", "down":
		b.on = false
		b.in.Blur()
		return nil, true
	}
	b.in, cmd = b.in.Update(msg)
	return cmd, true
}

// match is whether any of the fields has what's typed, case aside.
func (b *searchBox) match(fields ...string) bool {
	q := strings.ToLower(strings.TrimSpace(b.in.Value()))
	if q == "" {
		return true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// keys are the footer's while it's active.
func (b *searchBox) keys() [][2]string {
	if b.on {
		return [][2]string{{"enter", "keep"}, {"esc", "clear"}}
	}
	return [][2]string{{"esc", "clear search"}}
}

// chip is "/ search" to click, or the box while it's active.
func (b *searchBox) chip(w int) string {
	if !b.active() {
		return mark("key:/", keyChip("/")+sMuted.Render(" search"))
	}
	b.in.SetWidth(max(8, min(30, w/3)))
	return b.in.View()
}

// filter is the items of list the search leaves.
func filter[T any](b *searchBox, list []T, fields func(T) []string) []T {
	if b.in.Value() == "" {
		return list
	}
	var out []T
	for _, x := range list {
		if b.match(fields(x)...) {
			out = append(out, x)
		}
	}
	return out
}

// fuzzy is where q's letters fall in s, in order, case aside: as one run
// where s has q whole, else each at its first chance, like fzf. nil when
// s hasn't them all.
func fuzzy(q, s string) []int {
	qr, sr := []rune(strings.ToLower(q)), []rune(s)
	if len(qr) == 0 {
		return nil
	}
	low := make([]rune, len(sr))
	for i, r := range sr {
		low[i] = unicode.ToLower(r)
	}
	if i := strings.Index(string(low), string(qr)); i >= 0 {
		at := utf8.RuneCountInString(string(low)[:i])
		out := make([]int, len(qr))
		for j := range out {
			out[j] = at + j
		}
		return out
	}
	var out []int
	for i := 0; i < len(low) && len(out) < len(qr); i++ {
		if low[i] == qr[len(out)] {
			out = append(out, i)
		}
	}
	if len(out) < len(qr) {
		return nil
	}
	return out
}

// highlight draws s in base, the runes at at in hi.
func highlight(s string, at []int, base, hi lipgloss.Style) string {
	var b strings.Builder
	for i, r := range []rune(s) {
		if slices.Contains(at, i) {
			b.WriteString(hi.Render(string(r)))
		} else {
			b.WriteString(base.Render(string(r)))
		}
	}
	return b.String()
}
