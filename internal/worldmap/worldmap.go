// Package worldmap draws a world map with the gray line: the earth by day
// with a darker gray line band between sunset and the twilight terminator
// and the night side beyond, or only the terminator line and the sun,
// plus country prefixes (labels.go), the stations that spotted us, the
// home station and the station being worked. The "Mercator" projection is the equirectangular map
// centred on the station's longitude; "Azimuthal" is azimuthal
// equidistant around the station. Zooming and fitting the map to the two
// stations draw the part shown at full detail (view.go). The earth is
// drawn from Natural Earth outlines (earth.go).
package worldmap

import (
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/vector"

	"github.com/muumif/openlog/internal/geo"
)

// Projection is the map projection.
type Projection string

// Projections, named as in the Projection menu.
const (
	Mercator  Projection = "mercator"
	Azimuthal Projection = "azimuthal"
)

// Twilight is the sun elevation that ends the gray line.
type Twilight string

// Twilight terminators: civil -6°, nautical -12°.
const (
	Civil    Twilight = "civil"
	Nautical Twilight = "nautical"
)

// Zoom limits and steps: the menu multiplies or divides by ZoomStep, a
// mouse wheel step changes the zoom by WheelStep.
const (
	MinZoom   = 1.0
	MaxZoom   = 3.0
	ZoomStep  = 1.2
	WheelStep = 0.05
)

// ClampZoom keeps a zoom factor within MinZoom…MaxZoom.
func ClampZoom(z float64) float64 { return math.Max(MinZoom, math.Min(MaxZoom, z)) }

// Options choose what the map shows (the map's context menu) and the
// stations marked on it.
type Options struct {
	GrayLine       bool // Day and night → Shade the night side
	TerminatorOnly bool // Day and night → Day/night line only
	Twilight       Twilight
	DFLayer        bool // Ionospheric gray line: the gray line runs from D to F layer sunset
	Projection     Projection
	Zoom           float64    // 1…3, magnifies the centre
	Fit            bool       // with Home and Partner: show both as large as they fit (Zoom is then not used)
	Center         geo.LatLon // the station
	Spots          []Spot     // stations that spotted us (Display spotters)
	Home           *geo.LatLon
	Partner        *geo.LatLon // the station being worked
	Labels         []Label     // country prefixes, most important first
}

// Spot is a spotter's position. Second marks spots on radio 2's band,
// drawn in radio 2's colour (yellow) instead of radio 1's (red).
type Spot struct {
	geo.LatLon
	Second bool
}

// Marker colours: the radio colours for spotters, yellow for the
// terminator, white for home, magenta for the station worked.
var (
	radio1Color  = color.RGBA{0xff, 0, 0, 0xff}
	radio2Color  = color.RGBA{0xff, 0xff, 0, 0xff}
	lineColor    = color.RGBA{0xff, 0xff, 0, 0xff}
	homeColor    = color.RGBA{0xff, 0xff, 0xff, 0xff}
	partnerColor = color.RGBA{0xff, 0x3c, 0xc8, 0xff}
	outlineColor = color.RGBA{0x10, 0x10, 0x10, 0xff}
	sunColor     = color.RGBA{0xff, 0xd8, 0x20, 0xff}
	sunEdgeColor = color.RGBA{0xff, 0x8c, 0x00, 0xff}
)

// Map draws world maps. It keeps the earth layers per size and the last
// gray line picture, so redrawing for new markers is cheap. It is safe
// for concurrent use.
type Map struct {
	mu      sync.Mutex
	earth   func(v view) *Layers // drawEarth; tests swap it
	layers  map[view]*Layers
	baseKey baseKey
	base    *image.RGBA       // the earth and gray line, no labels or markers
	labels  []Label           // the labels on labeled
	labeled *image.RGBA       // base with the labels
	faces   map[int]font.Face // label faces by pixel size
}

// frame is the part of the earth a picture shows: a view for Mercator;
// for azimuthal, the centre and the distance at the circle's edge.
type frame struct {
	v       view
	center  geo.LatLon
	maxDist float64 // radians
}

// frame chooses what a w×h picture shows: the home and partner stations
// when fitting, else the whole earth magnified by Zoom.
func (o Options) frame(w, h int) frame {
	z := ClampZoom(o.Zoom)
	fit := o.Fit && o.Home != nil && o.Partner != nil
	if o.Projection == Azimuthal {
		f := frame{center: o.Center, maxDist: math.Pi / z}
		if fit {
			f.maxDist = fitDistance(geo.DistanceKm(o.Center.Lat, o.Center.Lon, o.Partner.Lat, o.Partner.Lon) / earthKm)
		}
		return f
	}
	if fit {
		if v, ok := fitView(w, h, *o.Home, *o.Partner); ok {
			return frame{v: v}
		}
	}
	return frame{v: spanView(w, h, geo.LatLon{Lon: o.Center.Lon}, 360/z, 180/z)}
}

