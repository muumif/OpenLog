package worldmap

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/geo"
)

var (
	dayC   = color.RGBA{0, 200, 0, 255}
	grayC  = color.RGBA{100, 100, 100, 255}
	nightC = color.RGBA{0, 0, 90, 255}
)

func solid(c color.RGBA, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, c)
	return img
}

// solidMap draws the earth in three plain colours.
func solidMap() *Map {
	return &Map{earth: func(v view) *Layers {
		return &Layers{solid(dayC, v.w, v.h), solid(grayC, v.w, v.h), solid(nightC, v.w, v.h)}
	}}
}

// columnMap draws a day earth whose pixels hold their longitude
// (0 = 180°W) in R/G, one value per degree.
func columnMap() *Map {
	return &Map{earth: func(v view) *Layers {
		img := image.NewRGBA(image.Rect(0, 0, v.w, v.h))
		for y := range v.h {
			for x := range v.w {
				c := int(math.Floor(wrapDeg(v.lon(x)) + 180))
				img.SetRGBA(x, y, color.RGBA{uint8(c & 0xff), uint8(c >> 8), 0, 255})
			}
		}
		return &Layers{img, img, img}
	}}
}

func column(c color.RGBA) int { return int(c.R) | int(c.G)<<8 }

// near allows for antialiasing where outlines meet.
func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return x-y < 4 || y-x < 4 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}

func at(img *image.RGBA, p pt) color.RGBA { return img.RGBAAt(int(p.X), int(p.Y)) }

// solstice: the sun is over 23.4°N 0°E; sunset at the equator is at 90°E
// and nautical dusk (-12°) at about 102°E.
var solstice = time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)

func TestMercatorGrayLine(t *testing.T) {
	const w, h = 720, 360
	pos := func(lat, lon float64) pt { return mercatorXY(geo.LatLon{Lat: lat, Lon: lon}, w, h) }
	tests := []struct {
		name     string
		opt      Options
		lat, lon float64
		want     color.RGBA
	}{
		{"sun", Options{GrayLine: true}, 23, 0, dayC},
		{"afternoon", Options{GrayLine: true}, 0, 80, dayC},
		{"dusk", Options{GrayLine: true}, 0, 96, grayC},
		{"night", Options{GrayLine: true}, 0, 150, nightC},
		{"polar night", Options{GrayLine: true}, -80, 0, nightC},
		{"midnight sun", Options{GrayLine: true}, 80, 179, dayC},
		{"civil dusk ends sooner", Options{GrayLine: true, Twilight: Civil}, 0, 99, nightC},
		{"D/F layer starts later", Options{GrayLine: true, DFLayer: true}, 0, 93, dayC},
		{"gray line off", Options{}, 0, 150, dayC},
		{"terminator only", Options{GrayLine: true, TerminatorOnly: true}, 0, 150, dayC},
	}
	for _, tt := range tests {
		img := solidMap().Render(image.Pt(w, h), solstice, tt.opt)
		if got := at(img, pos(tt.lat, tt.lon)); got != tt.want {
			t.Errorf("%s: %.0f %.0f is %v, want %v", tt.name, tt.lat, tt.lon, got, tt.want)
		}
	}

	// Day/night line only: the sun and a yellow line at sunset.
	img := solidMap().Render(image.Pt(w, h), solstice, Options{GrayLine: true, TerminatorOnly: true})
	if got := at(img, pos(23.4, 0)); got != sunColor {
		t.Errorf("sun pixel %v", got)
	}
	line := false
	for y := h/2 - 2; y <= h/2+2; y++ {
		c := img.RGBAAt(int(pos(0, 90).X), y)
		line = line || c.R > 200 && c.G > 200
	}
	if !line {
		t.Error("no terminator line at the equator at 90°E")
	}
}

