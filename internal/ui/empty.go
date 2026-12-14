package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Empty states ───────────────────────────────────────────────────
//
// A list with nothing in it gets a small drawing over its line, in the
// logo's colours, so an empty screen looks meant rather than broken.
// --plain and short screens get the line alone.

var (
	artQuiet = []string{ // a moon among stars: nothing reported
		"   ✦       ·   ",
		" ·    ╭─╮     ✧",
		"      │ ╰╮ ·   ",
		"  ✧   ╰──╯   · ",
	}
	artDoor = []string{ // an open door: no rooms yet
		" ╭────╮ ",
		" │    │ ",
		" │   •│ ",
		"─┴────┴─",
	}
	artOrbit = []string{ // rooms gathered round a centre: no spaces yet
		"   ·  ○  ·   ",
		" ○    ◉    ○ ",
		"   ·  ○  ·   ",
	}
	artSparkle = []string{ // all clean
		"  ✦   ·  ",
		" · ✧  ✦  ",
		"   ✦  ·  ",
	}
	artKey = []string{ // a key: no sign-up tokens yet
		" ╭─╮       ",
		" │◦├──┬─┬╴ ",
		" ╰─╯       ",
	}
)

// emptyState is the drawing over line, when there's room for it.
func emptyState(art []string, line string, h int) string {
	if plain || h < len(art)+3 {
		return line
	}
	pad := strings.Repeat(" ", max(0, (min(lipgloss.Width(line), 40)-ansi.StringWidth(art[0]))/2)) // over the line's start
	out := make([]string, 0, len(art)+2)
	for _, l := range art {
		out = append(out, pad+gradient(l))
	}
	return strings.Join(append(out, "", line), "\n")
}

// skeleton is a list's shape in faint bars while it's read, h rows of
// it, a brighter band passing down them as frames tick. "" under --plain.
func skeleton(w, h int) string {
	if plain || w < 30 || h < 3 {
		return ""
	}
	rows := min(h, 8)
	band := int(animT()) / 2 % (rows + 4) // off the bottom for a moment between passes
	var out []string
	for i := range rows {
		st := lipgloss.NewStyle().Foreground(cFaint)
		if d := i - band; d >= -1 && d <= 1 {
			st = lipgloss.NewStyle().Foreground(mix(cFaint, cMuted, 0.5+0.25*float64(1-abs(d))))
		}
		name := 10 + (i*7+3)%13 // varied, as names are
		line := "  " + strings.Repeat("▬", name) + strings.Repeat(" ", 26-name)
		for j := range 3 {
			n := 4 + (i+j*5)%4
			line += strings.Repeat(" ", 3+7-n) + strings.Repeat("▬", n) // right-aligned, as figures are
		}
		out = append(out, st.Render(truncate(line, w)))
	}
	return strings.Join(out, "\n")
}
