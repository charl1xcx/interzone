package ui

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"rsc.io/qr"
)

// ── Holographic QR styles ──────────────────────────────────────────
//
// The invite's QR code in iridescent colours that shift across it like
// foil: a palette, a module shape and an optional logo, drawn in the
// terminal (shimmering) or as a PNG card.

type qrPalette struct {
	name  string
	stops []string // the foil's colours, cycled
	dark  bool     // modules glow on black; else they're ink on pearl
}

var qrPalettes = []qrPalette{
	{"opal", []string{"#7ad7f0", "#b48cf2", "#f4a6d7", "#f7e3a3", "#9ef0c9"}, true},
	{"aurora", []string{"#00ffa3", "#00c2ff", "#7a5cff", "#ff4ecd"}, true},
	{"vaporwave", []string{"#ff71ce", "#01cdfe", "#05ffa1", "#b967ff", "#fffb96"}, true},
	{"prism", []string{"#ff4d4d", "#ffb13b", "#f5ff3b", "#3bff6f", "#3bc8ff", "#9a5bff"}, true},
	{"chrome", []string{"#f4f7fb", "#9aa5b4", "#ffffff", "#7d8a9c", "#d5deea"}, true},
	{"oil slick", []string{"#2b1a5a", "#0f6f8f", "#1f7a4b", "#7a5c12", "#6a1b6f"}, false},
	{"sunset foil", []string{"#5b2a86", "#b0124f", "#c24400", "#7a5c00"}, false},
	{"mermaid", []string{"#006d77", "#3a0ca3", "#7209b7", "#0077a8"}, false},
}

var qrShapes = []string{"square", "dots", "rounded", "diamond"}

type qrStyle struct {
	palette, shape int
	logo           bool
}

func (st qrStyle) pal() qrPalette { return qrPalettes[st.palette%len(qrPalettes)] }
func (st qrStyle) shapeName() string {
	return qrShapes[st.shape%len(qrShapes)]
}

// lut is the palette sampled round its cycle, for fast lookups.
func (p qrPalette) lut(n int) []colorful.Color {
	cs := make([]colorful.Color, len(p.stops))
	for i, s := range p.stops {
		cs[i], _ = colorful.Hex(s)
	}
	out := make([]colorful.Color, n)
	for i := range out {
		f := float64(i) / float64(n) * float64(len(cs))
		a := int(f)
		out[i] = cs[a%len(cs)].BlendLab(cs[(a+1)%len(cs)], f-float64(a)).Clamped()
	}
	return out
}

// holoU is where on the foil's cycle the point (x, y), each 0..1, is at
// phase t: a diagonal sweep bent by a ripple, as foil catches light.
func holoU(x, y, t float64) float64 {
	u := 0.75*(x+y)/2 + 0.12*math.Sin(2*math.Pi*1.5*(x-y)) + t
	return u - math.Floor(u)
}

type qrInk struct {
	mod, bg []colorful.Color
	dark    bool
}

func (p qrPalette) inks() qrInk {
	l := p.lut(512)
	bg := make([]colorful.Color, len(l))
	black, _ := colorful.Hex("#07070d")
	white, _ := colorful.Hex("#fbfaff")
	for i := range l {
		c2 := l[(i+len(l)/2)%len(l)] // the opposite hue, behind
		if p.dark {
			bg[i] = c2.BlendLab(black, 0.9)
		} else {
			bg[i] = c2.BlendLab(white, 0.88)
		}
	}
	return qrInk{l, bg, p.dark}
}

func (k qrInk) at(cs []colorful.Color, u float64) colorful.Color {
	return cs[int(u*float64(len(cs)))%len(cs)]
}

// qrGrid is the code with its quiet zone, true where a module is dark,
// and which modules are a finder's (drawn solid, so it scans) or under
// the logo (left clear).
type qrGrid struct {
	n            int
	on, finder   [][]bool
	logo         [4]int // x0, y0, x1, y1 of the clear middle, in modules
	hasLogo      bool
	quiet, coded int
}

func newQRGrid(text string, logo bool) (*qrGrid, error) {
	level := qr.M
	if logo {
		level = qr.H // the logo hides modules: the most error correction
	}
	code, err := qr.Encode(text, level)
	if err != nil {
		return nil, err
	}
	const quiet = 2
	g := &qrGrid{n: code.Size + 2*quiet, quiet: quiet, coded: code.Size, hasLogo: logo}
	g.on, g.finder = make([][]bool, g.n), make([][]bool, g.n)
	s := code.Size
	c0 := (s - s*22/100) / 2 // a fifth of the width, centred
	if c0%2 != s%2 {
		c0--
	}
	c1 := s - c0
	g.logo = [4]int{c0 + quiet, c0 + quiet, c1 + quiet, c1 + quiet}
	for y := range g.n {
		g.on[y], g.finder[y] = make([]bool, g.n), make([]bool, g.n)
		for x := range g.n {
			cx, cy := x-quiet, y-quiet
			if cx < 0 || cy < 0 || cx >= s || cy >= s {
				continue
			}
			g.finder[y][x] = cx < 7 && cy < 7 || cx >= s-7 && cy < 7 || cx < 7 && cy >= s-7
			g.on[y][x] = code.Black(cx, cy) && !(logo && g.inLogo(x, y))
		}
	}
	return g, nil
}

