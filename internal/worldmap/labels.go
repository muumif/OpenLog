package worldmap

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/muumif/openlog/internal/geo"
)

// Label is a text written on the map at a position, such as a country's
// prefix at the country's centre.
type Label struct {
	Text string
	Pos  geo.LatLon
}

// Label colours: light text in a dark halo, readable by day and night.
var (
	labelColor = color.RGBA{0xf4, 0xf4, 0xe8, 0xff}
	haloColor  = color.RGBA{0, 0, 0, 0xa0}
)

// labelFont is the label typeface (Go Bold, BSD licence, in x/image).
var labelFont = func() *opentype.Font {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		panic("worldmap: label font: " + err.Error())
	}
	return f
}()

// labelPx is the label size for a w×h picture, in pixels: 9 to 13.
func labelPx(w, h int) int { return clamp((w+h)/100, 9, 13) }

// face returns the label face of px pixels, made once per size. The
// caller holds m.mu (faces are not safe for concurrent use).
func (m *Map) face(px int) font.Face {
	if f, ok := m.faces[px]; ok {
		return f
	}
	f, err := opentype.NewFace(labelFont, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic("worldmap: label face: " + err.Error())
	}
	if m.faces == nil {
		m.faces = map[int]font.Face{}
	}
	m.faces[px] = f
	return f
}

// drawLabels writes the labels centred on their positions, in order,
// leaving out any that would overlap one already written, run off the
// picture or lie beyond a zoomed azimuthal map's edge. The more the map
// is zoomed, the more of them fit.
func (m *Map) drawLabels(img *image.RGBA, o Options, f frame, xy func(geo.LatLon) pt) {
	if len(o.Labels) == 0 {
		return
	}
	b := img.Bounds()
	face := m.face(labelPx(b.Dx(), b.Dy()))
	met := face.Metrics()
	ascent, height := met.Ascent.Ceil(), (met.Ascent + met.Descent).Ceil()
	d := &font.Drawer{Face: face}
	var taken []image.Rectangle
	for _, l := range o.Labels {
		if l.Text == "" || !shown(f, l.Pos) {
			continue
		}
		p := xy(l.Pos)
		w := d.MeasureString(l.Text).Ceil()
		x, y := int(math.Round(float64(p.X)))-w/2, int(math.Round(float64(p.Y)))-height/2
		box := image.Rect(x-2, y-1, x+w+2, y+height+1) // text, halo and a gap
		if !box.In(b) || f.maxDist > 0 && !inCircle(box, b.Dx()) || overlaps(box, taken) {
			continue
		}
		taken = append(taken, box)
		dot := fixed.P(x, y+ascent)
		d.Dst, d.Src = img, image.NewUniform(haloColor)
		for _, off := range haloOffsets {
			d.Dot = dot.Add(off)
			d.DrawString(l.Text)
		}
		d.Src, d.Dot = image.NewUniform(labelColor), dot
		d.DrawString(l.Text)
	}
}

// haloOffsets draw the text's dark halo one pixel around it.
var haloOffsets = func() []fixed.Point26_6 {
	var out []fixed.Point26_6
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx != 0 || dy != 0 {
				out = append(out, fixed.P(dx, dy))
			}
		}
	}
	return out
}()

// inCircle reports whether all corners of r lie in the circle that fills
// an s×s square.
func inCircle(r image.Rectangle, s int) bool {
	c := float64(s) / 2
	for _, q := range []image.Point{r.Min, {r.Max.X, r.Min.Y}, {r.Min.X, r.Max.Y}, r.Max} {
		if math.Hypot(float64(q.X)-c, float64(q.Y)-c) >= c {
			return false
		}
	}
	return true
}

func overlaps(r image.Rectangle, taken []image.Rectangle) bool {
	for _, t := range taken {
		if r.Overlaps(t) {
			return true
		}
	}
	return false
}