func TestCenterAndZoom(t *testing.T) {
	m := columnMap()
	// Centred on 25°E: the middle column shows 25°E (205), the left edge 155°W.
	img := m.Render(image.Pt(360, 180), solstice, Options{Center: geo.LatLon{Lat: 59, Lon: 25}})
	if got := column(img.RGBAAt(180, 90)); got != 205 {
		t.Errorf("middle column shows %d, want 205", got)
	}
	if got := column(img.RGBAAt(0, 90)); got != 25 {
		t.Errorf("left edge shows %d, want 25 (155°W)", got)
	}
	// Zoom 2 magnifies the middle: the edge then shows 25°E - 90°.
	img = m.Render(image.Pt(360, 180), solstice, Options{Center: geo.LatLon{Lon: 25}, Zoom: 2})
	if got := column(img.RGBAAt(0, 90)); got < 112 || got > 118 {
		t.Errorf("zoomed left edge shows %d, want about 115", got)
	}
	if ClampZoom(5) != MaxZoom || ClampZoom(0.5) != MinZoom {
		t.Error("ClampZoom")
	}
}

func TestAzimuthal(t *testing.T) {
	centre := geo.LatLon{Lat: 59, Lon: 25}
	img := columnMap().Render(image.Pt(400, 180), solstice, Options{Projection: Azimuthal, Center: centre})
	if b := img.Bounds(); b.Dx() != 180 || b.Dy() != 180 {
		t.Fatalf("azimuthal map is %v, want a 180×180 square", b)
	}
	tests := []struct {
		name string
		x, y int
		ok   func(int) bool
	}{
		{"centre 25°E", 90, 90, func(c int) bool { return c >= 204 && c <= 207 }},
		{"east is east", 120, 90, func(c int) bool { return c > 210 }},
		{"10° north: 69°N 25°E", 90, 85, func(c int) bool { return c >= 204 && c <= 209 }},
		{"40° north: over the pole, 155°W", 90, 70, func(c int) bool { return c >= 10 && c <= 40 }},
	}
	for _, tt := range tests {
		if c := column(img.RGBAAt(tt.x, tt.y)); !tt.ok(c) {
			t.Errorf("%s: column %d", tt.name, c)
		}
	}
	if a := img.RGBAAt(0, 0).A; a != 0 {
		t.Errorf("corner alpha %d, want transparent", a)
	}
}

