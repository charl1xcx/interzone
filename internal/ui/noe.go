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
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomediumitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/gofont/gosmallcaps"
	"golang.org/x/image/font/gofont/gosmallcapsitalic"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"interzone/internal/art"
)

// ── Welcome's title ────────────────────────────────────────────────
//
// As the credits open Enter the Void and Climax: when Welcome opens, a
// burst of cards, "interzone" and what it runs, each cut in after a
// tenth of a second or two in another typeface, shape, size, colour and
// effect, landing on the title; then every few seconds a short glitch of
// more. Only the letters flash, never the screen.
//
// A card is drawn as pixels first, in layers (an afterimage of the card
// before, a shadow, echoes, a reflection, colour fringes, the letters, a
// glow), then put through effects (glitch slices, a tracking bar,
// scanlines, dissolving, a wipe, drips, static, flicker), then turned
// into characters: braille, blocks, shades, letters, pipes and more.
// Still (calm, tests, motion off) it's the title alone.

// noeBurst is the burst's cards, the last the one before the title.
var noeBurst = []string{"interzone", "presents", "a", "matrix", "server", "of", "your", "own", "deployed", "anywhere",
	"INTERZONE", "synapse", "element", "telegram", "signal", "whatsapp", "discord", "coturn", "jitsi", "ipfs",
	"mirrors", "blackout", "no yaml", "encrypted", "federated", "interzone"}

// noeMore are a glitch's words, with the burst's.
var noeMore = []string{"conduit", "dendrite", "tuwunel", "mautrix", "borg", "backups", "bridges", "rooms", "spaces",
	"federation", "element call", "ntfy", "draupnir", "sygnal", "MATRIX", "IZ"}

// A step of the burst: a card for frames frames, or nothing (word "").
type noeStep struct {
	word   string
	frames int
}

var noeSteps = sync.OnceValue(func() []noeStep {
	var out []noeStep
	for i, w := range noeBurst {
		r := noeRand(i, 11)
		n := 2 + int(r%3)
		if i == 0 || i == len(noeBurst)-1 {
			n = 6
		}
		out = append(out, noeStep{w, n})
		if r/3%4 == 0 && i < len(noeBurst)-1 {
			out = append(out, noeStep{"", 1})
		}
	}
	return out
})

// noeLen is the burst's length in frames.
func noeLen() int {
	n := 0
	for _, s := range noeSteps() {
		n += s.frames
	}
	return n
}

func noeRand(vals ...int) uint64 {
	h := fnv.New64a()
	for _, v := range vals {
		h.Write([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24), 0x5a})
	}
	return h.Sum64()
}

