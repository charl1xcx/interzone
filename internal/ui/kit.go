package ui

import (
	"fmt"
	"hash/fnv"
	"image/color"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// ── Kit ────────────────────────────────────────────────────────────
//
// The pieces the screens are drawn from, besides card and columns: chips
// for keys and tags, tiles for the menu, picked cards for the entry under
// the cursor and bullets grouped under small labels.

// chip is a short label on a filled background, like a key cap.
func chip(label string, fg, bg color.Color) string {
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Padding(0, 1).Render(label)
}

// keyChip shows a hotkey.
func keyChip(k string) string { return chip(k, cText, cFaint) }

// tagChip is a coloured tag, such as "needs settings" or "beta".
func tagChip(label string, fg color.Color) string { return chip(label, fg, cFaint) }

// picked boxes the entry under the cursor in the accent colour, w wide.
func picked(lines []string, w int) string {
	return card("", lines, w, 0, cPurple)
}

// tileGrid lays tiles out cols across, each row as tall as its tallest.
// Every tile is a func so columns can size it.
func tileGrid(tiles []func(w, h int) string, w, cols int) string {
	var rows []string
	for i := 0; i < len(tiles); i += cols {
		row := tiles[i:min(len(tiles), i+cols)]
		for len(row) < cols { // a short last row keeps the tiles' width
			row = append(row, func(w, h int) string { return lipgloss.NewStyle().Width(w).Render("") })
		}
		rows = append(rows, columns(w, row...))
	}
	return strings.Join(rows, "\n")
}

// menuTile is one tile of the compact menu: an icon and a label, and a
// second line when there's something going on. on is where you are,
// focus the tile selected from the keyboard.
func menuTile(id, icon, label, sub string, on, focus bool) func(w, h int) string {
	return func(w, h int) string {
		name := sTitle.Render(truncate(label, w-8))
		border := color.Color(cFaint)
		if on {
			name, border = gradient(truncate(label, w-8)), cPurple
		}
		if focus {
			icon, border = menuMarker(), cPink
			if !on {
				name = sFocus.Render(truncate(label, w-8))
			}
		}
		lines := []string{icon + "  " + name}
		if sub != "" {
			lines = append(lines, sPink.Render("↳ ")+sSub.Render(sub))
		}
		return markLines(id, card("", lines, w, h, border))
	}
}

// bulletGroup is a label and the items under it.
type bulletGroup struct {
	label string
	items []string
}

// bullets lists groups with their labels in a column on the left, or
// above the items when w is too narrow for that.
func bullets(groups []bulletGroup, w int) string {
	labelW := 0
	for _, g := range groups {
		labelW = max(labelW, lipgloss.Width(g.label))
	}
	side := w-labelW-4 >= 18
	var lines []string
	for _, g := range groups {
		if !side {
			lines = append(lines, sSection.Render(g.label))
		}
		for i, it := range g.items {
			label := ""
			if side {
				label = strings.Repeat(" ", labelW+2)
				if i == 0 {
					label = sMuted.Render(g.label) + strings.Repeat(" ", labelW+2-lipgloss.Width(g.label))
				}
			}
			lines = append(lines, label+sAccent.Render("• ")+sTitle.Render(truncate(it, w-lipgloss.Width(label)-2)))
		}
	}
	return strings.Join(lines, "\n")
}

// rule is a section heading followed by a faint line to the edge.
func rule(title string, w int) string {
	head := sSection.Render(title)
	if n := w - lipgloss.Width(head) - 1; n > 0 {
		head += " " + sFaint.Render(strings.Repeat("─", n))
	}
	return head
}

// scrolled shows h lines of page from *top, which it keeps in range; the
// first and last line say when there's more above or below.
func scrolled(page string, top *int, h int) string {
	lines := strings.Split(page, "\n")
	if h < 3 || len(lines) <= h {
		*top = 0
		return page
	}
	*top = max(0, min(*top, len(lines)-h))
	shown := append([]string(nil), lines[*top:*top+h]...)
	if *top > 0 {
		shown[0] = sFaint.Render(fmt.Sprintf("  ▲ %d more above", *top))
	}
	if below := len(lines) - *top - h; below > 0 {
		shown[h-1] = sFaint.Render(fmt.Sprintf("  ▼ %d more · ↑↓ scroll", below))
	}
	return strings.Join(shown, "\n")
}

// inputStyles gives a text input one look, focused or not.
func inputStyles(in *textinput.Model, prompt, text, placeholder lipgloss.Style) {
	st := in.Styles()
	for _, s := range []*textinput.StyleState{&st.Focused, &st.Blurred} {
		s.Prompt, s.Text, s.Placeholder, s.Suggestion = prompt, text, placeholder, placeholder
	}
	in.SetStyles(st)
}

func cursorColor(in *textinput.Model, c color.Color) {
	st := in.Styles()
	st.Cursor.Color = c
	in.SetStyles(st)
}

// areaStyles gives a text area interzone's look: prompt and text by focus,
// no highlighted cursor line.
func areaStyles(ta *textarea.Model, prompt, blurredPrompt, text, blurredText lipgloss.Style) {
	st := ta.Styles()
	st.Focused.CursorLine = lipgloss.NewStyle()
	st.Focused.Prompt, st.Blurred.Prompt = prompt, blurredPrompt
	st.Focused.Text, st.Blurred.Text = text, blurredText
	ta.SetStyles(st)
}

// initials is a two-letter badge for a name, in a colour its id always
// gets, so a person or room is known at a glance. "" under --plain.
func initials(name, id string) string {
	if plain {
		return ""
	}
	var rs []rune
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		rs = append(rs, []rune(w)[0])
	}
	if len(rs) < 2 {
		rs = []rune(strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, name) + "??")
	}
	f := fnv.New32a()
	_, _ = f.Write([]byte(id))
	cs := []ac{cPurple, cMint, cPink, cAmber, mix(cPurple, cMint, 0.5), mix(cPink, cAmber, 0.5)}
	c := cs[f.Sum32()%uint32(len(cs))]
	return lipgloss.NewStyle().Foreground(c).Background(mix(c, cPanel, 0.75)).Bold(true).
		Render(strings.ToUpper(string(rs[:2]))) + " "
}