func (g *qrGrid) inLogo(x, y int) bool {
	return g.hasLogo && x >= g.logo[0] && x < g.logo[2] && y >= g.logo[1] && y < g.logo[3]
}

// initial is what the logo shows: the domain's first letter.
func initial(domain string) string {
	for _, r := range domain {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "M"
}

func termColor(c colorful.Color) color.Color { return lipgloss.Color(c.Hex()) }

// qrTerm draws the code in the terminal at phase t, at most h lines tall:
// a module two cells wide in its shape when it fits, else half blocks.
func qrTerm(text, domain string, st qrStyle, t float64, h int) (string, error) {
	g, err := newQRGrid(text, st.logo)
	if err != nil {
		return "", err
	}
	ink := st.pal().inks()
	n := float64(g.n)
	colors := func(x, y int) (colorful.Color, colorful.Color) {
		u := holoU(float64(x)/n, float64(y)/n, t)
		return ink.at(ink.mod, u), ink.at(ink.bg, u)
	}
	var lines []string
	if st.shapeName() == "square" || h < g.n {
		for y := 0; y < g.n; y += 2 {
			var b strings.Builder
			for x := range g.n {
				m, bg := colors(x, y)
				top, bottom := bg, bg
				if g.on[y][x] {
					top = m
				}
				if y+1 < g.n {
					m2, bg2 := colors(x, y+1)
					bottom = bg2
					if g.on[y+1][x] {
						bottom = m2
					}
				}
				b.WriteString(lipgloss.NewStyle().Foreground(termColor(top)).Background(termColor(bottom)).Render("▀"))
			}
			lines = append(lines, b.String())
		}
	} else {
		glyph := map[string]string{"dots": "● ", "rounded": "■ ", "diamond": "◆ "}[st.shapeName()]
		for y := range g.n {
			var b strings.Builder
			for x := range g.n {
				m, bg := colors(x, y)
				cell := "  "
				switch {
				case g.on[y][x] && g.finder[y][x]:
					cell = "██"
				case g.on[y][x]:
					cell = glyph
				}
				b.WriteString(lipgloss.NewStyle().Foreground(termColor(m)).Background(termColor(bg)).Render(cell))
			}
			lines = append(lines, b.String())
		}
		if g.hasLogo { // the letter in the clear middle
			cy, cx := (g.logo[1]+g.logo[3])/2, (g.logo[0]+g.logo[2])/2
			m, bg := colors(cx, cy)
			row := []string{}
			for x := range g.n {
				mm, bb := colors(x, cy)
				cell := "  "
				if g.on[cy][x] {
					cell = map[bool]string{true: "██", false: glyph}[g.finder[cy][x]]
				}
				if x == cx {
					cell = " " + initial(domain)
					mm, bb = m, bg
				}
				row = append(row, lipgloss.NewStyle().Bold(x == cx).Foreground(termColor(mm)).Background(termColor(bb)).Render(cell))
			}
			lines[cy] = strings.Join(row, "")
		}
	}
	return strings.Join(lines, "\n"), nil
}

// ── The PNG card ───────────────────────────────────────────────────

func writeQRCard(path, text, domain, token string, st qrStyle, w int) error {
	img, err := qrCardPNG(text, domain, token, st, w)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, img), f.Close())
}

