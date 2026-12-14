package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/art"
)

// ── Welcome's picture ──────────────────────────────────────────────
//
// The photo in half blocks, two pixels a cell (▀: the top one the
// character's colour, the bottom one its background), faded at the edges
// into the terminal's own background, as big as the room it's given.

// asciiCache is the art by size and background: the screen asks for more
// than one size a frame, and drawing one takes milliseconds.
var asciiCache = map[string]string{}

var brandCache string // the header's icon, drawn once

// termBG is the terminal's background as it reported it, nil until then.
var termBG color.Color

// welcomeArt draws the photo at most w wide and h tall; "" when that's
// too small to make out.
func welcomeArt(w, h int) string {
	// A cell is about twice as tall as wide: two pixels a cell are square.
	rows := min(h, int(float64(w)/art.WelcomeAspect()/2))
	cols := int(float64(rows) * art.WelcomeAspect() * 2)
	if rows < 12 || plain {
		return ""
	}
	var bg [3]float64 // what the edges fade into
	if termBG != nil {
		r, g, b, _ := termBG.RGBA()
		bg = [3]float64{float64(r >> 8), float64(g >> 8), float64(b >> 8)}
	} else if !darkBackground {
		bg = [3]float64{255, 255, 255}
	}
	key := fmt.Sprint(cols, rows, bg)
	if art, ok := asciiCache[key]; ok {
		return art
	}
	img := art.Welcome(cols, 2*rows)
	// px is a pixel faded by how far it is from the middle, and how much.
	px := func(x, y int) (c [3]int, a float64) {
		dx, dy := (float64(x)+0.5)/float64(cols)*2-1, (float64(y)+0.5)/float64(2*rows)*2-1
		a = min(1, max(0, (1-math.Hypot(dx, dy))/0.6))
		a = a * a * (3 - 2*a)
		p := img.RGBAAt(x, y)
		for i, v := range [3]uint8{p.R, p.G, p.B} {
			c[i] = int(bg[i] + (float64(v)-bg[i])*a)
		}
		return c, a
	}
	var lines []string
	for y := range rows {
		var b strings.Builder
		for x := range cols {
			t, ta := px(x, 2*y)
			u, ua := px(x, 2*y+1)
			if ta == 0 && ua == 0 {
				b.WriteString("\x1b[39;49m ") // faded out: the terminal's own background
				continue
			}
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", t[0], t[1], t[2], u[0], u[1], u[2])
		}
		b.WriteString("\x1b[39;49m")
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