// xy is the projection of an s pixels wide picture of f.
func (f frame) xy(s int) func(geo.LatLon) pt {
	if f.maxDist > 0 {
		return func(ll geo.LatLon) pt { return azimuthalXY(ll, f.center, s, f.maxDist) }
	}
	return f.v.xy
}

// earthKm is the earth's mean radius.
const earthKm = 6371

// baseKey identifies a base picture: everything but labels and markers.
type baseKey struct {
	size                   image.Point
	minute                 int64
	grayLine, termOnly, df bool
	twilight               Twilight
	projection             Projection
	frame                  frame
}

// New returns a map drawing the Natural Earth outlines.
func New() *Map { return &Map{earth: drawEarth} }

// Render draws the map for the time now. The Mercator map fills size;
// the azimuthal one is a circle in a square as high as size, transparent
// outside the circle.
func (m *Map) Render(size image.Point, now time.Time, o Options) *image.RGBA {
	return m.Draw(size, now, o).Image
}

// render draws the picture: the base (earth and gray line), cached per
// key, then the labels, cached per base, then the markers. base is the
// picture before labels and markers; it is shared and not to be changed.
func (m *Map) render(size image.Point, now time.Time, o Options) (img, base *image.RGBA, f frame) {
	w, h := max(size.X, 2), max(size.Y, 2)
	if o.Projection == Azimuthal {
		w, h = min(w, h), min(w, h)
	}
	f = o.frame(w, h)
	key := baseKey{image.Pt(w, h), now.Unix() / 60, o.GrayLine, o.TerminatorOnly, o.DFLayer, o.Twilight, o.Projection, f}
	xy := f.xy(w)
	m.mu.Lock()
	if m.base == nil || m.baseKey != key {
		m.base, m.baseKey, m.labeled = m.drawBase(w, now, o, f), key, nil
	}
	if len(o.Labels) > 0 && (m.labeled == nil || !slices.Equal(m.labels, o.Labels)) {
		m.labeled = cloneRGBA(m.base)
		m.drawLabels(m.labeled, o, f, xy)
		m.labels = slices.Clone(o.Labels)
	}
	base, top := m.base, m.base
	if len(o.Labels) > 0 {
		top = m.labeled
	}
	img = cloneRGBA(top)
	m.mu.Unlock()

	drawMarkers(img, o, f, xy)
	return img, base, f
}

// cloneRGBA is a copy of img.
func cloneRGBA(img *image.RGBA) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	copy(out.Pix, img.Pix)
	return out
}

// drawBase draws the projected map with the gray line.
func (m *Map) drawBase(s int, now time.Time, o Options, f frame) *image.RGBA {
	if o.Projection == Azimuthal {
		return m.azimuthal(s, now, o, f)
	}
	return m.mercator(f.v, now, o)
}

// shown reports whether a position is on the map of f: always on
// Mercator, within the circle's edge on azimuthal.
func shown(f frame, ll geo.LatLon) bool {
	return f.maxDist == 0 || geo.DistanceKm(f.center.Lat, f.center.Lon, ll.Lat, ll.Lon)/earthKm <= f.maxDist
}

// earthLayers returns the earth in view v, drawing it once per view.
func (m *Map) earthLayers(v view) *Layers {
	if l, ok := m.layers[v]; ok {
		return l
	}
	if m.layers == nil || len(m.layers) > 6 {
		m.layers = map[view]*Layers{}
	}
	l := m.earth(v)
	m.layers[v] = l
	return l
}

// mercator draws view v of the equirectangular map with the gray line.
func (m *Map) mercator(v view, now time.Time, o Options) *image.RGBA {
	l := m.earthLayers(v)
	img := image.NewRGBA(l.Day.Bounds())
	copy(img.Pix, l.Day.Pix)
	if !o.GrayLine {
		return img
	}
	sun := geo.SubsolarPoint(now)
	grayElev, nightElev := o.elevations()
	if o.TerminatorOnly {
		drawSun(img, v.xy(sun), float32(max(5, (v.w+v.h)/110)))
		r := vector.NewRasterizer(v.w, v.h)
		for _, path := range mapPaths(geo.Terminator(now, grayElev), v) {
			strokeLine(r, path, float32(max(1, (v.w+v.h)/1000)))
		}
		r.Draw(img, img.Bounds(), image.NewUniform(lineColor), image.Point{})
		return img
	}
	shadeByElevation(img, l, v, sun, grayElev, nightElev)
	return img
}