func TestMarkers(t *testing.T) {
	home, partner := geo.LatLon{Lat: 59, Lon: 25}, geo.LatLon{Lat: 42, Lon: -71}
	spots := []Spot{{LatLon: geo.LatLon{Lat: 40, Lon: -100}}, {LatLon: geo.LatLon{Lat: -30, Lon: 140}, Second: true}}
	o := Options{Spots: spots, Home: &home, Partner: &partner, Center: home}
	img := solidMap().Render(image.Pt(720, 360), solstice, o)
	shifted := func(ll geo.LatLon) pt { // the map is centred on 25°E
		p := mercatorXY(ll, 720, 360)
		p.X = float32((int(p.X) - 50 + 720) % 720)
		return p
	}
	for _, tt := range []struct {
		name string
		ll   geo.LatLon
		want color.RGBA
	}{{"radio 1 spotter", spots[0].LatLon, radio1Color}, {"radio 2 spotter", spots[1].LatLon, radio2Color},
		{"home", home, homeColor}, {"partner", partner, partnerColor}} {
		if got := at(img, shifted(tt.ll)); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	o.Projection = Azimuthal
	img = solidMap().Render(image.Pt(300, 300), solstice, o)
	if got := at(img, azimuthalXY(partner, home, 300, math.Pi)); got != partnerColor {
		t.Errorf("azimuthal partner %v", got)
	}
	if got := img.RGBAAt(150, 150); got != homeColor {
		t.Errorf("azimuthal home at the centre %v", got)
	}
}

// TestEarth checks the Natural Earth outline: land, sea, a lake.
func TestEarth(t *testing.T) {
	m := New()
	start := time.Now()
	img := m.Render(image.Pt(1440, 720), solstice, Options{})
	full := time.Since(start)
	pos := func(lat, lon float64) pt { return mercatorXY(geo.LatLon{Lat: lat, Lon: lon}, 1440, 720) }
	for _, tt := range []struct {
		name     string
		lat, lon float64
		want     color.RGBA
	}{
		{"Germany", 51, 10, landColor}, {"Sahara", 23, 10, landColor}, {"Antarctica", -85, 0, landColor},
		{"South Atlantic", -35, -20, oceanColor}, {"Pacific", -10, -140, oceanColor},
		{"Caspian Sea", 42, 50.5, oceanColor}, {"Lake Superior", 47.7, -87.5, oceanColor},
	} {
		if got := at(img, pos(tt.lat, tt.lon)); !near(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	// A render with only markers changed re-uses the base picture: much
	// faster than drawing the earth. It is compared, not timed, and the
	// best of three counts, so a busy machine (a CI runner) does not fail
	// it on one slow run.
	best := time.Duration(math.MaxInt64)
	for i := range 3 {
		home := geo.LatLon{Lat: 59, Lon: 25 + float64(i)}
		start = time.Now()
		m.Render(image.Pt(1440, 720), solstice, Options{Home: &home})
		best = min(best, time.Since(start))
	}
	if best > full/2 {
		t.Errorf("marker redraw took at best %v, the first render %v", best, full)
	}
}

// TestFitView checks that fitted views hold both stations with a margin,
// cross 180° the short way, keep a minimum size and give up when the
// stations need more than the whole earth.
func TestFitView(t *testing.T) {
	const w, h = 800, 400
	inside := func(v view, ll geo.LatLon) bool {
		p := v.xy(ll)
		return p.X > w*0.05 && p.X < w*0.95 && p.Y > h*0.05 && p.Y < h*0.95
	}
	tests := []struct {
		name    string
		a, b    geo.LatLon
		maxSpan float64 // the most degrees of latitude the view may span
	}{
		{"Tallinn–Helsinki", geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: 60.2, Lon: 24.9}, fitMinSpan + 0.01},
		{"Tallinn–Rome", geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: 41.9, Lon: 12.5}, 30},
		{"Tokyo–Los Angeles over the Pacific", geo.LatLon{Lat: 35.7, Lon: 139.7}, geo.LatLon{Lat: 34.1, Lon: -118.2}, 90},
		{"Tallinn–Argentina, margin capped", geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: -34.8, Lon: -65.9}, 94.2 + 2*fitMaxMargin + 0.01},
	}
	for _, tt := range tests {
		v, ok := fitView(w, h, tt.a, tt.b)
		if !ok {
			t.Errorf("%s: no view", tt.name)
			continue
		}
		if !inside(v, tt.a) || !inside(v, tt.b) {
			t.Errorf("%s: %v and %v not well inside %+v", tt.name, v.xy(tt.a), v.xy(tt.b), v)
		}
		if span := float64(h) / v.sy; span > tt.maxSpan || span < fitMinSpan-0.01 {
			t.Errorf("%s: view spans %.1f° of latitude", tt.name, span)
		}
	}
	if v, _ := fitView(w, h, tests[2].a, tests[2].b); v.lonSpan() > 180 || v.rel(180) < -v.lonSpan()/2 || v.rel(180) > v.lonSpan()/2 {
		t.Errorf("Pacific view %+v does not cross 180°", v)
	}
	if _, ok := fitView(w, h, geo.LatLon{Lat: 86, Lon: 25}, geo.LatLon{Lat: -86, Lon: -160}); ok {
		t.Error("stations near opposite poles got a fitted view")
	}
}