func mustFace(ttf []byte, size float64) font.Face {
	f, err := opentype.Parse(ttf)
	if err != nil {
		panic(err) // the embedded Go fonts
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return face
}

func rgba(c colorful.Color) color.RGBA {
	r, g, b := c.Clamped().RGB255()
	return color.RGBA{r, g, b, 255}
}

// qrCardPNG draws the invite card w pixels wide: the title, the code in
// the style, the steps and the token.
func qrCardPNG(text, domain, token string, st qrStyle, w int) (image.Image, error) {
	g, err := newQRGrid(text, st.logo)
	if err != nil {
		return nil, err
	}
	u := float64(w) / 100
	h := int(150 * u)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	ink := st.pal().inks()
	white, _ := colorful.Hex("#ffffff")
	// The card: the foil's backing with a soft sheen across it.
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			c := ink.at(ink.bg, holoU(fx, fy*1.5, 0))
			d := (fx+fy)/2 - 0.3
			if sheen := 0.22 * math.Exp(-d*d/0.002); sheen > 0.01 {
				c = c.BlendRgb(white, sheen)
			}
			img.SetRGBA(x, y, rgba(c))
		}
	}
	// The code.
	side := int(84 * u)
	x0, y0 := (w-side)/2, int(17*u)
	mod := float64(side) / float64(g.n)
	shape := st.shapeName()
	inside := func(fx, fy float64, finder bool) bool {
		if finder || shape == "square" {
			return true
		}
		dx, dy := fx-0.5, fy-0.5
		switch shape {
		case "dots":
			return dx*dx+dy*dy < 0.47*0.47
		case "diamond":
			return math.Abs(dx)+math.Abs(dy) < 0.56
		}
		// rounded: a square with corners of radius 0.3
		ax, ay := math.Max(math.Abs(dx)-0.17, 0), math.Max(math.Abs(dy)-0.17, 0)
		return ax*ax+ay*ay < 0.3*0.3
	}
	const ss = 3 // samples a side, for smooth edges
	for py := y0; py < y0+side; py++ {
		for px := x0; px < x0+side; px++ {
			hits := 0
			for sy := range ss {
				for sx := range ss {
					mx := (float64(px-x0) + (float64(sx)+0.5)/ss) / mod
					my := (float64(py-y0) + (float64(sy)+0.5)/ss) / mod
					ix, iy := int(mx), int(my)
					if ix < g.n && iy < g.n && g.on[iy][ix] && inside(mx-float64(ix), my-float64(iy), g.finder[iy][ix]) {
						hits++
					}
				}
			}
			if hits > 0 {
				uu := holoU(float64(px-x0)/float64(side), float64(py-y0)/float64(side), 0)
				bg, _ := colorful.MakeColor(img.RGBAAt(px, py)) // the card under it
				img.SetRGBA(px, py, rgba(bg.BlendRgb(ink.at(ink.mod, uu), float64(hits)/ss/ss)))
			}
		}
	}
	if g.hasLogo { // a disc of foil with the initial cut out of it
		cx := float64(x0) + float64(g.logo[0]+g.logo[2])/2*mod
		cy := float64(y0) + float64(g.logo[1]+g.logo[3])/2*mod
		r := float64(g.logo[2]-g.logo[0]) * mod * 0.42
		for py := int(cy - r - 2); py <= int(cy+r+2); py++ {
			for px := int(cx - r - 2); px <= int(cx+r+2); px++ {
				d := math.Hypot(float64(px)-cx, float64(py)-cy)
				if a := math.Min(1, math.Max(0, r-d+0.5)); a > 0 {
					uu := holoU(float64(px-x0)/float64(side), float64(py-y0)/float64(side), 0)
					cur := img.RGBAAt(px, py)
					base, _ := colorful.MakeColor(cur)
					img.SetRGBA(px, py, rgba(base.BlendRgb(ink.at(ink.mod, uu), a)))
				}
			}
		}
		face := mustFace(gobold.TTF, r*1.25)
		letter := initial(domain)
		adv := font.MeasureString(face, letter)
		m := face.Metrics()
		dot := fixed.Point26_6{X: fixed.I(int(cx)) - adv/2, Y: fixed.I(int(cy)) + (m.Ascent-m.Descent)/2 - m.Descent/4}
		(&font.Drawer{Dst: img, Src: image.NewUniform(rgba(ink.at(ink.bg, 0.3))), Face: face, Dot: dot}).DrawString(letter)
	}
	// The words.
	inkText, faint := rgba(colorful.Color{R: 0.08, G: 0.07, B: 0.12}), rgba(colorful.Color{R: 0.35, G: 0.34, B: 0.42})
	if ink.dark {
		inkText, faint = rgba(colorful.Color{R: 0.96, G: 0.95, B: 1}), rgba(colorful.Color{R: 0.68, G: 0.67, B: 0.76})
	}
	write := func(s string, ttf []byte, size, x, y float64, c color.Color) float64 {
		face := mustFace(ttf, size*u)
		d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(int(x*u), int(y*u))}
		d.DrawString(s)
		return float64(d.Dot.X.Round()) / u
	}
	centre := func(s string, ttf []byte, size, y float64, c color.Color) {
		face := mustFace(ttf, size*u)
		x := (float64(w) - float64(font.MeasureString(face, s).Round())) / 2 / u
		write(s, ttf, size, x, y, c)
	}
	centre("Join "+domain, gobold.TTF, 6.2, 11, inkText)
	y := 112.0
	steps := [][2]string{{"1", "Scan the code to install an app"}, {"2", "In the app, enter the server  "}, {"3", "Sign up with the token"}}
	for i, s := range steps {
		write(s[0], gobold.TTF, 3.6, 9, y, faint)
		end := write(s[1], goregular.TTF, 3.6, 14, y, inkText)
		if i == 1 {
			write(domain, gobold.TTF, 3.6, end, y, inkText)
		}
		y += 6
	}
	if token != "" { // the token in the foil's colours, a letter at a time
		face := mustFace(gomonobold.TTF, 5*u)
		x := (float64(w) - float64(font.MeasureString(face, token).Round())) / 2
		d := &font.Drawer{Dst: img, Face: face, Dot: fixed.P(int(x), int(y*u+1.5*u))}
		for i, r := range token {
			c := ink.at(ink.mod, float64(i)/float64(len(token))*0.8)
			if !ink.dark {
				c = c.BlendLab(colorful.Color{}, 0.1)
			}
			d.Src = image.NewUniform(rgba(c))
			d.DrawString(string(r))
		}
	}
	centre(appsPage, goregular.TTF, 2.4, 146, faint)
	drawSeal(img, domain, int(84*u), int(135*u), int(12*u))
	return img, nil
}
