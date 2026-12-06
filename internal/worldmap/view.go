package worldmap

import (
	"math"

	"github.com/muumif/openlog/internal/geo"
)

// view is the part of the earth a w×h equirectangular picture shows: its
// top-left corner is at west / north, with sx and sy pixels per degree of
// longitude and latitude. Longitudes wrap, so a view may cross 180°.
type view struct {
	w, h        int
	west, north float64
	sx, sy      float64
}

// worldView is the whole earth in w×h, centred on longitude lon.
func worldView(w, h int, lon float64) view {
	return view{w: w, h: h, west: lon - 180, north: 90, sx: float64(w) / 360, sy: float64(h) / 180}
}

// spanView is the window of lonSpan × latSpan degrees around c in w×h,
// moved north or south as far as needed to stay between the poles.
func spanView(w, h int, c geo.LatLon, lonSpan, latSpan float64) view {
	latSpan = math.Min(latSpan, 180)
	north := math.Min(90, math.Max(-90+latSpan, c.Lat+latSpan/2))
	return view{w: w, h: h, west: c.Lon - lonSpan/2, north: north, sx: float64(w) / lonSpan, sy: float64(h) / latSpan}
}

// Fitting two stations: the extent between them gets fitMargin of itself
// on each side, but no more than fitMaxMargin degrees (about 670 km), so
// that distant stations still fill the map; the view's shorter side spans
// at least fitMinSpan degrees of latitude (about 330 km), so that
// neighbours are not magnified past the outline's detail.
const (
	fitMargin    = 0.25
	fitMaxMargin = 6.0
	fitMinSpan   = 3.0
)

// withMargin is an extent of e degrees with the fit's margin on both sides.
func withMargin(e float64) float64 { return e + 2*math.Min(fitMargin*e, fitMaxMargin) }

// fitView is the smallest view of w×h that shows a and b with a margin,
// joined the short way round. Longitude degrees are scaled by the cosine
// of the middle latitude, so the region keeps its shape. ok is false
// when the stations are too far apart for anything but the whole earth.
func fitView(w, h int, a, b geo.LatLon) (v view, ok bool) {
	lon0 := a.Lon
	lon1 := lon0 + wrapDeg(b.Lon-a.Lon)
	lon0, lon1 = math.Min(lon0, lon1), math.Max(lon0, lon1)
	lat0, lat1 := math.Min(a.Lat, b.Lat), math.Max(a.Lat, b.Lat)
	mid := geo.LatLon{Lat: (lat0 + lat1) / 2, Lon: (lon0 + lon1) / 2}
	k := math.Max(0.2, math.Cos(geo.Radians(mid.Lat))) // length of a degree of longitude, in degrees of latitude
	spanX := withMargin((lon1 - lon0) * k)
	spanY := withMargin(lat1 - lat0)
	ppd := math.Min(math.Min(float64(w)/spanX, float64(h)/spanY), float64(min(w, h))/fitMinSpan) // pixels per degree of latitude
	lonSpan, latSpan := float64(w)/(ppd*k), float64(h)/ppd
	if lonSpan >= 360 || latSpan >= 180 {
		return view{}, false
	}
	return spanView(w, h, mid, lonSpan, latSpan), true
}

// fitDistance is the azimuthal radius, in radians, for a station d
// radians away: a third more (the station at 3/4 of the radius), but no
// more than fitMaxMargin degrees beyond it.
func fitDistance(d float64) float64 {
	return math.Max(geo.Radians(fitMinSpan/2), math.Min(math.Pi, d+math.Min(d/3, geo.Radians(fitMaxMargin))))
}

// lonSpan is the longitude range the view shows, in degrees.
func (v view) lonSpan() float64 { return float64(v.w) / v.sx }

// mid is the longitude in the middle of the view.
func (v view) mid() float64 { return v.west + v.lonSpan()/2 }

// rel is a longitude relative to the view's middle, -180…180.
func (v view) rel(lon float64) float64 { return wrapDeg(lon - v.mid()) }

// xy is the pixel of a position; longitudes are taken within 180° of
// the middle of the view.
func (v view) xy(ll geo.LatLon) pt { return v.xyRel(v.rel(ll.Lon), ll.Lat) }

// xyRel is the pixel of the position rel degrees east of the middle.
func (v view) xyRel(rel, lat float64) pt {
	return pt{float32((rel + v.lonSpan()/2) * v.sx), float32((v.north - lat) * v.sy)}
}

// lon and lat are the position at the centre of pixel column x and row y.
func (v view) lon(x int) float64 { return v.west + (float64(x)+0.5)/v.sx }
func (v view) lat(y int) float64 { return v.north - (float64(y)+0.5)/v.sy }

// gridStep is the graticule spacing for the view: the coarsest of 30°,
// 10°, 5°, 2° and 1° that draws at least three parallels.
func (v view) gridStep() float64 {
	span := float64(v.h) / v.sy
	for _, s := range []float64{30, 10, 5, 2} {
		if span/s >= 3 {
			return s
		}
	}
	return 1
}

// wrapDeg brings an angle into -180…180 degrees.
func wrapDeg(d float64) float64 { return d - 360*math.Floor((d+180)/360) }