// Nominal heights of the ionosphere's D and F layers for the D/F layer
// gray line: it starts when the sun sets on the D layer and ends when it
// sets on the F layer.
const (
	dLayerKm = 75
	fLayerKm = 300
)

// elevations are the sun elevations of the gray line's two edges.
func (o Options) elevations() (gray, night float64) {
	switch {
	case o.DFLayer:
		return -geo.ShadowDepression(dLayerKm), -geo.ShadowDepression(fLayerKm)
	case o.Twilight == Civil:
		return 0, -6
	}
	return 0, -12
}

// shadeByElevation paints each pixel of img, view v, from the layer for
// the sun's elevation at its centre: Day above grayElev, Gray down to
// nightElev, Night below, blending across a pixel at each edge.
func shadeByElevation(img *image.RGBA, l *Layers, v view, sun geo.LatLon, grayElev, nightElev float64) {
	w, h := v.w, v.h
	sinDecl, cosDecl := math.Sincos(geo.Radians(sun.Lat))
	cosHour := make([]float64, w) // cos of each column's hour angle
	for x := range w {
		cosHour[x] = math.Cos(geo.Radians(v.lon(x) - sun.Lon))
	}
	// Compare sines of elevations; near the horizon one pixel row spans
	// about geo.Radians(1/sy) of sine.
	sinGray, sinNight, edge := math.Sin(geo.Radians(grayElev)), math.Sin(geo.Radians(nightElev)), geo.Radians(1/v.sy)
	frac := func(v float64) float64 { return math.Max(0, math.Min(1, v/edge+0.5)) }
	for y := range h {
		sinLat, cosLat := math.Sincos(geo.Radians(v.lat(y)))
		for x := range w {
			sinElev := sinLat*sinDecl + cosLat*cosDecl*cosHour[x]
			gray, night := frac(sinGray-sinElev), frac(sinNight-sinElev)
			if gray == 0 {
				continue // day: already copied
			}
			i := img.PixOffset(x, y)
			day, dusk, dark := l.Day.Pix[i:i+4], l.Gray.Pix[i:i+4], l.Night.Pix[i:i+4]
			for c := range 4 {
				v := float64(day[c])*(1-gray) + float64(dusk[c])*(gray-night) + float64(dark[c])*night
				img.Pix[i+c] = uint8(v + 0.5)
			}
		}
	}
}

// azimuthal projects the gray line map around the centre, each pixel
// taking the colour of the point at its bearing and distance. The edge of
// the circle is the antipode.
func (m *Map) azimuthal(s int, now time.Time, o Options, f frame) *image.RGBA {
	sv := azimuthalSource(s, f)
	src := m.mercator(sv, now, o)
	out := image.NewRGBA(image.Rect(0, 0, s, s))
	r := float64(s) / 2
	lat0, lon0 := geo.Radians(f.center.Lat), geo.Radians(f.center.Lon)
	for y := range s {
		for x := range s {
			dx, dy := float64(x)+0.5-r, r-float64(y)-0.5
			dist := math.Hypot(dx, dy) / r * f.maxDist
			if dist >= f.maxDist {
				continue // transparent outside the circle
			}
			az := math.Pi/2 - math.Atan2(dy, dx)
			lat := math.Asin(math.Sin(lat0)*math.Cos(dist) + math.Cos(lat0)*math.Sin(dist)*math.Cos(az))
			lon := lon0 + math.Atan2(math.Sin(az)*math.Sin(dist)*math.Cos(lat0), math.Cos(dist)-math.Sin(lat0)*math.Sin(lat))
			q := sv.xy(geo.LatLon{Lat: geo.Degrees(lat), Lon: geo.Degrees(lon)})
			qx, qy := clamp(int(q.X), 0, sv.w-1), clamp(int(q.Y), 0, sv.h-1)
			i, j := src.PixOffset(qx, qy), out.PixOffset(x, y)
			copy(out.Pix[j:j+4], src.Pix[i:i+4])
		}
	}
	return out
}

// azimuthalSource is the equirectangular view an s×s azimuthal map of f
// is resampled from: the whole earth, or for a zoomed map the box around
// the circle, at about twice the circle's resolution.
func azimuthalSource(s int, f frame) view {
	if f.maxDist >= math.Pi/2 {
		return worldView(2*s, s, f.center.Lon)
	}
	latHalf := geo.Degrees(f.maxDist) * 1.05
	lonSpan := 360.0
	if top := math.Abs(f.center.Lat) + latHalf; top < 85 {
		lonSpan = math.Min(360, 2*latHalf/math.Cos(geo.Radians(top)))
	}
	latSpan := math.Min(180, 2*latHalf)
	h := int(math.Ceil(float64(s) * latSpan / geo.Degrees(f.maxDist)))
	w := min(4*s, int(math.Ceil(float64(h)*lonSpan/latSpan)))
	return spanView(max(w, 2), max(h, 2), f.center, lonSpan, latSpan)
}

