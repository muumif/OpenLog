// Package band defines amateur bands, frequency-to-band mapping and the
// built-in band plan (plan.go): the mode used at a frequency and where to
// start on a band in a mode.
package band

import (
	"strconv"
	"strings"
)

// Band is one amateur band. Name is the identifier used in contest
// definition files (BANDS=160;80;...) and stored in the log's band column.
type Band struct {
	Name     string
	LowerKHz float64
	UpperKHz float64
	Cabrillo string // Cabrillo frequency/band token for VHF and up (e.g. "50", "144", "1.2G")
	ADIF     string // ADIF BAND value
	Meters   string // display label such as "20M"
}

// All lists the bands in ascending frequency order.
var All = []Band{
	{"2190", 135.7, 137.8, "136", "2190m", "2190M"},
	{"630", 472, 479, "472", "630m", "630M"},
	{"560", 501, 504, "501", "560m", "560M"},
	{"160", 1800, 2000, "1800", "160m", "160M"},
	{"80", 3500, 4000, "3500", "80m", "80M"},
	{"60", 5060, 5450, "5000", "60m", "60M"},
	{"40", 7000, 7300, "7000", "40m", "40M"},
	{"30", 10100, 10150, "10000", "30m", "30M"},
	{"20", 14000, 14350, "14000", "20m", "20M"},
	{"17", 18068, 18168, "18000", "17m", "17M"},
	{"15", 21000, 21450, "21000", "15m", "15M"},
	{"12", 24890, 24990, "24000", "12m", "12M"},
	{"10", 28000, 29700, "28000", "10m", "10M"},
	{"6", 50000, 54000, "50", "6m", "6M"},
	{"4", 70000, 71000, "70", "4m", "4M"},
	{"2", 144000, 148000, "144", "2m", "2M"},
	{"222", 222000, 225000, "222", "1.25m", "1.25M"},
	{"70", 420000, 450000, "432", "70cm", "70CM"},
	{"902", 902000, 928000, "902", "33cm", "33CM"},
	{"23", 1240000, 1300000, "1.2G", "23cm", "23CM"},
	{"13", 2300000, 2450000, "2.3G", "13cm", "13CM"},
	{"9", 3300000, 3500000, "3.4G", "9cm", "9CM"},
	{"6CM", 5650000, 5925000, "5.7G", "6cm", "6CM"},
	{"3CM", 10000000, 10500000, "10G", "3cm", "3CM"},
	{"24G", 24000000, 24250000, "24G", "1.25cm", "1.2CM"},
}

// aliases maps alternative band spellings in contest files to canonical names.
var aliases = map[string]string{
	"160M": "160", "80M": "80", "60M": "60", "40M": "40", "30M": "30", "20M": "20",
	"17M": "17", "15M": "15", "12M": "12", "10M": "10", "6M": "6", "4M": "4", "2M": "2",
	"50": "6", "70MHZ": "4", "144": "2", "432": "70", "70CM": "70", "1296": "23", "23CM": "23",
	"2300": "13", "2320": "13", "13CM": "13", "3400": "9", "9CM": "9", "5650": "6CM", "5760": "6CM",
	"10G": "3CM", "10368": "3CM", "1.2G": "23", "2.3G": "13", "3.4G": "9", "5.7G": "6CM",
	"2190M": "2190", "630M": "630", "560M": "560", "33CM": "902", "1.25M": "222", "1.25CM": "24G",
}

// ByName returns the band with the given (possibly aliased) name.
func ByName(name string) (Band, bool) {
	n := strings.ToUpper(strings.TrimSpace(name))
	if a, ok := aliases[n]; ok {
		n = a
	}
	for _, b := range All {
		if strings.EqualFold(b.Name, n) {
			return b, true
		}
	}
	return Band{}, false
}

// FromKHz returns the band containing the frequency in kHz.
func FromKHz(khz float64) (Band, bool) {
	for _, b := range All {
		if khz >= b.LowerKHz && khz <= b.UpperKHz {
			return b, true
		}
	}
	return Band{}, false
}

// Parse parses a frequency entered by an operator. Values below 1000 are
// treated as MHz for HF/VHF shorthand ("14.025" -> 14025 kHz), otherwise kHz.
func Parse(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return 0, false
	}
	if f < 1000 && strings.Contains(s, ".") {
		f *= 1000
	}
	return f, true
}

// IsHF reports whether the band is below 30 MHz.
func (b Band) IsHF() bool { return b.UpperKHz < 30000 }

// IsWARC reports whether the band is one of the WARC bands, which are not used in contests.
func (b Band) IsWARC() bool { return b.Name == "30" || b.Name == "17" || b.Name == "12" }
