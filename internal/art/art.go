// Package art is interzone's pictures: its icon, for the desktop entry.
package art

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"sync"

	xdraw "golang.org/x/image/draw"
)

//go:embed icon.png
var iconPNG []byte

var (
	icon = sync.OnceValue(func() image.Image { return decode(iconPNG) })
)

func decode(b []byte) image.Image {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic("art: " + err.Error()) // embedded: broken only by a bad build
	}
	return img
}

// Icon is the icon as a size×size PNG.
func Icon(size int) []byte {
	if size == icon().Bounds().Dx() {
		return iconPNG
	}
	var out bytes.Buffer
	_ = png.Encode(&out, Scale(icon(), size, size))
	return out.Bytes()
}

// Scale resizes img to w×h, averaging what each pixel covers.
func Scale(img image.Image, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return out
}
