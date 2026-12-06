// Package solar reads solar-terrestrial data for HF and VHF propagation:
// solar flux, sunspots, A and K indices, X-ray flux, solar wind and the
// calculated band conditions, from N0NBH's XML feed at hamqsl.com. Report
// holds one reading and View turns it into the lines a window shows, each
// with a level (good, fair, poor) for its colour; Feed fetches readings,
// at most once an hour, and keeps the last one on disk.
package solar

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Report is one reading of the feed. Values are as the feed gives them
// (trimmed); "No Report", "NoRpt" and empty mean not reported.
type Report struct {
	Source       string
	Updated      time.Time // when the source updated the data, UTC
	SolarFlux    string    // 10.7 cm flux, sfu
	Sunspots     string
	AIndex       string
	KIndex       string
	XRay         string // GOES flux class, e.g. B6.7
	HeliumLine   string // 304 Å flux
	ProtonFlux   string
	ElectronFlux string
	Aurora       string // activity, 0…10
	AuroraLat    string // degrees
	SolarWind    string // km/s
	Bz           string // interplanetary magnetic field, nT
	GeomagField  string // e.g. QUIET, VR QUIET, UNSETTLD, STORM
	SignalNoise  string // e.g. S0-S1
	MUF          string // MHz
	FoF2         string // MHz
	Bands        []BandCondition
	VHF          []Phenomenon
}

// BandCondition is the calculated HF condition of a group of bands by
// day or night: Good, Fair or Poor.
type BandCondition struct {
	Bands     string // e.g. 80m-40m
	Time      string // day or night
	Condition string
}

// Phenomenon is a calculated VHF condition: aurora or sporadic E in a
// region, "Band Closed" when there is none.
type Phenomenon struct {
	Name     string // vhf-aurora, E-Skip
	Location string // northern_hemi, europe, north_america, europe_6m, europe_4m
	Status   string
}

// feed is the XML document. The feed spells electron flux "electonflux".
type feed struct {
	Data struct {
		Source        string `xml:"source"`
		Updated       string `xml:"updated"`
		SolarFlux     string `xml:"solarflux"`
		AIndex        string `xml:"aindex"`
		KIndex        string `xml:"kindex"`
		XRay          string `xml:"xray"`
		Sunspots      string `xml:"sunspots"`
		HeliumLine    string `xml:"heliumline"`
		ProtonFlux    string `xml:"protonflux"`
		ElectronFlux  string `xml:"electonflux"`
		ElectronFlux2 string `xml:"electronflux"`
		Aurora        string `xml:"aurora"`
		LatDegree     string `xml:"latdegree"`
		SolarWind     string `xml:"solarwind"`
		MagneticField string `xml:"magneticfield"`
		GeomagField   string `xml:"geomagfield"`
		SignalNoise   string `xml:"signalnoise"`
		FoF2          string `xml:"fof2"`
		MUF           string `xml:"muf"`
		Bands         []struct {
			Name      string `xml:"name,attr"`
			Time      string `xml:"time,attr"`
			Condition string `xml:",chardata"`
		} `xml:"calculatedconditions>band"`
		VHF []struct {
			Name     string `xml:"name,attr"`
			Location string `xml:"location,attr"`
			Status   string `xml:",chardata"`
		} `xml:"calculatedvhfconditions>phenomenon"`
	} `xml:"solardata"`
}

// Parse reads the feed's XML.
func Parse(r io.Reader) (Report, error) {
	var f feed
	if err := xml.NewDecoder(r).Decode(&f); err != nil {
		return Report{}, fmt.Errorf("solar data: %w", err)
	}
	d := f.Data
	t := strings.TrimSpace
	rep := Report{
		Source: t(d.Source), SolarFlux: t(d.SolarFlux), Sunspots: t(d.Sunspots),
		AIndex: t(d.AIndex), KIndex: t(d.KIndex), XRay: t(d.XRay), HeliumLine: t(d.HeliumLine),
		ProtonFlux: t(d.ProtonFlux), ElectronFlux: t(cmpOr(d.ElectronFlux, d.ElectronFlux2)),
		Aurora: t(d.Aurora), AuroraLat: t(d.LatDegree), SolarWind: t(d.SolarWind), Bz: t(d.MagneticField),
		GeomagField: t(d.GeomagField), SignalNoise: t(d.SignalNoise), MUF: t(d.MUF), FoF2: t(d.FoF2),
	}
	rep.Updated = parseUpdated(d.Updated)
	if rep.Updated.IsZero() && rep.SolarFlux == "" && rep.KIndex == "" && len(d.Bands) == 0 {
		return Report{}, fmt.Errorf("solar data: no readings in the feed")
	}
	for _, b := range d.Bands {
		rep.Bands = append(rep.Bands, BandCondition{Bands: t(b.Name), Time: t(b.Time), Condition: t(b.Condition)})
	}
	for _, p := range d.VHF {
		rep.VHF = append(rep.VHF, Phenomenon{Name: t(p.Name), Location: t(p.Location), Status: t(p.Status)})
	}
	return rep, nil
}

func cmpOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// parseUpdated reads the feed's time, e.g. "05 Nov 2026 1307 GMT"; zero
// when it cannot.
func parseUpdated(s string) time.Time {
	s = strings.Join(strings.Fields(s), " ")
	for _, layout := range []string{"02 Jan 2006 1504 MST", "2 Jan 2006 1504 MST"} {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC)
		}
	}
	return time.Time{}
}

// Level rates a value for propagation, the colour it is shown in.
type Level string

