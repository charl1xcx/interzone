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
