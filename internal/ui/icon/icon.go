// Package icon draws the application icon: an antenna radiating waves on
// a blue rounded square. It is drawn in code so the window icon and the
// packaged application icon come from one source.
package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// PNG returns the icon as a size×size PNG.
func PNG(size int) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, Image(size))
	return buf.Bytes()
}

// Image draws the icon at size×size pixels.
func Image(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size) / 512 // the design is laid out on a 512 grid
	top := color.NRGBA{0x1f, 0x6f, 0xeb, 0xff}
	bottom := color.NRGBA{0x10, 0x2a, 0x43, 0xff}
	white := color.NRGBA{0xff, 0xff, 0xff, 0xff}
	cx, cy := 170*s, 340*s // antenna tip
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			bg := coverage(-roundedRect(px, py, 24*s, 24*s, 488*s, 488*s, 96*s))
			if bg == 0 {
				continue
			}
			c := mix(top, bottom, py/float64(size))
			// mast and tip
			fg := coverage(-box(px, py, 158*s, cy, 182*s, 440*s))
			fg = math.Max(fg, coverage(28*s-math.Hypot(px-cx, py-cy)))
			// three wave arcs toward the upper right
			dx, dy := px-cx, cy-py
			if dx > 0 && dy > 0 {
				r := math.Hypot(dx, dy)
				for _, ring := range []float64{95, 160, 225} {
					fg = math.Max(fg, coverage(13*s-math.Abs(r-ring*s)))
				}
			}
			c = mix(c, white, fg)
			c.A = uint8(bg * 255)
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// coverage turns a signed distance (positive inside) into pixel coverage.
func coverage(d float64) float64 { return math.Max(0, math.Min(1, d+0.5)) }

// roundedRect is the signed distance to a rounded rectangle (negative inside).
func roundedRect(x, y, x0, y0, x1, y1, r float64) float64 {
	qx := math.Abs(x-(x0+x1)/2) - ((x1-x0)/2 - r)
	qy := math.Abs(y-(y0+y1)/2) - ((y1-y0)/2 - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func box(x, y, x0, y0, x1, y1 float64) float64 { return roundedRect(x, y, x0, y0, x1, y1, 0) }

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	l := func(p, q uint8) uint8 { return uint8(float64(p) + (float64(q)-float64(p))*t) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 0xff}
}
