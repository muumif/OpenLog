package geo

import (
	"math"
	"testing"
	"time"
)

func TestLocator(t *testing.T) {
	lat, lon, err := LocatorToLatLon("JO65hp")
	if err != nil {
		t.Fatal(err)
	}
	if got := LatLonToLocator(lat, lon); got != "JO65hp" {
		t.Errorf("round trip = %s", got)
	}
	if ValidLocator("ZZ00") || !ValidLocator("FN31") {
		t.Error("ValidLocator")
	}
}

func TestQRB(t *testing.T) {
	km, az, err := QRB("FN31pr", "JO65hp") // W1AW area to Copenhagen
	if err != nil {
		t.Fatal(err)
	}
	if km < 5950 || km > 6100 {
		t.Errorf("distance %f", km)
	}
	if math.Abs(az-44) > 2 {
		t.Errorf("bearing %f", az)
	}
}

func TestSun(t *testing.T) {
	rise, set, ok := SunTimes(time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC), 51.5, 0)
	if !ok || rise.Hour() != 3 || set.Hour() != 20 {
		t.Errorf("London midsummer rise %v set %v", rise, set)
	}
}

func TestSubsolarPoint(t *testing.T) {
	// Expected values from the Astronomical Almanac's low-precision
	// formulas (right ascension minus sidereal time for the longitude).
	tests := []struct {
		name     string
		t        time.Time
		lat, lon float64
	}{
		{"June solstice 1200Z", time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC), 23.44, 0.46},
		{"December solstice 1800Z", time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC), -23.44, -90.45},
		{"March equinox", time.Date(2026, 3, 20, 14, 46, 0, 0, time.UTC), 0, -39.64},
		{"November 1200Z", time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), -15.15, -4.11},
	}
	for _, tt := range tests {
		p := SubsolarPoint(tt.t)
		if math.Abs(p.Lat-tt.lat) > 0.02 || math.Abs(p.Lon-tt.lon) > 0.05 {
			t.Errorf("%s: subsolar point %+v, want %.2f %.2f", tt.name, p, tt.lat, tt.lon)
		}
	}
	if p := SubsolarPoint(time.Date(2026, 6, 21, 0, 0, 0, 0, time.UTC)); p.Lon < 179 && p.Lon > -179 {
		t.Errorf("0000Z: sun over %f, want the date line", p.Lon)
	}
}

func TestSunElevation(t *testing.T) {
	sun := LatLon{20, 10}
	for _, tt := range []struct {
		p    LatLon
		want float64
	}{{sun, 90}, {LatLon{-70, 10}, 0}, {LatLon{20, 40}, 61.84}, {LatLon{-20, -170}, -90}} {
		if got := SunElevation(sun, tt.p); math.Abs(got-tt.want) > 0.01 {
			t.Errorf("elevation at %+v: %f, want %f", tt.p, got, tt.want)
		}
	}
}

func TestTerminator(t *testing.T) {
	now := time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)
	sun := SubsolarPoint(now)
	for _, elev := range []float64{0, -6, -12} {
		pts := Terminator(now, elev)
		if len(pts) != terminatorPoints || pts[0] != pts[len(pts)-1] {
			t.Fatalf("%v°: %d points, first %v last %v", elev, len(pts), pts[0], pts[len(pts)-1])
		}
		for _, p := range pts {
			if e := SunElevation(sun, p); math.Abs(e-elev) > 1e-6 {
				t.Fatalf("%v°: point %+v has the sun at %f", elev, p, e)
			}
		}
	}
	// June solstice at 1200Z: the sunset line reaches 66.6°S below the
	// sun and crosses the equator 90° east of it.
	pts := Terminator(now, 0)
	minLat := 90.0
	for _, p := range pts {
		minLat = math.Min(minLat, p.Lat)
	}
	if math.Abs(minLat+66.56) > 0.15 {
		t.Errorf("southernmost point %f", minLat)
	}
	if p := pts[(terminatorPoints-1)/4]; math.Abs(p.Lon-sun.Lon-90) > 0.5 || math.Abs(p.Lat) > 0.5 {
		t.Errorf("point east of the sun %+v", p)
	}
}

func TestShadowDepression(t *testing.T) {
	if d := ShadowDepression(0); d != 0 {
		t.Errorf("ground: %f", d)
	}
	// A layer at 300 km stays lit until the sun is about 17.2° down.
	if d := ShadowDepression(300); math.Abs(d-17.2) > 0.1 {
		t.Errorf("300 km: %f", d)
	}
}
