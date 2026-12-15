package ui

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/lucasb-eyer/go-colorful"
)

// ── The server's seal ──────────────────────────────────────────────
//
// Every server has a wax seal of its own, made from its domain: the same
// one on every computer and in every version, so people come to know it.
// It's on Welcome, Backups and the invite cards.

const sealN = 16 // its pixels a side

// seal is domain's seal as pixels; clear ones are outside the wax.
func seal(domain string) (px [sealN][sealN]color.RGBA) {
	sum := sha256.Sum256([]byte("interzone seal " + strings.ToLower(domain)))
	hue := float64(int(sum[0])<<8|int(sum[1])) / 65536 * 360
	motif := math.Mod(hue+[]float64{0, 35, 150, 180}[sum[2]%4], 360)
	lobes, deep := float64(4+4*(sum[3]%3)), 0.35+0.35*float64(sum[4]%3) // round, or scalloped
	// The device, a quarter of it: mirrored left to right and top to bottom.
	const q = 5
	var on [q][q]bool
	bits := uint32(sum[5]) | uint32(sum[6])<<8 | uint32(sum[7])<<16 | uint32(sum[8])<<24
	for y := range q {
		for x := range q {
			on[y][x] = bits>>(y*q+x)&1 == 1
		}
	}
	put := func(x, y int, c colorful.Color) {
		r, g, b := c.Clamped().RGB255()
		px[y][x] = color.RGBA{r, g, b, 255}
	}
	for y := range sealN {
		for x := range sealN {
			dx, dy := float64(x)-(sealN-1)/2.0, float64(y)-(sealN-1)/2.0
			r, a := math.Hypot(dx, dy), math.Atan2(dy, dx)
			edge := 7.9 - deep*(0.5-0.5*math.Cos(a*lobes))
			light := -(dx + dy) / math.Max(r, 1) / math.Sqrt2 // lit from the top left
			qx, qy := int(math.Abs(dx)), int(math.Abs(dy))
			switch {
			case r > edge:
			case r > 5.9: // the wax pressed out at the rim
				put(x, y, colorful.Hsl(hue, 0.62, 0.40+0.12*light))
			case qx < q && qy < q && r < 5.2 && on[qy][qx]:
				put(x, y, colorful.Hsl(motif, 0.75, 0.76+0.06*light))
			default: // the pressed face, its shadow the other way
				put(x, y, colorful.Hsl(hue, 0.60, 0.29-0.05*light))
			}
		}
	}
	return px
}

// sealLines is domain's seal for the terminal, 16 cells by 8; nil in plain
// mode, and while sharing: it would tell which server this is.
func sealLines(domain string) []string {
	if plain || sharing || domain == "" {
		return nil
	}
	px := seal(domain)
	out := make([]string, sealN/2)
	for y := range out {
		cells := make([]mcell, sealN)
		for x := range cells {
			top, low := px[2*y][x], px[2*y+1][x]
			switch {
			case top.A == 0 && low.A == 0:
				cells[x] = mcell{r: ' '}
			case low.A == 0:
				cells[x] = mcell{r: '▀', c: top}
			case top.A == 0:
				cells[x] = mcell{r: '▄', c: low}
			default:
				cells[x] = mcell{r: '▀', c: top, bg: low}
			}
		}
		out[y] = cellLine(cells)
	}
	return out
}

// drawSeal presses domain's seal into img, side pixels wide, at x0, y0.
func drawSeal(img *image.RGBA, domain string, x0, y0, side int) {
	px := seal(domain)
	for y := range side {
		for x := range side {
			if c := px[y*sealN/side][x*sealN/side]; c.A != 0 {
				img.SetRGBA(x0+x, y0+y, c)
			}
		}
	}
}

// sealSVG is domain's seal for the printed card.
func sealSVG(domain string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="seal" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, sealN, sealN)
	for y, row := range seal(domain) {
		for x, c := range row {
			if c.A != 0 {
				fmt.Fprintf(&b, `<path fill="#%02x%02x%02x" d="M%d %dh1v1h-1z"/>`, c.R, c.G, c.B, x, y)
			}
		}
	}
	b.WriteString("</svg>")
	return b.String()
}