// The faces: the Go fonts drawn big, and a pixel font.
var noeFaces = sync.OnceValue(func() []font.Face {
	var out []font.Face
	for _, ttf := range [][]byte{gomonobold.TTF, goregular.TTF, gobold.TTF, goitalic.TTF, gobolditalic.TTF, gomedium.TTF,
		gomediumitalic.TTF, gomono.TTF, gomonoitalic.TTF, gomonobolditalic.TTF, gosmallcaps.TTF, gosmallcapsitalic.TTF} {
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

type noeInked struct {
	img   *image.Alpha
	marks []int // where each letter starts, across the image
}

var noeInks = map[string]noeInked{}

// noeInk is word in face as ink, its letters track pixels apart, cropped.
func noeInk(word string, face, track int) noeInked {
	key := fmt.Sprint(word, face, track)
	if in, ok := noeInks[key]; ok {
		return in
	}
	f := noeFaces()[face]
	m := f.Metrics()
	track = track * m.Ascent.Ceil() / 59 // in the big faces' pixels: the pixel font's are smaller
	w := font.MeasureString(f, word).Ceil() + 8 + track*len(word)
	h := (m.Ascent + m.Descent).Ceil() + 8
	img := image.NewAlpha(image.Rect(0, 0, w, h))
	d := font.Drawer{Dst: img, Src: image.Opaque, Face: f, Dot: fixed.P(4, m.Ascent.Ceil()+4)}
	var marks []int
	for _, r := range word {
		marks = append(marks, d.Dot.X.Round())
		d.DrawString(string(r))
		d.Dot.X += fixed.I(track)
	}
	box := image.Rectangle{}
	for y := range h {
		for x := range w {
			if img.AlphaAt(x, y).A > 0 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	out := noeInked{img, marks}
	if !box.Empty() {
		out.img = img.SubImage(box).(*image.Alpha)
		for i := range marks {
			marks[i] -= box.Min.X
		}
	}
	if len(noeInks) > 300 {
		clear(noeInks)
	}
	noeInks[key] = out
	return out
}

// The shapes a pixel grid is drawn in, with how many pixels a cell holds
// across and down, and how many cells a pixel takes (2: a square pixel
// of two cells).
const (
	shBraille = iota
	shHalf
	shQuad
	shShade
	shLetters
	shDots
	shOutline
	shScan
	shRamp
	shHash
	shPipes
	shSlash
	shBinary
	shBig
	shTiles
	shRings
	shapes
)

var shapeCell = [shapes][3]int{{2, 4, 1}, {1, 2, 1}, {2, 2, 1}, {1, 1, 1}, {1, 1, 1}, {1, 1, 1}, {2, 4, 1}, {1, 2, 1},
	{1, 1, 1}, {1, 1, 1}, {1, 1, 1}, {1, 1, 1}, {1, 1, 1}, {1, 1, 2}, {1, 1, 2}, {1, 1, 1}}

// The effects, as bits.
const (
	fxGlow = 1 << iota
	fxShadow
	fxChroma
	fxEcho
	fxSlices
	fxTrack
	fxScan
	fxDissolve
	fxReveal
	fxDrip
	fxNoise
	fxFlicker
	fxWave
	fxShake
	fxZoom
	fxReflect
	fxAfter
	effects = iota
)

// How a card is painted.
const (
	pSolid = iota
	pAcross
	pSplit
	pRainbow
	pLetters
	pLetterRainbow
	pStripes
	pFire
	pDiagonal
	pStrobe
	pRadial
	pChecker
	paints
)

var neon = []color.RGBA{{255, 42, 138, 255}, {255, 43, 43, 255}, {255, 225, 77, 255}, {45, 226, 255, 255}, {57, 255, 122, 255},
	{165, 91, 255, 255}, {255, 255, 255, 255}, {255, 138, 31, 255}, {255, 61, 242, 255}, {61, 107, 255, 255}}

// noeShot is how one word is drawn, age frames into its time.
type noeShot struct {
	word          string
	n             int // the card's number, its randomness
	face, shape   int
	paint         int
	a, b          color.Color
	slant         float64 // across per down; less than 0 leans back
	stretch, size float64
	align         int // -1 left, 0 centre, 1 right
	track         int // letter spacing
	flip          int // 1 upside down, 2 mirrored
	fx            int
	age           int
	upper         bool
	theme, blank  bool
	prev          *noeShot // the card before, for its afterimage
}

// noeCard is the n'th card shown, with word.
func noeCard(word string, n int) noeShot {
	r := noeRand(n, 7)
	pick := func(k int) int { v := int(r % uint64(k)); r /= uint64(k); return v }
	ai := pick(len(neon))
	c := noeShot{word: word, n: n, face: pick(len(noeFaces())), shape: pick(shapes), paint: pick(paints),
		a: neon[ai], b: neon[(ai+1+pick(len(neon)-1))%len(neon)],
		slant:   []float64{0, 0, 0, 0.3, -0.22}[pick(5)],
		stretch: []float64{0.6, 0.8, 1, 1, 1.3, 1.8}[pick(6)], size: []float64{0.5, 0.7, 0.85, 1, 1, 1}[pick(6)],
		align: pick(3) - 1, track: []int{0, 0, 0, 8, 20}[pick(5)], upper: pick(3) == 0}
	if f := pick(12); f < 2 {
		c.flip = f + 1
	}
	if shapeCell[c.shape][0]*shapeCell[c.shape][1] == 1 { // a pixel a cell: only bold capitals read at that size
		c.upper, c.track = true, 0
		c.face = []int{0, 2, 4, 9, 12}[c.face%5]
		c.size, c.stretch = max(c.size, 0.85), 1
	}
	r = noeRand(n, 13) // the effects from bits of their own: up to two looks, and maybe one damage, so the word still reads
	looks := []int{fxGlow, fxShadow, fxChroma, fxEcho, fxReflect, fxAfter, fxZoom, fxWave, fxShake, fxFlicker}
	damage := []int{fxSlices, fxTrack, fxScan, fxDissolve, fxReveal, fxDrip, fxNoise}
	for range 1 + pick(2) {
		c.fx |= looks[pick(len(looks))]
	}
	if pick(2) == 0 {
		c.fx |= damage[pick(len(damage))]
	}
	return c
}

// noeTitleCard is where the burst lands.
func noeTitleCard() noeShot {
	return noeShot{word: "interzone", face: 0, shape: shHalf, paint: pAcross, a: cPink, b: cPurple, stretch: 1, size: 1, theme: true}
}

// noeAt is the card to show f frames after Welcome opened.
func noeAt(f int) noeShot { return noePlay(noeSteps(), 0, f) }

// noePlay is the card f frames into steps, their cards numbered from
// base, then the title with its glitches.
func noePlay(steps []noeStep, base, f int) noeShot {
	var last *noeShot
	for i, s := range steps {
		if f < s.frames {
			if s.word == "" {
				return noeShot{blank: true}
			}
			c := noeCard(s.word, base+i)
			c.age = f
			if f < 2 {
				c.prev = last
			}
			return c
		}
		f -= s.frames
		last = nil
		if s.word != "" {
			p := noeCard(s.word, base+i)
			p.age = s.frames - 1
			last = &p
		}
	}
	// After it: every five or six seconds, a glitch of two to four cards.
	const period = 150 // frames
	p, at := f/period, f%period
	r := noeRand(p, 3)
	start := 30 + int(r%60)
	pool := append(append([]string{}, noeBurst...), noeMore...)
	if at >= start {
		for k := range 2 + int(r/60%3) {
			n := 1 + int(noeRand(p, k)%3)
			if at < start+n {
				c := noeCard(pool[noeRand(p, k, 1)%uint64(len(pool))], 1000+p*4+k)
				c.fx |= fxSlices | fxChroma
				c.age = at - start
				return c
			}
			start += n
		}
	}
	return noeTitleCard()
}

// ── Drawing ────────────────────────────────────────────────────────

// noeGrid is the pixels: ink, colour and layer, the higher in front.
type noeGrid struct {
	w, h int
	a    []float64
	c    []color.Color
	z    []int8
}

func newNoeGrid(w, h int) *noeGrid {
	return &noeGrid{w: w, h: h, a: make([]float64, w*h), c: make([]color.Color, w*h), z: make([]int8, w*h)}
}

func (g *noeGrid) put(x, y int, a float64, c color.Color, z int8) {
	if x < 0 || y < 0 || x >= g.w || y >= g.h || a <= 0.05 {
		return
	}
	i := y*g.w + x
	if g.a[i] > 0 && (g.z[i] > z || g.z[i] == z && g.a[i] >= a) {
		return
	}
	g.a[i], g.c[i], g.z[i] = a, c, z
}

func (g *noeGrid) lit(x, y int) bool {
	return x >= 0 && y >= 0 && x < g.w && y < g.h && g.a[y*g.w+x] > 0.45
}

func (g *noeGrid) clearAt(x, y int) {
	if x >= 0 && y >= 0 && x < g.w && y < g.h {
		g.a[y*g.w+x] = 0
	}
}

// noeGlyph is a card's letters scaled for the grid, and where they go.
type noeGlyph struct {
	img    *image.RGBA
	gw, gh int
	letter []int // the letter at each column
	ox, oy int
	lean   float64 // pixels across per pixel up
	pw, ph int
}

func noePrep(c noeShot, gridW, gridH, pw, ph, cpx int) noeGlyph {
	word := c.word
	if c.upper {
		word = strings.ToUpper(word)
	}
	in := noeInk(word, c.face, c.track)
	iw, ih := float64(in.img.Bounds().Dx()), float64(in.img.Bounds().Dy())
	zoom := 1.0
	if c.fx&fxZoom != 0 {
		zoom = 0.75 + 0.1*float64(min(c.age, 4))
	}
	aspect := iw / ih * c.stretch * 2 // cells across a cell down
	cols, rows := float64(gridW*cpx/pw), float64(gridH/ph)
	h := math.Min(rows*c.size*zoom, (cols-2)/(aspect+2*math.Abs(c.slant)))
	gl := noeGlyph{gw: max(1, int(h*aspect*float64(pw)/float64(cpx)+0.5)), gh: max(1, int(h*float64(ph)+0.5)), pw: pw, ph: ph}
	gl.img = art.Scale(in.img, gl.gw, gl.gh)
	gl.letter = make([]int, gl.gw)
	for x := range gl.gw {
		sx := int(float64(x) * iw / float64(gl.gw))
		for l, m := range in.marks {
			if sx >= m {
				gl.letter[x] = l
			}
		}
	}
	gl.lean = c.slant * 2 / float64(ph) * float64(pw) / float64(cpx)
	full := gl.gw + int(math.Abs(gl.lean)*float64(gl.gh-1))
	gl.ox = map[int]int{-1: pw, 0: (gridW - full) / 2, 1: gridW - full - pw}[c.align]
	gl.oy = (gridH - gl.gh) / 2
	if c.fx&fxShake != 0 {
		r := noeRand(c.n, c.age, 5)
		gl.ox += (int(r%5) - 2) * pw
		gl.oy += (int(r/5%3) - 1) * max(1, ph/2)
	}
	return gl
}

// stamp draws gl at dx, dy, each pixel's colour from col, its ink times
// alpha, on layer z; below, mirrored under the letters as a reflection.
func (g *noeGrid) stamp(gl noeGlyph, c noeShot, dx, dy int, col func(x, y, l int) color.Color, alpha float64, z int8, below bool) {
	for y := range gl.gh {
		for x := range gl.gw {
			sx, sy := x, y
			if c.flip == 2 {
				sx = gl.gw - 1 - x
			}
			if c.flip == 1 {
				sy = gl.gh - 1 - y
			}
			a := float64(gl.img.RGBAAt(sx, sy).A) / 255 * alpha
			if a < 0.05 {
				continue
			}
			X := gl.ox + x + dx
			if gl.lean > 0 {
				X += int(gl.lean * float64(gl.gh-1-y))
			} else {
				X += int(-gl.lean * float64(y))
			}
			if c.fx&fxWave != 0 {
				X += int(math.Sin(float64(y)/float64(gl.ph)*1.4+float64(c.age)*0.9) * float64(gl.pw) * 1.5)
			}
			Y := gl.oy + y + dy
			if below {
				Y = gl.oy + gl.gh + (gl.gh - 1 - y) + dy
				a *= math.Max(0, 1-float64(gl.gh-1-y)/float64(gl.gh)*1.6)
			}
			g.put(X, Y, a, col(x, y, gl.letter[x]), z)
		}
	}
}

func noeBG() color.RGBA {
	if darkBackground {
		return color.RGBA{21, 19, 30, 255}
	}
	return color.RGBA{250, 250, 252, 255}
}

func dimTo(c color.Color, t float64) color.Color { return lerpRGB(c, noeBG(), t) }

// noePainter is how c colours its pixel at x, y, in letter l.
func noePainter(c noeShot, gl noeGlyph) func(x, y, l int) color.Color {
	a, b := c.a, c.b
	if !darkBackground && !c.theme { // white would vanish on a light terminal
		if a == color.Color(neon[6]) {
			a = cText
		}
		if b == color.Color(neon[6]) {
			b = cText
		}
	}
	between := func(t float64) color.Color {
		if c.theme {
			return mix(a.(ac), b.(ac), t)
		}
		return lerpRGB(a, b, t)
	}
	fx := func(x int) float64 { return float64(x) / float64(max(1, gl.gw-1)) }
	fy := func(y int) float64 { return float64(y) / float64(max(1, gl.gh-1)) }
	fire := []color.Color{color.RGBA{255, 240, 120, 255}, color.RGBA{255, 160, 40, 255}, color.RGBA{255, 60, 40, 255}, color.RGBA{170, 20, 60, 255}}
	return func(x, y, l int) color.Color {
		switch c.paint {
		case pAcross:
			return between(fx(x))
		case pSplit:
			if fy(y) >= 0.5 {
				return b
			}
		case pRainbow:
			return neon[(x*len(neon)/max(1, gl.gw)+c.n)%len(neon)]
		case pLetters:
			if l%2 == 1 {
				return b
			}
		case pLetterRainbow:
			return neon[(l+c.n)%len(neon)]
		case pStripes:
			if y/max(1, gl.ph/2)%2 == 1 {
				return b
			}
		case pFire:
			return fire[min(3, int(fy(y)*4))]
		case pDiagonal:
			return between((fx(x) + fy(y)) / 2)
		case pStrobe:
			return neon[(c.age*3+l+c.n)%len(neon)]
		case pRadial:
			dx, dy := fx(x)-0.5, fy(y)-0.5
			return between(math.Min(1, math.Sqrt(dx*dx+dy*dy)*1.6))
		case pChecker:
			if (x/max(1, gl.pw)+y/max(1, gl.ph))%2 == 1 {
				return b
			}
		}
		return a
	}
}

var noeCache = map[string][]string{}

func noeKey(c noeShot) string {
	p := c.prev
	c.prev = nil
	k := fmt.Sprint(c)
	if p != nil {
		k += "<" + noeKey(*p)
	}
	return k
}

// noeView draws c in w×h cells: always h lines, each w wide, so what's
// under it never moves.
func noeView(c noeShot, w, h int) []string {
	key := noeKey(c) + fmt.Sprint(w, h, darkBackground)
	if out, ok := noeCache[key]; ok {
		return out
	}
	out := make([]string, h)
	for i := range out {
		out[i] = strings.Repeat(" ", max(0, w))
	}
	if c.blank || w < 8 || h < 1 {
		return out
	}
	if c.theme && w < 70 { // narrow: blocks are too coarse to read
		c.shape = shBraille
	}
	pw, ph, cpx := shapeCell[c.shape][0], shapeCell[c.shape][1], shapeCell[c.shape][2]
	cols := w / cpx
	g := newNoeGrid(cols*pw, h*ph)
	gl := noePrep(c, g.w, g.h, pw, ph, cpx)
	paint := noePainter(c, gl)
	fixed := func(col color.Color) func(int, int, int) color.Color {
		return func(int, int, int) color.Color { return col }
	}
	dimmed := func(t float64) func(int, int, int) color.Color {
		return func(x, y, l int) color.Color { return dimTo(paint(x, y, l), t) }
	}
	if c.prev != nil && (c.age == 0 || c.fx&fxAfter != 0) { // what the eye still holds of the card before
		p := *c.prev
		p.shape, p.prev = c.shape, nil
		pg := noePrep(p, g.w, g.h, pw, ph, cpx)
		pp := noePainter(p, pg)
		g.stamp(pg, p, 0, 0, func(x, y, l int) color.Color { return dimTo(pp(x, y, l), 0.65) }, 1, -2, false)
	}
	if c.fx&fxShadow != 0 {
		g.stamp(gl, c, pw, max(1, ph/2), fixed(dimTo(c.a, 0.75)), 1, -1, false)
	}
	if c.fx&fxEcho != 0 {
		for k := 2; k >= 1; k-- {
			g.stamp(gl, c, -k*2*pw, 0, dimmed(0.3*float64(k)+0.1), 1, -1, false)
		}
	}
	if c.fx&fxReflect != 0 {
		g.stamp(gl, c, 0, 1, dimmed(0.55), 1, -1, true)
	}
	if c.fx&fxChroma != 0 {
		k := pw * (1 + c.age%2)
		g.stamp(gl, c, -k, 0, fixed(color.RGBA{255, 40, 70, 255}), 1, 0, false)
		g.stamp(gl, c, k, 0, fixed(color.RGBA{40, 230, 255, 255}), 1, 0, false)
	}
	g.stamp(gl, c, 0, 0, paint, 1, 2, false)
	if c.fx&fxGlow != 0 {
		r := max(1, pw/2+ph/4)
		for y := range g.h {
			for x := range g.w {
				i := y*g.w + x
				if g.z[i] != 2 || g.a[i] < 0.45 {
					continue
				}
				for dy := -r; dy <= r; dy++ {
					for dx := -r; dx <= r; dx++ {
						g.put(x+dx, y+dy, 0.9, dimTo(g.c[i], 0.6), 1)
					}
				}
			}
		}
	}
	noeAfter(g, c, gl)
	for i, l := range noeCells(g, c, pw, ph, cpx) {
		out[i] = l + strings.Repeat(" ", max(0, w-cols*cpx))
	}
	if len(noeCache) > 400 {
		clear(noeCache)
	}
	noeCache[key] = out
	return out
}

// noeAfter puts the grid through c's effects.
func noeAfter(g *noeGrid, c noeShot, gl noeGlyph) {
	pw, ph := gl.pw, gl.ph
	rnd := func(salt ...int) uint64 { return noeRand(append([]int{c.n, c.age}, salt...)...) }
	shiftRow := func(y, by int) {
		if y < 0 || y >= g.h || by == 0 {
			return
		}
		row := y * g.w
		a, cl, z := append([]float64{}, g.a[row:row+g.w]...), append([]color.Color{}, g.c[row:row+g.w]...), append([]int8{}, g.z[row:row+g.w]...)
		for x := range g.w {
			s := x - by
			if s < 0 || s >= g.w {
				g.a[row+x] = 0
				continue
			}
			g.a[row+x], g.c[row+x], g.z[row+x] = a[s], cl[s], z[s]
		}
	}
	if c.fx&fxSlices != 0 { // cut into bands, slid apart
		for k := range 2 + int(rnd(1)%3) {
			r := rnd(2, k)
			y0, n := int(r%uint64(g.h)), 1+int(r/97%uint64(max(1, ph*2)))
			by := (int(r/7%13) - 6) * pw
			for y := y0; y < y0+n; y++ {
				shiftRow(y, by)
			}
		}
	}
	if c.fx&fxTrack != 0 { // a tape's tracking bar rolling down
		y0 := (c.age*ph*2 + int(rnd(3)%uint64(g.h))) % g.h
		for y := y0; y < min(g.h, y0+max(1, ph)); y++ {
			shiftRow(y, (int(rnd(4, y)%9)-4)*pw)
			for x := range g.w {
				if rnd(5, x, y)%5 == 0 {
					g.put(x, y, 1, color.RGBA{200, 200, 210, 255}, 3)
				}
			}
		}
	}
	for y := range g.h {
		for x := range g.w {
			switch {
			case c.fx&fxScan != 0 && y%2 == 1 && ph > 1:
				g.clearAt(x, y)
			case c.fx&fxDissolve != 0 && float64(rnd(6, x, y)%1000)/1000 < math.Max(0, 0.6-0.18*float64(c.age)):
				g.clearAt(x, y)
			case c.fx&fxReveal != 0 && x >= gl.ox+(g.w-gl.ox)*(c.age+1)/3:
				g.clearAt(x, y)
			}
		}
	}
	if c.fx&fxDrip != 0 { // the letters run
		for x := range g.w {
			for y := g.h - 1; y >= 0; y-- {
				if !g.lit(x, y) {
					continue
				}
				if rnd(8, x)%3 == 0 {
					n := int(rnd(7, x) % uint64((c.age+1)*max(1, ph)))
					for k := 1; k <= n; k++ {
						g.put(x, y+k, 0.9, dimTo(g.c[y*g.w+x], 0.2+0.4*float64(k)/float64(n+1)), 1)
					}
				}
				break
			}
		}
	}
	if c.fx&fxNoise != 0 { // static
		for y := range g.h {
			for x := range g.w {
				if rnd(9, x, y)%60 == 0 {
					g.put(x, y, 1, dimTo(color.RGBA{220, 220, 235, 255}, 0.5), -3)
				}
			}
		}
	}
	if c.fx&fxFlicker != 0 && rnd(10)%2 == 0 {
		for i, cl := range g.c {
			if cl != nil {
				g.c[i] = dimTo(cl, 0.55)
			}
		}
	}
}

var (
	pipeRunes = []rune("■╸╹┛╺━┗┻╻┓┃┫┏┳┣╋") // by the lit neighbours: left 1, up 2, right 4, down 8
	rampRunes = []rune(" .:-=+*#%@")
	quadRunes = []rune(" ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█")
)

// noeCells turns the grid into lines of c's shape.
func noeCells(g *noeGrid, c noeShot, pw, ph, cpx int) []string {
	cw, ch := g.w/pw, g.h/ph
	lines := make([]string, ch)
	letters := []rune(strings.ReplaceAll(strings.ToUpper(c.word), " ", ""))
	for cy := range ch {
		var cells []mcell
		for cx := range cw {
			x0, y0 := cx*pw, cy*ph
			// The cell's colour: its frontmost lit pixel's, else its most inked.
			var col color.Color
			z, best := int8(-128), 0.0
			for dy := range ph {
				for dx := range pw {
					i := (y0+dy)*g.w + x0 + dx
					if g.a[i] <= 0.05 {
						continue
					}
					if g.a[i] > 0.45 && g.z[i] > z || col == nil && g.a[i] > best {
						col, best = g.c[i], g.a[i]
						if g.a[i] > 0.45 {
							z = g.z[i]
						}
					}
				}
			}
			cov := g.a[y0*g.w+x0]
			on := g.lit(x0, y0)
			r, r2 := ' ', rune(0)
			switch c.shape {
			case shBraille, shOutline:
				var bits uint8
				for dy := range 4 {
					for dx := range 2 {
						x, y := x0+dx, y0+dy
						if g.lit(x, y) && (c.shape == shBraille || !(g.lit(x-1, y) && g.lit(x+1, y) && g.lit(x, y-1) && g.lit(x, y+1))) {
							bits |= brailleBit[dy][dx]
						}
					}
				}
				if bits != 0 {
					r = 0x2800 + rune(bits)
				}
			case shHalf:
				r = []rune(" ▀▄█")[b2i(on)+2*b2i(g.lit(x0, y0+1))]
			case shScan:
				if on {
					r = '▀'
				}
			case shQuad:
				r = quadRunes[b2i(on)+2*b2i(g.lit(x0+1, y0))+4*b2i(g.lit(x0, y0+1))+8*b2i(g.lit(x0+1, y0+1))]
			case shShade:
				r = []rune(" ░▒▓█")[min(4, int(cov*5))]
			case shRamp:
				r = rampRunes[min(9, int(cov*10))]
			case shLetters:
				if on && len(letters) > 0 {
					r = letters[(cx+cy)%len(letters)]
				}
			case shDots:
				if on {
					r = '•'
				}
			case shHash:
				if on {
					r = '#'
				}
			case shRings:
				if on {
					r = 'o'
					if cov > 0.85 {
						r = 'O'
					}
				}
			case shSlash:
				if on {
					r = '/'
					if cy%2 == 1 {
						r = '\\'
					}
				}
			case shBinary:
				if on {
					r = '0' + rune(noeRand(cx, cy, c.n, c.age/2)%2)
				}
			case shPipes:
				if on {
					r = pipeRunes[b2i(g.lit(x0-1, y0))+2*b2i(g.lit(x0, y0-1))+4*b2i(g.lit(x0+1, y0))+8*b2i(g.lit(x0, y0+1))]
				}
			case shBig:
				r, r2 = ' ', ' '
				if on {
					r, r2 = '█', '█'
				}
			case shTiles:
				r, r2 = ' ', ' '
				if on {
					r, r2 = '[', ']'
				}
			}
			if col == nil {
				col = cText
			}
			cells = append(cells, mcell{r: r, c: col, bold: c.shape == shLetters || c.shape == shHash})
			if cpx == 2 {
				cells = append(cells, mcell{r: r2, c: col})
			}
		}
		lines[cy] = cellLine(cells)
	}
	return lines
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