// drawMarkers draws the spotters as dots, (w+h)/250+3 pixels wide, then
// the home station and the station worked, a little larger and outlined.
// On a zoomed azimuthal map, stations beyond its edge are left out.
func drawMarkers(img *image.RGBA, o Options, f frame, xy func(geo.LatLon) pt) {
	b := img.Bounds()
	d := float32((b.Dx()+b.Dy())/250 + 3)
	dot := func(p pt, rad float32, c color.RGBA) {
		r := vector.NewRasterizer(b.Dx(), b.Dy())
		disc(r, p, rad)
		r.Draw(img, b, image.NewUniform(c), image.Point{})
	}
	for _, s := range o.Spots {
		if !shown(f, s.LatLon) {
			continue
		}
		c := radio1Color
		if s.Second {
			c = radio2Color
		}
		dot(xy(s.LatLon), d/2, c)
	}
	for _, mk := range []struct {
		pos *geo.LatLon
		c   color.RGBA
	}{{o.Home, homeColor}, {o.Partner, partnerColor}} {
		if mk.pos != nil && shown(f, *mk.pos) {
			p := xy(*mk.pos)
			dot(p, d*0.8+1, outlineColor)
			dot(p, d*0.8, mk.c)
		}
	}
}

// drawSun draws a sun of radius rad with eight rays.
func drawSun(img *image.RGBA, c pt, rad float32) {
	b := img.Bounds()
	rays := vector.NewRasterizer(b.Dx(), b.Dy())
	for i := range 8 {
		a := math.Pi / 4 * float64(i)
		dx, dy := float32(math.Cos(a)), float32(math.Sin(a))
		strokeLine(rays, []pt{{c.X + dx*rad*1.2, c.Y + dy*rad*1.2}, {c.X + dx*rad*1.8, c.Y + dy*rad*1.8}}, max(1, rad/4))
	}
	rays.Draw(img, b, image.NewUniform(sunEdgeColor), image.Point{})
	edge := vector.NewRasterizer(b.Dx(), b.Dy())
	disc(edge, c, rad)
	edge.Draw(img, b, image.NewUniform(sunEdgeColor), image.Point{})
	body := vector.NewRasterizer(b.Dx(), b.Dy())
	disc(body, c, rad*0.8)
	body.Draw(img, b, image.NewUniform(sunColor), image.Point{})
}

// mercatorXY is a position on the w×h equirectangular map.
func mercatorXY(ll geo.LatLon, w, h int) pt {
	return pt{float32((180 + ll.Lon) * float64(w) / 360), float32((90 - ll.Lat) * float64(h) / 180)}
}

// azimuthalXY is a position on the s×s azimuthal map around centre whose
// edge is maxDist radians away.
func azimuthalXY(ll, centre geo.LatLon, s int, maxDist float64) pt {
	dist := geo.DistanceKm(centre.Lat, centre.Lon, ll.Lat, ll.Lon) / earthKm / maxDist // share of the radius
	az := geo.Radians(geo.Bearing(centre.Lat, centre.Lon, ll.Lat, ll.Lon))
	return pt{float32((math.Sin(az)*dist + 1) * float64(s) / 2), float32((-math.Cos(az)*dist + 1) * float64(s) / 2)}
}

// mapPaths projects a line of positions onto view v, breaking it where
// it crosses the meridian opposite the view's middle so that no piece
// runs across the whole map.
func mapPaths(line []geo.LatLon, v view) [][]pt {
	var paths [][]pt
	var cur []pt
	for i, ll := range line {
		r := v.rel(ll.Lon)
		if i > 0 {
			prev := line[i-1]
			pr := v.rel(prev.Lon)
			if d := r - pr; math.Abs(d) > 180 {
				edge := math.Copysign(180, pr)
				f := (edge - pr) / (r - math.Copysign(360, d) - pr)
				lat := prev.Lat + f*(ll.Lat-prev.Lat)
				paths = append(paths, append(cur, v.xyRel(edge, lat)))
				cur = []pt{v.xyRel(-edge, lat)}
			}
		}
		cur = append(cur, v.xyRel(r, ll.Lat))
	}
	return append(paths, cur)
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }
