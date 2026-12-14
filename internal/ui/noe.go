package ui

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/gofont/gosmallcaps"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"interzone/internal/art"
)

// ── Welcome's title ────────────────────────────────────────────────
//
// As the credits open Enter the Void and Climax: when Welcome opens, a
// burst of cards, "interzone" and what it runs, each cut in after a
// fifth of a second in another typeface, shape, size and neon colour,
// landing on the title; then every few seconds a short glitch of more.
// Only the letters flash, never the screen. Still (calm, tests, motion
// off) it's the title alone.

// noeWords are the burst's cards, in order, the last the title.
var noeWords = []string{"interzone", "a", "matrix", "server", "deployed", "anywhere", "interzone", "synapse", "element",
	"telegram", "signal", "whatsapp", "discord", "coturn", "ipfs", "blackout", "INTERZONE", "interzone"}

// noeFrames is how long each burst card shows, in frames (40ms), a word
// each; 0 is a frame of nothing between cards.
var noeFrames = []int{6, 3, 3, 3, 4, 5, 2, 0, 3, 3, 2, 2, 2, 2, 3, 0, 3, 4, 3, 0, 6}

// The faces: TrueType Go fonts drawn big, and a pixel font.
var noeFaces = sync.OnceValue(func() []font.Face {
	var out []font.Face
	for _, ttf := range [][]byte{gomonobold.TTF, goregular.TTF, gobolditalic.TTF, gomedium.TTF, gomono.TTF, gosmallcaps.TTF} {
		f, err := opentype.Parse(ttf)
		if err != nil {
			panic("noe: " + err.Error()) // embedded: broken only by a bad build
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 64, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic("noe: " + err.Error())
		}
		out = append(out, face)
	}
	return append(out, basicfont.Face7x13)
})

// noeInk is word in face as ink, cropped to it.
func noeInk(word string, face font.Face) *image.Alpha {
	m := face.Metrics()
	w := font.MeasureString(face, word).Ceil() + 8
	h := (m.Ascent + m.Descent).Ceil() + 8
	img := image.NewAlpha(image.Rect(0, 0, w, h))
	d := font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(4, m.Ascent.Ceil()+4)}
	d.DrawString(word)
	box := image.Rectangle{}
	for y := range h {
		for x := range w {
			if img.AlphaAt(x, y).A > 0 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		return img
	}
	return img.SubImage(box).(*image.Alpha)
}

// A card's shapes: how many pixels a cell holds across and down.
const (
	shBraille = iota
	shHalf
	shQuad
	shShade
	shLetters
	shDots
	shOutline
	shScan
	shapes
)

var shapeCell = [shapes][2]int{{2, 4}, {1, 2}, {2, 2}, {1, 1}, {1, 1}, {1, 1}, {2, 4}, {1, 2}}

var neon = []color.RGBA{{255, 42, 138, 255}, {255, 43, 43, 255}, {255, 225, 77, 255}, {45, 226, 255, 255}, {57, 255, 122, 255},
	{165, 91, 255, 255}, {255, 255, 255, 255}, {255, 138, 31, 255}, {255, 61, 242, 255}, {61, 107, 255, 255}}

// noeShot is how one word is drawn.
type noeShot struct {
	word         string
	face, shape  int
	paint        int // 0 one colour, 1 across from a to b, 2 a above b, 3 a rainbow
	a, b         color.Color
	slant        bool
	stretch      float64 // wider or narrower than the face
	size         float64 // of the room's height
	align        int     // -1 left, 0 centre, 1 right
	theme, blank bool
}

// noeCard is the n'th card shown with word, picked by n.
func noeCard(word string, n int) noeShot {
	h := fnv.New64a()
	h.Write([]byte{byte(n), byte(n >> 8), byte(n >> 16), 7})
	r := h.Sum64()
	pick := func(k int) int { v := int(r % uint64(k)); r /= uint64(k); return v }
	c := noeShot{word: word, face: pick(len(noeFaces())), shape: pick(shapes), paint: pick(4),
		a: neon[pick(len(neon))], b: neon[pick(len(neon))], slant: pick(3) == 0,
		stretch: []float64{0.75, 1, 1, 1.5}[pick(4)], size: []float64{0.6, 0.8, 1, 1}[pick(4)], align: pick(3) - 1}
	if pick(3) == 0 && !strings.HasPrefix(word, "INTER") {
		c.word = strings.ToUpper(word)
	}
	return c
}

// noeTitleCard is where the burst lands.
func noeTitleCard() noeShot {
	return noeShot{word: "interzone", face: 0, shape: shHalf, paint: 1, a: cPink, b: cPurple, stretch: 1, size: 1, theme: true}
}

// noeAt is the card to show f frames after Welcome opened.
func noeAt(f int) noeShot {
	word := 0
	for i, n := range noeFrames {
		if f < max(n, 1) {
			if n == 0 {
				return noeShot{blank: true}
			}
			return noeCard(noeWords[word], i)
		}
		f -= max(n, 1)
		if n > 0 {
			word++
		}
	}
	// After it: every 5–7 seconds, a glitch of two to four cards.
	const period = 150 // frames
	p, at := f/period, f%period
	h := fnv.New32a()
	h.Write([]byte{byte(p), byte(p >> 8), byte(p >> 16)})
	r := h.Sum32()
	start := 30 + int(r%60)
	if at >= start {
		for k := range 2 + int(r/60%3) {
			n := 1 + int(r>>(8+2*k)%3)
			if at < start+n {
				return noeCard(noeWords[(p*5+k)%len(noeWords)], 100+p*4+k)
			}
			start += n
		}
	}
	return noeTitleCard()
}