// TestFitRender checks that a fitted map marks both stations where the
// view puts them, draws the earth at that scale, and that an azimuthal
// fit puts the partner at three quarters of the radius.
func TestFitRender(t *testing.T) {
	home, partner := geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: 60.2, Lon: 24.9}
	o := Options{Home: &home, Partner: &partner, Center: home, Fit: true, Zoom: 3}
	m := New()
	img := m.Render(image.Pt(800, 400), solstice, o)
	v, _ := fitView(800, 400, home, partner)
	if got := at(img, v.xy(home)); got != homeColor {
		t.Errorf("home %v", got)
	}
	if got := at(img, v.xy(partner)); got != partnerColor {
		t.Errorf("partner %v", got)
	}
	for _, tt := range []struct {
		name string
		ll   geo.LatLon
		want color.RGBA
	}{{"inland Estonia", geo.LatLon{Lat: 58.8, Lon: 25.6}, landColor}, {"Gulf of Finland", geo.LatLon{Lat: 59.8, Lon: 25.6}, oceanColor}} {
		if got := at(img, v.xy(tt.ll)); !near(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	// Without Fit, the whole earth: Helsinki and Tallinn a few pixels apart.
	o.Fit, o.Zoom = false, 1
	img = m.Render(image.Pt(800, 400), solstice, o)
	if got := at(img, worldView(800, 400, home.Lon).xy(partner)); got != partnerColor {
		t.Errorf("unfitted partner %v", got)
	}

	// Azimuthal: Tallinn–Rome, the partner at 75 % of the radius.
	rome := geo.LatLon{Lat: 41.9, Lon: 12.5}
	o = Options{Projection: Azimuthal, Home: &home, Partner: &rome, Center: home, Fit: true}
	img = solidMap().Render(image.Pt(300, 300), solstice, o)
	maxDist := fitDistance(geo.DistanceKm(home.Lat, home.Lon, rome.Lat, rome.Lon) / earthKm)
	p := azimuthalXY(rome, home, 300, maxDist)
	if r := math.Hypot(float64(p.X)-150, float64(p.Y)-150); r < 110 || r > 115 {
		t.Errorf("partner %.0f px from the centre, want about 112 (75 %% of 150)", r)
	}
	if got := at(img, p); got != partnerColor {
		t.Errorf("azimuthal partner %v", got)
	}
}

// TestBetween checks the frames of a move from the whole earth to a
// fitted view: the ends are the two pictures, the middle is half way on
// a logarithmic scale, and incompatible pictures are not blended.
func TestBetween(t *testing.T) {
	m := columnMap()
	home, partner := geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: 41.9, Lon: 12.5}
	o := Options{Home: &home, Partner: &partner, Center: home}
	world := m.Draw(image.Pt(720, 360), solstice, o)
	o.Fit = true
	fitted := m.Draw(image.Pt(720, 360), solstice, o)
	if world.Same(fitted) || !world.Same(world) {
		t.Fatal("Same")
	}
	if f := world.Frame(); f.LonSpan != 360 || f.LatSpan != 180 || math.Abs(f.Mid-24.7) > 1e-9 {
		t.Errorf("world frame %+v", f)
	}

	start, ok := Between(world, fitted, 0)
	end, _ := Between(world, fitted, 1)
	if !ok {
		t.Fatal("Between refused two Mercator pictures")
	}
	for _, p := range []image.Point{{0, 0}, {360, 180}, {719, 359}, {100, 300}} {
		if a, b := start.Image.RGBAAt(p.X, p.Y), world.Image.RGBAAt(p.X, p.Y); a != b {
			t.Errorf("t=0 at %v: %v, want %v", p, a, b)
		}
		if a, b := end.Image.RGBAAt(p.X, p.Y), fitted.Image.RGBAAt(p.X, p.Y); a != b {
			t.Errorf("t=1 at %v: %v, want %v", p, a, b)
		}
	}
	mid, _ := Between(world, fitted, 0.5)
	want := math.Sqrt(360 * fitted.Frame().LonSpan)
	if got := mid.Frame().LonSpan; math.Abs(got-want) > 1e-6 {
		t.Errorf("half way spans %.2f°, want %.2f°", got, want)
	}
	// The zoom is about the point both pictures show at the same place:
	// it stays in that column, and the fitted stations stay in sight.
	va, vb := world.frame.v, fitted.frame.v
	u := wrapDeg(vb.west-va.west) / (va.lonSpan() - vb.lonSpan()) // the fixed point's share of the width
	fixedLon := wrapDeg(va.west + u*va.lonSpan())
	if c := column(mid.Image.RGBAAt(int(u*720), 180)); math.Abs(float64(c)-(fixedLon+180)) > 1.5 {
		t.Errorf("half way fixed column %d, want about %.0f", c, fixedLon+180)
	}
	for _, ll := range []geo.LatLon{home, partner} {
		if p := mid.frame.v.xy(ll); p.X < 0 || p.X >= 720 || p.Y < 0 || p.Y >= 360 {
			t.Errorf("%v at %v, out of sight half way", ll, p)
		}
	}

	o.Projection = Azimuthal
	az := m.Draw(image.Pt(300, 300), solstice, o)
	if _, ok := Between(world, az, 0.5); ok {
		t.Error("Mercator and azimuthal blended")
	}
	o.Fit = false
	azWorld := m.Draw(image.Pt(300, 300), solstice, o)
	half, ok := Between(azWorld, az, 0.5)
	if !ok || math.Abs(half.Frame().MaxDist-math.Sqrt(math.Pi*az.Frame().MaxDist)) > 1e-9 {
		t.Errorf("azimuthal half way %+v %v", half.Frame(), ok)
	}
	if a := half.Image.RGBAAt(0, 0).A; a != 0 {
		t.Errorf("azimuthal corner alpha %d", a)
	}
}

