package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/art"
)

// ── Welcome's picture ──────────────────────────────────────────────
//
// The photo in coloured ASCII: a character a cell by how bright that part
// is, in that part's colour, as big as the room it's given.

// asciiRamp goes from the least ink to the most.
const asciiRamp = " .:-=+*#%@"

var asciiCache struct {
	key string
	art string
}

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
	if asciiCache.key == key {
		return asciiCache.art
	}
	img := art.Welcome(cols, rows)
	ramp := []rune(asciiRamp)
	lum := func(x, y int) (float64, [3]uint32) {
		r, g, b, _ := img.At(x, y).RGBA()
		return (0.2126*float64(r>>8) + 0.7152*float64(g>>8) + 0.0722*float64(b>>8)) / 255, [3]uint32{r >> 8, g >> 8, b >> 8}
	}
	// Stretched so the darkest part is blank and the brightest the most ink.
	var all []float64
	for y := range rows {
		for x := range cols {
			l, _ := lum(x, y)
			all = append(all, l)
		}
	}
	slices.Sort(all)
	lo, hi := all[len(all)*2/100], all[len(all)*98/100]
	var b strings.Builder
	for y := range rows {
		for x := range cols {
			l, c := lum(x, y)
			r, g, bl := c[0], c[1], c[2]
			lum := min(1, max(0, (l-lo)/max(0.01, hi-lo)))
			if !darkBackground {
				lum = 1 - lum // ink is dark on a light screen
			}
			ch := ramp[min(len(ramp)-1, int(lum*float64(len(ramp))))]
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", r, g, bl, ch)
		}
		b.WriteString("\x1b[39m")
		if y < rows-1 {
			b.WriteByte('\n')
		}
	}
	asciiCache.key, asciiCache.art = key, b.String()
	return asciiCache.art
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
	img := art.IconImage(2, 2)
	var b strings.Builder
	for x := range 2 {
		t, u := img.RGBAAt(x, 0), img.RGBAAt(x, 1)
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", t.R, t.G, t.B, u.R, u.G, u.B)
	}
	return b.String() + "\x1b[39;49m"
}
