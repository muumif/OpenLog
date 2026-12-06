// Package geo provides Maidenhead locator conversion, great-circle distance
// (QRB) and bearing, and sunrise/sunset calculation.
package geo

import (
	"errors"
	"math"
	"strings"
	"time"
)

const earthRadiusKm = 6371.0

// ErrInvalidLocator is returned for malformed Maidenhead locators.
var ErrInvalidLocator = errors.New("invalid locator")

// ValidLocator reports whether s is a 4, 6 or 8 character Maidenhead locator.
func ValidLocator(s string) bool {
	_, _, err := LocatorToLatLon(s)
	return err == nil
}

// LocatorToLatLon returns the centre of the locator square.
func LocatorToLatLon(loc string) (lat, lon float64, err error) {
	loc = strings.ToUpper(strings.TrimSpace(loc))
	if len(loc) != 4 && len(loc) != 6 && len(loc) != 8 && len(loc) != 2 {
		return 0, 0, ErrInvalidLocator
	}
	if loc[0] < 'A' || loc[0] > 'R' || loc[1] < 'A' || loc[1] > 'R' {
		return 0, 0, ErrInvalidLocator
	}
	lon = float64(loc[0]-'A')*20 - 180
	lat = float64(loc[1]-'A')*10 - 90
	lonStep, latStep := 20.0, 10.0
	if len(loc) >= 4 {
		if loc[2] < '0' || loc[2] > '9' || loc[3] < '0' || loc[3] > '9' {
			return 0, 0, ErrInvalidLocator
		}
		lon += float64(loc[2]-'0') * 2
		lat += float64(loc[3] - '0')
		lonStep, latStep = 2, 1
	}
	if len(loc) >= 6 {
		if loc[4] < 'A' || loc[4] > 'X' || loc[5] < 'A' || loc[5] > 'X' {
			return 0, 0, ErrInvalidLocator
		}
		lon += float64(loc[4]-'A') * 2.0 / 24
		lat += float64(loc[5]-'A') * 1.0 / 24
		lonStep, latStep = 2.0/24, 1.0/24
	}
	if len(loc) == 8 {
		if loc[6] < '0' || loc[6] > '9' || loc[7] < '0' || loc[7] > '9' {
			return 0, 0, ErrInvalidLocator
		}
		lon += float64(loc[6]-'0') * 2.0 / 240
		lat += float64(loc[7]-'0') * 1.0 / 240
		lonStep, latStep = 2.0/240, 1.0/240
	}
	return lat + latStep/2, lon + lonStep/2, nil
}

// LatLonToLocator returns the 6-character locator for a position.
func LatLonToLocator(lat, lon float64) string {
	lon += 180
	lat += 90
	b := []byte{
		byte('A' + int(lon/20)),
		byte('A' + int(lat/10)),
		byte('0' + int(math.Mod(lon, 20)/2)),
		byte('0' + int(math.Mod(lat, 10))),
		byte('a' + int(math.Mod(lon, 2)*12)),
		byte('a' + int(math.Mod(lat, 1)*24)),
	}
	return string(b[:4]) + strings.ToLower(string(b[4:]))
}

// Radians converts degrees to radians.
func Radians(d float64) float64 { return d * math.Pi / 180 }

// Degrees converts radians to degrees.
func Degrees(r float64) float64 { return r * 180 / math.Pi }

// DistanceKm returns the great-circle distance between two points.
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	dlat := Radians(lat2 - lat1)
	dlon := Radians(lon2 - lon1)
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(Radians(lat1))*math.Cos(Radians(lat2))*math.Sin(dlon/2)*math.Sin(dlon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(a)))
}

// Bearing returns the initial great-circle bearing from point 1 to point 2 (0-360).
func Bearing(lat1, lon1, lat2, lon2 float64) float64 {
	y := math.Sin(Radians(lon2-lon1)) * math.Cos(Radians(lat2))
	x := math.Cos(Radians(lat1))*math.Sin(Radians(lat2)) - math.Sin(Radians(lat1))*math.Cos(Radians(lat2))*math.Cos(Radians(lon2-lon1))
	return math.Mod(Degrees(math.Atan2(y, x))+360, 360)
}

// QRB returns distance (km) and bearing between two locators.
func QRB(from, to string) (km, az float64, err error) {
	lat1, lon1, err := LocatorToLatLon(from)
	if err != nil {
		return 0, 0, err
	}
	lat2, lon2, err := LocatorToLatLon(to)
	if err != nil {
		return 0, 0, err
	}
	return DistanceKm(lat1, lon1, lat2, lon2), Bearing(lat1, lon1, lat2, lon2), nil
}

// SunTimes returns UTC sunrise and sunset for a date and location (NOAA
// algorithm, longitude east positive). ok is false during polar day or night.
func SunTimes(day time.Time, lat, lon float64) (rise, set time.Time, ok bool) {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	decl, eqTime := solarAt(day.Add(time.Duration((12 - lon/15) * float64(time.Hour)))) // at local noon
	cosH := (math.Cos(Radians(90.833)) / (math.Cos(Radians(lat)) * math.Cos(decl))) - math.Tan(Radians(lat))*math.Tan(decl)
	if cosH < -1 || cosH > 1 {
		return time.Time{}, time.Time{}, false
	}
	ha := Degrees(math.Acos(cosH))
	riseMin := 720 - 4*(lon+ha) - eqTime
	setMin := 720 - 4*(lon-ha) - eqTime
	return day.Add(time.Duration(riseMin * float64(time.Minute))), day.Add(time.Duration(setMin * float64(time.Minute))), true
}
