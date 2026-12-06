package worldmap

import (
	"image"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/geo"
)

// Picture is a drawn map and the part of the earth it shows, so that a
// client can move smoothly from one picture to the next (Between). It
// keeps the map without labels and markers: a move blends those and
// draws the markers again at their size, leaving the labels out, so that
// text is not magnified while the map zooms.
type Picture struct {
	Image *image.RGBA
	base  *image.RGBA // the map without labels and markers; shared, not changed
	marks Options     // the markers: Spots, Home, Partner
	frame frame
}

// Draw is Render, keeping the part of the earth the picture shows.
func (m *Map) Draw(size image.Point, now time.Time, o Options) Picture {
	img, base, f := m.render(size, now, o)
	return Picture{Image: img, base: base, marks: Options{Spots: slices.Clone(o.Spots), Home: o.Home, Partner: o.Partner}, frame: f}
}

// Same reports whether p and q show the same part of the earth at the
// same size, so that one can replace the other without moving.
func (p Picture) Same(q Picture) bool {
	return p.Image != nil && q.Image != nil && p.frame == q.frame && p.Image.Bounds() == q.Image.Bounds()
}

// Frame describes the part of the earth a picture shows: an
// equirectangular window for Mercator, the centre and radius of the
// circle for azimuthal (MaxDist > 0).
type Frame struct {
	Mid     float64    `json:"mid"`   // longitude in the middle of the window
	North   float64    `json:"north"` // latitude of the top edge
	LonSpan float64    `json:"lon_span"`
	LatSpan float64    `json:"lat_span"`
	Center  geo.LatLon `json:"center"`
	MaxDist float64    `json:"max_dist"` // azimuthal: radians at the circle's edge
}

// Frame returns the part of the earth p shows.
func (p Picture) Frame() Frame {
	f := p.frame
	if f.maxDist > 0 {
		return Frame{Center: f.center, MaxDist: f.maxDist}
	}
	return Frame{Mid: f.v.mid(), North: f.v.north, LonSpan: f.v.lonSpan(), LatSpan: float64(f.v.h) / f.v.sy}
}

// Between is the map part way from a to b, t from 0 to 1, at b's size:
// the view's size changes geometrically, so a zoom runs at an even pace,
// about the one point that a and b show at the same place in the
// picture, so that what both show stays in sight (a pan with no change
// of size moves linearly). Each pixel takes its colour from the
// pictures that cover it, blended by t where both do. ok is false when
// the two cannot be blended: different projections, or azimuthal maps
// around different centres.
func Between(a, b Picture, t float64) (p Picture, ok bool) {
	fa, fb := a.frame, b.frame
	if a.base == nil || b.base == nil || (fa.maxDist > 0) != (fb.maxDist > 0) || fa.maxDist > 0 && fa.center != fb.center {
		return Picture{}, false
	}
	t = math.Max(0, math.Min(1, t))
	if fb.maxDist > 0 {
		p = betweenAzimuthal(a, b, t)
	} else {
		p = betweenViews(a, b, t)
	}
	p.Image, p.marks = cloneRGBA(p.base), b.marks
	drawMarkers(p.Image, p.marks, p.frame, p.frame.xy(p.Image.Bounds().Dx()))
	return p, true
}

// zoomShare is how far an edge has moved from a's place to b's when the
// span between a and b is span: proportional to the change of span, so
// that the edges move about a fixed point; t when the span stays.
func zoomShare(a, b, span, t float64) float64 {
	if math.Abs(a-b) <= 1e-9*a {
		return t
	}
	return (a - span) / (a - b)
}

// geomLerp moves from x to y by t on a logarithmic scale.
func geomLerp(x, y, t float64) float64 { return math.Exp(math.Log(x) + (math.Log(y)-math.Log(x))*t) }

// betweenViews blends the bases of two Mercator pictures. Rows and columns map
// independently, so each picture's source column and row are worked out
// once per output column and row.
func betweenViews(a, b Picture, t float64) Picture {
	va, vb := a.frame.v, b.frame.v
	latA, latB := float64(va.h)/va.sy, float64(vb.h)/vb.sy
	lonA, lonB := va.lonSpan(), vb.lonSpan()
	lonSpan, latSpan := geomLerp(lonA, lonB, t), geomLerp(latA, latB, t)
	dWest := wrapDeg(vb.mid()-va.mid()) - (lonB-lonA)/2 // b's west edge from a's, the short way
	west := va.west + dWest*zoomShare(lonA, lonB, lonSpan, t)
	north := va.north + (vb.north-va.north)*zoomShare(latA, latB, latSpan, t)
	v := view{w: vb.w, h: vb.h, west: west, north: north, sx: float64(vb.w) / lonSpan, sy: float64(vb.h) / latSpan}

	cols := func(src view) []tap {
		out := make([]tap, v.w)
		for x := range out {
			out[x] = newTap(float64(src.xy(geo.LatLon{Lon: v.lon(x)}).X), src.w)
		}
		return out
	}
	rows := func(src view) []tap {
		out := make([]tap, v.h)
		for y := range out {
			out[y] = newTap(float64(src.xy(geo.LatLon{Lat: v.lat(y), Lon: src.mid()}).Y), src.h)
		}
		return out
	}
	xa, xb, ya, yb := cols(va), cols(vb), rows(va), rows(vb)
	out := image.NewRGBA(image.Rect(0, 0, v.w, v.h))
	byRows(v.h, func(y int) {
		for x := range v.w {
			blend(out, x, y, sample(a.base, xa[x], ya[y]), sample(b.base, xb[x], yb[y]), t)
		}
	})
	return Picture{base: out, frame: frame{v: v}}
}

