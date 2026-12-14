package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/art"
)

// ── Welcome's picture ──────────────────────────────────────────────
//
// The photo in coloured ASCII: a character a cell by how bright that part
// is, in that part's colour, as big as the room it's given.

// asciiRamp goes from the least ink to the most.
const asciiRamp = " .:-=+*#%@"

// asciiCache is the art by size and background: the screen asks for more
// than one size a frame, and drawing one takes milliseconds.
var asciiCache = map[string]string{}

var brandCache string // the header's icon, drawn once

// welcomeArt draws the photo at most w wide and h tall; "" when that's
// too small to make out.
func welcomeArt(w, h int) string {
	// A cell is about twice as tall as wide.
	rows := min(h, int(float64(w)/art.WelcomeAspect()/2))
	cols := int(float64(rows) * art.WelcomeAspect() * 2)
	if rows < 12 || plain {
		return ""
	}
	key := fmt.Sprint(cols, rows, darkBackground)
	if art, ok := asciiCache[key]; ok {
		return art
	}
	img := art.Welcome(cols, rows)
	ramp := []rune(asciiRamp)
	lum := func(x, y int) (float64, [3]uint32) {
		r, g, b, _ := img.At(x, y).RGBA()
		return (0.2126*float64(r>>8) + 0.7152*float64(g>>8) + 0.0722*float64(b>>8)) / 255, [3]uint32{r >> 8, g >> 8, b >> 8}
	}
	// Stretched so the darker part is blank (no wall texture) and the
	// brightest the most ink.
	var all []float64
	for y := range rows {
		for x := range cols {
			l, _ := lum(x, y)
			all = append(all, l)
		}
	}
	slices.Sort(all)
	lo, hi := all[len(all)*25/100], all[len(all)*98/100]
	bg := uint32(0)
	if !darkBackground {
		bg = 255
	}
	var lines []string
	for y := range rows {
		var b strings.Builder
		for x := range cols {
			l, c := lum(x, y)
			r, g, bl := c[0], c[1], c[2]
			lum := min(1, max(0, (l-lo)/max(0.01, hi-lo)))
			if !darkBackground {
				lum = 1 - lum // ink is dark on a light screen
			}
			// Faded out towards the edges, ink and colour, into the screen.
			dx, dy := (float64(x)+0.5)/float64(cols)*2-1, (float64(y)+0.5)/float64(rows)*2-1
			a := min(1, max(0, (1-math.Hypot(dx, dy))/0.45))
			a = a * a * (3 - 2*a)
			lum *= a
			mix := func(c uint32) uint32 { return uint32(float64(bg) + (float64(c)-float64(bg))*a) }
			ch := ramp[min(len(ramp)-1, int(lum*float64(len(ramp))))]
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", mix(r), mix(g), mix(bl), ch)
		}
		b.WriteString("\x1b[39m")
		lines = append(lines, b.String())
	}
	// The faded rows at the top and bottom left blank take no room.
	blank := func(l string) bool { return strings.TrimSpace(ansi.Strip(l)) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	if len(asciiCache) > 16 { // resized a lot: start again
		clear(asciiCache)
	}
	asciiCache[key] = strings.Join(lines, "\n")
	return asciiCache[key]
}

// iconNum is the header icon's image number in the terminal, below the
// 16–255 profile pictures use.
const iconNum = 15

// sendIcon sends the header icon once, where pictures are drawn.
func sendIcon() tea.Cmd {
	if !picturesOK {
		return nil
	}
	return tea.Raw(kittyImage(iconNum, 2, 1, art.Icon(64)))
}

// brandMark is the face before "interzone": the picture in kitty and
// Ghostty, else two half-block cells of its colours.
func brandMark() string {
	if plain {
		return gradient("◢◤")
	}
	if picturesOK {
		return fmt.Sprintf("\x1b[38;5;%dm%c%c%c%c%c%c\x1b[39m", iconNum,
			0x10EEEE, picMarks[0], picMarks[0], 0x10EEEE, picMarks[0], picMarks[1])
	}
	if brandCache != "" {
		return brandCache
	}
	img := art.IconImage(2, 2)
	var b strings.Builder
	for x := range 2 {
		t, u := img.RGBAAt(x, 0), img.RGBAAt(x, 1)
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", t.R, t.G, t.B, u.R, u.G, u.B)
	}
	brandCache = b.String() + "\x1b[39;49m"
	return brandCache
}