// noeLen is the burst's length in frames.
func noeLen() int {
	n := 0
	for _, f := range noeFrames {
		n += max(f, 1)
	}
	return n
}

var noeCache = map[string][]string{}

// noeView draws c in w×h cells, always h lines.
func noeView(c noeShot, w, h int) []string {
	key := ""
	if !c.blank {
		key = fmt.Sprint(c, w, h, darkBackground)
		if out, ok := noeCache[key]; ok {
			return out
		}
	}
	out := make([]string, h)
	if c.blank || w < 4 || h < 1 {
		return out
	}
	if c.theme && w < 70 { // narrow: blocks are too coarse to read
		c.shape = shBraille
	}
	ink := noeInk(c.word, noeFaces()[c.face])
	pw, ph := shapeCell[c.shape][0], shapeCell[c.shape][1]
	iw, ih := float64(ink.Bounds().Dx()), float64(ink.Bounds().Dy())
	slant := 0.0
	if c.slant {
		slant = 0.3
	}
	aspect := iw / ih * c.stretch * 2 // in cells across a cell down
	rows := math.Min(float64(h)*c.size, float64(w)/(aspect+2*slant))
	gw, gh := max(1, int(rows*aspect*float64(pw)+0.5)), max(1, int(rows*float64(ph)+0.5))
	g := art.Scale(ink, gw, gh)
	shift := func(y int) int { return int(float64(gh-1-y) * slant * 2 / float64(ph) * float64(pw)) }
	full := gw + shift(0)
	on := func(x, y int) float64 { // the ink at x, y once slanted, 0 to 1
		x -= shift(y)
		if x < 0 || y < 0 || x >= gw || y >= gh {
			return 0
		}
		return float64(g.RGBAAt(x, y).A) / 255
	}
	cw, ch := (full+pw-1)/pw, (gh+ph-1)/ph
	lit := func(x, y int) bool { return on(x, y) > 0.45 }
	colorAt := func(x, y int) color.Color {
		a, b := c.a, c.b
		if !darkBackground && !c.theme { // white would vanish on a light terminal
			if a == color.Color(neon[6]) {
				a = cText
			}
			if b == color.Color(neon[6]) {
				b = cText
			}
		}
		mixed := func(t float64) color.Color {
			if c.theme {
				return mix(a.(ac), b.(ac), t)
			}
			return lerpRGB(a, b, t)
		}
		switch c.paint {
		case 1:
			return mixed(float64(x) / float64(max(1, cw-1)))
		case 2:
			if y*2 >= ch {
				return b
			}
		case 3:
			return neon[(x*len(neon)/max(1, cw)+3)%len(neon)]
		}
		return a
	}
	lines := make([]string, ch)
	for cy := range ch {
		var cells []mcell
		for cx := range cw {
			x0, y0 := cx*pw, cy*ph
			r := ' '
			switch c.shape {
			case shBraille, shOutline:
				var bits uint8
				for dy := range 4 {
					for dx := range 2 {
						x, y := x0+dx, y0+dy
						if lit(x, y) && (c.shape == shBraille || !(lit(x-1, y) && lit(x+1, y) && lit(x, y-1) && lit(x, y+1))) {
							bits |= brailleBit[dy][dx]
						}
					}
				}
				if bits != 0 {
					r = 0x2800 + rune(bits)
				}
			case shHalf:
				r = []rune(" ▀▄█")[b2i(lit(x0, y0))+2*b2i(lit(x0, y0+1))]
			case shScan:
				if lit(x0, y0) {
					r = '▀'
				}
			case shQuad:
				r = []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")[b2i(lit(x0, y0))+2*b2i(lit(x0+1, y0))+4*b2i(lit(x0, y0+1))+8*b2i(lit(x0+1, y0+1))]
			case shShade:
				r = []rune(" ░▒▓█")[min(4, int(on(x0, y0)*5))]
			case shLetters:
				if lit(x0, y0) {
					letters := []rune(strings.ToUpper(c.word))
					r = letters[(cx+cy)%len(letters)]
				}
			case shDots:
				if lit(x0, y0) {
					r = '•'
				}
			}
			cells = append(cells, mcell{r: r, c: colorAt(cx, cy), bold: c.shape == shLetters})
		}
		lines[cy] = cellLine(cells)
	}
	// Placed in the room: down the middle, across as aligned.
	top := (h - ch) / 2
	pad := map[int]int{-1: 0, 0: (w - cw) / 2, 1: w - cw}[c.align]
	for i, l := range lines {
		if top+i >= 0 && top+i < h {
			out[top+i] = strings.Repeat(" ", max(0, pad)) + l
		}
	}
	if len(noeCache) > 400 {
		clear(noeCache)
	}
	noeCache[key] = out
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func lerpRGB(a, b color.Color, t float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	l := func(x, y uint32) uint8 { return uint8((float64(x>>8)*(1-t) + float64(y>>8)*t) + 0.5) }
	return color.RGBA{l(ar, br), l(ag, bg), l(ab, bb), 255}
}
