// Package icon draws the application icon: the letters O and L in Morse
// code (dah dah dah, di dah di dit) on the theme's slate rounded square,
// the O in the theme's sky blue. It is drawn in code so the window icon
// and the packaged application icon come from one source.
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

// Colours from the desktop theme (internal/ui/desktop/theme.go):
// background, separator, primary and foreground.
var (
	slate   = color.NRGBA{0x1b, 0x21, 0x2b, 0xff}
	outline = color.NRGBA{0x3a, 0x45, 0x55, 0xff}
	sky     = color.NRGBA{0x4d, 0xa8, 0xff, 0xff}
	white   = color.NRGBA{0xec, 0xf0, 0xf6, 0xff}
)

// The Morse elements on the 512 grid: x and width of each, on a row 44
// high (a dit is a circle, a dah a capsule).
var (
	rowO = []float64{88, 96, 208, 96, 328, 96}           // — — —
	rowL = []float64{112, 44, 180, 96, 300, 44, 368, 44} // · — · ·
)

// Image draws the icon at size×size pixels.
func Image(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size) / 512 // the design is laid out on a 512 grid
	elements := func(px, py float64, row []float64, top float64) float64 {
		c := 0.0
		for i := 0; i < len(row); i += 2 {
			x0, w := row[i]*s, row[i+1]*s
			c = math.Max(c, coverage(-roundedRect(px, py, x0, top*s, x0+w, (top+44)*s, 22*s)))
		}
		return c
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			edge := roundedRect(px, py, 0, 0, 512*s, 512*s, 112*s)
			bg := coverage(-edge)
			if bg == 0 {
				continue
			}
			c := mix(slate, outline, coverage(6*s+edge)) // a 6-unit outline inside the edge
			c = mix(c, sky, elements(px, py, rowO, 196))
			c = mix(c, white, elements(px, py, rowL, 276))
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

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	l := func(p, q uint8) uint8 { return uint8(float64(p) + (float64(q)-float64(p))*t) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 0xff}
}
