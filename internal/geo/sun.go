package geo

import (
	"math"
	"time"
)

// LatLon is a position in degrees, longitude east positive.
type LatLon struct{ Lat, Lon float64 }

// solarAt returns the sun's apparent declination (radians) and the
// equation of time (minutes) at t, by the algorithm of NOAA's Solar
// Calculator (Meeus, Astronomical Algorithms ch. 25): good to about
// 0.01° and a few seconds between 1900 and 2100.
func solarAt(t time.Time) (decl, eqTimeMin float64) {
	jd := float64(t.UnixNano())/86400e9 + 2440587.5
	T := (jd - 2451545) / 36525 // Julian centuries since J2000.0
	l0 := Radians(math.Mod(280.46646+T*(36000.76983+T*0.0003032), 360))
	m := Radians(357.52911 + T*(35999.05029-0.0001537*T))
	ecc := 0.016708634 - T*(0.000042037+0.0000001267*T)
	center := math.Sin(m)*(1.914602-T*(0.004817+0.000014*T)) + math.Sin(2*m)*(0.019993-0.000101*T) + math.Sin(3*m)*0.000289
	omega := Radians(125.04 - 1934.136*T)
	apparent := l0 + Radians(center-0.00569-0.00478*math.Sin(omega))
	obliquity := Radians(23 + (26+(21.448-T*(46.815+T*(0.00059-T*0.001813)))/60)/60 + 0.00256*math.Cos(omega))
	decl = math.Asin(math.Sin(obliquity) * math.Sin(apparent))
	y := math.Pow(math.Tan(obliquity/2), 2)
	eqTimeMin = 4 * Degrees(y*math.Sin(2*l0)-2*ecc*math.Sin(m)+4*ecc*y*math.Sin(m)*math.Cos(2*l0)-
		0.5*y*y*math.Sin(4*l0)-1.25*ecc*ecc*math.Sin(2*m))
	return decl, eqTimeMin
}

// SubsolarPoint returns where the sun is overhead at t: its declination,
// and the longitude where it is true solar noon.
func SubsolarPoint(t time.Time) LatLon {
	t = t.UTC()
	decl, eqTime := solarAt(t)
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	lon := -15 * (t.Sub(midnight).Hours() - 12 + eqTime/60)
	return LatLon{Degrees(decl), lon - 360*math.Floor((lon+180)/360)}
}

// SunElevation returns the sun's elevation in degrees at p when it stands
// overhead at sub (no refraction).
func SunElevation(sub, p LatLon) float64 {
	return 90 - centralAngle(sub, p)
}

// centralAngle is the great-circle angle between a and b in degrees.
func centralAngle(a, b LatLon) float64 {
	return Degrees(2 * math.Asin(math.Min(1, math.Sqrt(haversine(a, b)))))
}

func haversine(a, b LatLon) float64 {
	sdLat, sdLon := math.Sin(Radians(b.Lat-a.Lat)/2), math.Sin(Radians(b.Lon-a.Lon)/2)
	return sdLat*sdLat + math.Cos(Radians(a.Lat))*math.Cos(Radians(b.Lat))*sdLon*sdLon
}

// terminatorPoints is how many points Terminator returns, one per half
// degree of bearing, plus the closing point.
const terminatorPoints = 721

// Terminator returns the line on which the sun stands elevation degrees
// above the horizon at t (0 for sunrise/sunset, negative for twilight):
// the small circle 90° − elevation around the subsolar point, in order of
// bearing from it, the first point repeated at the end.
func Terminator(t time.Time, elevation float64) []LatLon {
	sun := SubsolarPoint(t)
	dist := 90 - elevation
	pts := make([]LatLon, terminatorPoints)
	for i := range terminatorPoints - 1 {
		pts[i] = destination(sun, float64(i)*360/float64(terminatorPoints-1), dist)
	}
	pts[terminatorPoints-1] = pts[0]
	return pts
}

// destination is the point dist degrees from p along the great circle
// leaving it at bearing (degrees clockwise from north).
func destination(p LatLon, bearing, dist float64) LatLon {
	sinLat, cosLat := math.Sincos(Radians(p.Lat))
	sinD, cosD := math.Sincos(Radians(dist))
	sinB, cosB := math.Sincos(Radians(bearing))
	lat := math.Asin(sinLat*cosD + cosLat*sinD*cosB)
	lon := p.Lon + Degrees(math.Atan2(sinB*sinD*cosLat, cosD-sinLat*math.Sin(lat)))
	return LatLon{Degrees(lat), lon - 360*math.Floor((lon+180)/360)}
}

// ShadowDepression returns how far, in degrees, the sun is below the
// horizon when a layer heightKm above the ground passes into the earth's
// shadow (the layer stays sunlit until then).
func ShadowDepression(heightKm float64) float64 {
	return Degrees(math.Acos(earthRadiusKm / (earthRadiusKm + heightKm)))
}