// Levels: Good green, Fair amber, Poor red; None is not rated.
const (
	None Level = ""
	Good Level = "good"
	Fair Level = "fair"
	Poor Level = "poor"
)

// Line is one value of the report as shown.
type Line struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Level Level  `json:"level,omitempty"`
}

// BandLine is the HF condition of a group of bands by day and night.
type BandLine struct {
	Bands      string `json:"bands"` // e.g. 80-40m
	Day        string `json:"day"`
	DayLevel   Level  `json:"day_level,omitempty"`
	Night      string `json:"night"`
	NightLevel Level  `json:"night_level,omitempty"`
}

// View is a report as both front ends show it.
type View struct {
	Lines   []Line     `json:"lines"`
	Bands   []BandLine `json:"bands"`
	VHF     []Line     `json:"vhf"`
	Updated time.Time  `json:"updated"`
	Source  string     `json:"source"` // credit line
}

// View is the report's lines: the indices, HF conditions by band group
// and VHF conditions. Values not reported are left out. The levels follow
// NOAA's scales where there is one: K index 0–3 good, 4 fair (active), 5
// and more poor (storm); A index up to 15 good, 16–29 fair, 30 and more
// poor; X-ray class A–B good, C fair, M–X poor (M1 is an R1 radio
// blackout).
func (r Report) View() View {
	v := View{Updated: r.Updated, Source: "Data: " + cmpOr(r.Source, "N0NBH") + ", hamqsl.com"}
	add := func(label, value, unit string, level Level) {
		if !reported(value) {
			return
		}
		v.Lines = append(v.Lines, Line{Label: label, Value: value + unit, Level: level})
	}
	add("Solar flux", r.SolarFlux, "", None)
	add("Sunspots", r.Sunspots, "", None)
	add("A index", r.AIndex, "", byNumber(r.AIndex, 15, 29))
	add("K index", r.KIndex, "", byNumber(r.KIndex, 3, 4))
	add("X-ray", r.XRay, "", xrayLevel(r.XRay))
	add("304 Å", r.HeliumLine, "", None)
	add("Proton flux", r.ProtonFlux, "", None)
	add("Electron flux", r.ElectronFlux, "", None)
	add("Aurora", r.Aurora, "", None)
	add("Aurora latitude", r.AuroraLat, "°", None)
	add("Solar wind", r.SolarWind, " km/s", None)
	add("Bz", r.Bz, " nT", None)
	add("Geomagnetic field", r.GeomagField, "", geomagLevel(r.GeomagField))
	add("Signal noise", r.SignalNoise, "", None)
	add("MUF", r.MUF, " MHz", None)
	add("foF2", r.FoF2, " MHz", None)

	row := map[string]int{} // index in v.Bands
	for _, b := range r.Bands {
		i, ok := row[b.Bands]
		if !ok {
			i = len(v.Bands)
			row[b.Bands] = i
			v.Bands = append(v.Bands, BandLine{Bands: strings.Replace(b.Bands, "m-", "-", 1)})
		}
		bl := &v.Bands[i]
		switch strings.ToLower(b.Time) {
		case "day":
			bl.Day, bl.DayLevel = b.Condition, conditionLevel(b.Condition)
		case "night":
			bl.Night, bl.NightLevel = b.Condition, conditionLevel(b.Condition)
		}
	}
	for _, p := range r.VHF {
		lvl := Good
		if strings.Contains(strings.ToLower(p.Status), "closed") {
			lvl = None
		}
		v.VHF = append(v.VHF, Line{Label: phenomenonLabel(p), Value: p.Status, Level: lvl})
	}
	return v
}

// reported reports whether a value was given.
func reported(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "no report", "norpt", "n/a":
		return false
	}
	return true
}

// byNumber rates a number: up to good is Good, up to fair is Fair, more
// is Poor.
func byNumber(s string, good, fair float64) Level {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	switch {
	case err != nil:
		return None
	case n <= good:
		return Good
	case n <= fair:
		return Fair
	}
	return Poor
}

func xrayLevel(s string) Level {
	switch strings.ToUpper(strings.TrimSpace(s) + " ")[0] {
	case 'A', 'B':
		return Good
	case 'C':
		return Fair
	case 'M', 'X':
		return Poor
	}
	return None
}

func geomagLevel(s string) Level {
	s = strings.ToUpper(s)
	switch {
	case strings.Contains(s, "STORM"):
		return Poor
	case strings.Contains(s, "ACTIVE"), strings.Contains(s, "UNSETT"):
		return Fair
	case strings.Contains(s, "QUIET"):
		return Good
	}
	return None
}

func conditionLevel(s string) Level {
	switch strings.ToLower(s) {
	case "good":
		return Good
	case "fair":
		return Fair
	case "poor":
		return Poor
	}
	return None
}

// phenomenonLabel names a VHF condition: the feed's E-Skip locations
// without a band are 2 m.
func phenomenonLabel(p Phenomenon) string {
	region := map[string]string{
		"northern_hemi": "northern hemisphere", "europe": "Europe 2 m", "north_america": "North America 2 m",
		"europe_6m": "Europe 6 m", "europe_4m": "Europe 4 m",
	}[strings.ToLower(p.Location)]
	if region == "" {
		region = strings.ReplaceAll(p.Location, "_", " ")
	}
	switch strings.ToLower(p.Name) {
	case "vhf-aurora":
		return "Aurora, " + region
	case "e-skip":
		return "Sporadic E, " + region
	}
	return p.Name + ", " + region
}
