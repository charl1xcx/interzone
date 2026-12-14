package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/art"
)

// ── Welcome's picture ──────────────────────────────────────────────
//
// The photo in detailed coloured ASCII, drawn as in pencil: a character a
// cell from a long ramp by how dark that part is, a line (| - / \\) where it has an edge
// so outlines read, in that part's colour, faded at the edges into the
// terminal's own background, as big as the room it's given.

// asciiRamp goes from the least ink to the most.
const asciiRamp = " .'`^\",:;Il!i><~+_-?][}{1)(|tfjrxnuvczXYUJCLQ0OZmwqpdbkhao*#MW&8%B@$"

// asciiCache is the art by size and background: the screen asks for more
// than one size a frame, and drawing one takes milliseconds.
var asciiCache = map[string]string{}

var brandCache string // the header's icon, drawn once

// termBG is the terminal's background as it reported it, nil until then.
var termBG color.Color

// welcomeArt draws the photo at most w wide and h tall; "" when that's
// too small to make out.
func welcomeArt(w, h int) string {
	// A cell is about twice as tall as wide.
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
	img := art.Welcome(cols, rows)
	ramp := []rune(asciiRamp)
	lum := make([]float64, cols*rows)
	for i := range lum {
		p := img.RGBAAt(i%cols, i/cols)
		lum[i] = (0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)) / 255
	}
	at := func(x, y int) float64 { return lum[min(rows-1, max(0, y))*cols+min(cols-1, max(0, x))] }
	// Sobel: how much and which way the brightness changes at each cell; a
	// cell is two widths tall, so a change down it counts half.
	gx, gy := make([]float64, len(lum)), make([]float64, len(lum))
	var mags []float64
	for y := range rows {
		for x := range cols {
			i := y*cols + x
			gx[i] = at(x+1, y-1) + 2*at(x+1, y) + at(x+1, y+1) - at(x-1, y-1) - 2*at(x-1, y) - at(x-1, y+1)
			gy[i] = (at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1) - at(x-1, y-1) - 2*at(x, y-1) - at(x+1, y-1)) / 2
			mags = append(mags, math.Hypot(gx[i], gy[i]))
		}
	}
	sorted := slices.Clone(lum)
	slices.Sort(sorted)
	slices.Sort(mags)
	edge := max(0.25, mags[len(mags)*96/100]) // the sharpest 4%, and none in a flat picture
	var lines []string
	for y := range rows {
		var b strings.Builder
		for x := range cols {
			i := y*cols + x
			dx, dy := (float64(x)+0.5)/float64(cols)*2-1, (float64(y)+0.5)/float64(rows)*2-1
			a := min(1, max(0, (1-math.Hypot(dx, dy))/0.6))
			a = a * a * (3 - 2*a)
			// Ink by rank, not by value: every tone gets its share of the
			// ramp, so a mostly white photo still shows what's in the white.
			r, _ := slices.BinarySearch(sorted, lum[i])
			ink := float64(r) / float64(len(sorted))
			ink = 1 - ink // drawn as in pencil: the dark parts are the strokes
			ch := ramp[min(len(ramp)-1, int(ink*a*float64(len(ramp))))]
			if m := math.Hypot(gx[i], gy[i]); m >= edge && a > 0.2 {
				// The edge runs across the change: a change sideways is a
				// | edge, one downwards a - edge.
				switch t := math.Mod(math.Atan2(gy[i], gx[i])*180/math.Pi+180, 180); {
				case t < 22.5 || t >= 157.5:
					ch = '|'
				case t < 67.5:
					ch = '/'
				case t < 112.5:
					ch = '-'
				default:
					ch = '\\'
				}
			}
			if ch == ' ' {
				b.WriteString(" ")
				continue
			}
			p := img.RGBAAt(x, y)
			var c [3]int
			for k, v := range [3]uint8{p.R, p.G, p.B} {
				f := float64(v)
				if bg[0]+bg[1]+bg[2] <= 3*128 {
					f += (255 - f) * 0.45 // the dark parts lifted, to show on a dark screen
				} else {
					f *= 0.7
				}
				c[k] = int(bg[k] + (f-bg[k])*a)
			}
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", c[0], c[1], c[2], ch)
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