func TestLabels(t *testing.T) {
	const w, h = 720, 360
	ink := func(img *image.RGBA, p pt) bool { // label or halo pixels around p
		for dy := -6; dy <= 6; dy++ {
			for dx := -12; dx <= 12; dx++ {
				if c := img.RGBAAt(int(p.X)+dx, int(p.Y)+dy); c != dayC {
					return true
				}
			}
		}
		return false
	}
	pos := func(lat, lon float64) pt { return mercatorXY(geo.LatLon{Lat: lat, Lon: lon}, w, h) }
	var m *Map
	render := func(o Options) *image.RGBA { return m.Render(image.Pt(w, h), solstice, o) }

	m = solidMap()
	img := render(Options{Labels: []Label{{"K", geo.LatLon{Lat: 40, Lon: -100}}}})
	if !ink(img, pos(40, -100)) {
		t.Error("label K not drawn")
	}
	if ink(img, pos(-30, 130)) {
		t.Error("ink where there is no label")
	}

	// A second label on the first one is left out; one at the edge too.
	m = solidMap()
	img = render(Options{Labels: []Label{
		{"VK", geo.LatLon{Lat: -30, Lon: 130}},
		{"VK9X", geo.LatLon{Lat: -30, Lon: 131}},
		{"KH1", geo.LatLon{Lat: 0, Lon: 180}},
	}})
	clear := render(Options{Labels: []Label{{"VK", geo.LatLon{Lat: -30, Lon: 130}}}})
	if string(img.Pix) != string(clear.Pix) {
		t.Error("overlapping or cut-off labels were drawn")
	}

	// Changing the labels redraws the cached base picture.
	if img := render(Options{}); ink(img, pos(-30, 130)) {
		t.Error("label kept after the labels were removed")
	}

	// Azimuthal: labels beyond a zoomed map's edge are left out.
	m = solidMap()
	home := geo.LatLon{Lat: 50, Lon: 10}
	img = render(Options{Projection: Azimuthal, Center: home, Zoom: 3, Labels: []Label{{"VK", geo.LatLon{Lat: -30, Lon: 130}}}})
	empty := render(Options{Projection: Azimuthal, Center: home, Zoom: 3})
	if string(img.Pix) != string(empty.Pix) {
		t.Error("label beyond the azimuthal edge drawn")
	}
}

// TestBetweenLeavesOutLabels checks that a move between labelled
// pictures blends the maps without their labels and draws the markers
// at their own size, not magnified.
func TestBetweenLeavesOutLabels(t *testing.T) {
	const w, h = 800, 400
	m := solidMap()
	home, partner := geo.LatLon{Lat: 59.4, Lon: 24.7}, geo.LatLon{Lat: 58.4, Lon: 26.7}
	labels := []Label{{"ES", geo.LatLon{Lat: 58.7, Lon: 25.5}}, {"VK", geo.LatLon{Lat: -30, Lon: 130}}}
	o := Options{Home: &home, Center: home, Labels: labels}
	a := m.Draw(image.Pt(w, h), solstice, o)
	o.Partner, o.Fit = &partner, true
	b := m.Draw(image.Pt(w, h), solstice, o)
	mid, ok := Between(a, b, 0.5)
	if !ok {
		t.Fatal("no move")
	}
	xy := mid.frame.xy(w)
	d := float32((w+h)/250+3)*0.8 + 1 // the markers' radius
	for y := range h {
		for x := range w {
			c := mid.Image.RGBAAt(x, y)
			if c == dayC {
				continue
			}
			p := pt{float32(x) + 0.5, float32(y) + 0.5}
			hp, pp := xy(home), xy(partner)
			if math.Hypot(float64(p.X-hp.X), float64(p.Y-hp.Y)) > float64(d)+1 && math.Hypot(float64(p.X-pp.X), float64(p.Y-pp.Y)) > float64(d)+1 {
				t.Fatalf("pixel %d,%d is %v: a label or a magnified marker", x, y, c)
			}
		}
	}
	if got := at(mid.Image, xy(partner)); got != partnerColor {
		t.Errorf("partner marker during the move: %v at %v", got, xy(partner))
	}
}