// betweenAzimuthal blends the bases of two azimuthal pictures around one
// centre: a point keeps its bearing and distance, only the circle's
// radius changes.
func betweenAzimuthal(a, b Picture, t float64) Picture {
	fa, fb := a.frame, b.frame
	maxDist := geomLerp(fa.maxDist, fb.maxDist, t)
	s, sa := b.base.Bounds().Dx(), a.base.Bounds().Dx()
	r, ra := float64(s)/2, float64(sa)/2
	ka, kb := maxDist/fa.maxDist, maxDist/fb.maxDist // shares of a's and b's radius per share of the output's
	out := image.NewRGBA(image.Rect(0, 0, s, s))
	at := func(img *image.RGBA, rs, k, dx, dy float64) [4]uint32 {
		if math.Hypot(dx*k, dy*k) >= 1 {
			return [4]uint32{}
		}
		n := img.Bounds().Dx()
		return sample(img, newTap(rs+dx*k*rs, n), newTap(rs+dy*k*rs, n))
	}
	byRows(s, func(y int) {
		for x := range s {
			dx, dy := (float64(x)+0.5-r)/r, (float64(y)+0.5-r)/r
			if math.Hypot(dx, dy) >= 1 {
				continue // transparent outside the circle
			}
			blend(out, x, y, at(a.base, ra, ka, dx, dy), at(b.base, r, kb, dx, dy), t)
		}
	})
	return Picture{base: out, frame: frame{center: fb.center, maxDist: maxDist}}
}

// byRows calls row for every row 0…h−1, bands of rows in parallel on the
// available processors; rows must write only their own pixels.
func byRows(h int, row func(y int)) {
	n := min(runtime.GOMAXPROCS(0), max(1, h/32))
	var wg sync.WaitGroup
	for k := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := k * h / n; y < (k+1)*h/n; y++ {
				row(y)
			}
		}()
	}
	wg.Wait()
}

// tap is where a position falls between two pixel centres of a row or
// column: pixel i and i+1 weighted 256−f and f; i < 0 when it is outside.
type tap struct {
	i int
	f uint32 // 0…255
}

// newTap places p, in pixels from the edge, on a row or column of n pixels.
func newTap(p float64, n int) tap {
	if p < 0 || p >= float64(n) {
		return tap{i: -1}
	}
	c := math.Max(0, p-0.5) // between pixel centres
	i := min(int(c), n-1)
	if i == n-1 {
		return tap{i: i}
	}
	return tap{i: i, f: uint32((c - float64(i)) * 256)}
}

// sample is img's colour at a position, interpolated between the four
// nearest pixels in 16.16 fixed point (premultiplied RGBA, so
// transparency mixes correctly); all zero when the position is outside.
func sample(img *image.RGBA, x, y tap) [4]uint32 {
	var out [4]uint32
	if x.i < 0 || y.i < 0 {
		return out
	}
	x1, y1 := min(x.i+1, img.Rect.Dx()-1), min(y.i+1, img.Rect.Dy()-1)
	p00, p10 := img.PixOffset(x.i, y.i), img.PixOffset(x1, y.i)
	p01, p11 := img.PixOffset(x.i, y1), img.PixOffset(x1, y1)
	fx, fy := x.f, y.f
	for c := range 4 {
		top := uint32(img.Pix[p00+c])*(256-fx) + uint32(img.Pix[p10+c])*fx
		bottom := uint32(img.Pix[p01+c])*(256-fx) + uint32(img.Pix[p11+c])*fx
		out[c] = top*(256-fy) + bottom*fy
	}
	return out
}

// blend sets out's pixel (x, y) from the two pictures' samples: the one
// that covers it (alpha above zero), or both mixed by t.
func blend(out *image.RGBA, x, y int, a, b [4]uint32, t float64) {
	var c [4]uint32
	switch {
	case a[3] > 0 && b[3] > 0:
		tw := uint32(t * 256)
		for i := range 4 {
			c[i] = (a[i]>>8)*(256-tw) + (b[i]>>8)*tw
		}
	case a[3] > 0:
		c = a
	case b[3] > 0:
		c = b
	default:
		return
	}
	o := out.PixOffset(x, y)
	for i := range 4 {
		out.Pix[o+i] = uint8(min(255, (c[i]+1<<15)>>16))
	}
}
