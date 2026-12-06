package band

import "strings"

// Segment is a mode sub-band of the band plan, in kHz.
type Segment struct {
	Mode     string // CW, RTTY (digital modes), SSB or FM
	LowerKHz float64
	UpperKHz float64
}

// PlanBand is the plan of one band: its mode segments and the
// frequencies to go to for each mode.
type PlanBand struct {
	Name     string
	Segments []Segment
	Default  map[string]float64 // by mode: CW, SSB, RTTY, FM
}

// Plan is a band plan: which mode is used where, and where to start
// on a band.
type Plan struct {
	Bands []PlanBand
}

// DefaultPlan is OpenLog's band plan, after the IARU band plans: CW at
// the bottom of each band, digital modes (logged as RTTY) above it,
// phone above those, FM at the top of the VHF/UHF bands. Where the
// regions differ it follows the usual contest practice (40 m phone from
// 7050, 10 m phone from 28225). The defaults are the customary calling
// areas: 25 kHz into the CW segment, the lower phone segment's busy part
// (3700, 14200, 21250 …) and the RTTY contest areas (3585, 14080 …).
var DefaultPlan = &Plan{Bands: []PlanBand{
	{"2190", []Segment{{"CW", 135.7, 137.8}}, modes(136, 0, 0, 0)},
	{"630", []Segment{{"CW", 472, 479}}, modes(474, 0, 0, 0)},
	{"560", []Segment{{"CW", 501, 504}}, modes(502, 0, 0, 0)},
	{"160", []Segment{{"CW", 1800, 1838}, {"RTTY", 1838, 1843}, {"SSB", 1843, 2000}}, modes(1825, 1850, 1840, 0)},
	{"80", []Segment{{"CW", 3500, 3570}, {"RTTY", 3570, 3600}, {"SSB", 3600, 4000}}, modes(3525, 3700, 3585, 0)},
	{"60", []Segment{{"CW", 5351.5, 5354}, {"SSB", 5354, 5366.5}}, modes(5352, 5360, 0, 0)},
	{"40", []Segment{{"CW", 7000, 7040}, {"RTTY", 7040, 7050}, {"SSB", 7050, 7300}}, modes(7025, 7100, 7045, 0)},
	{"30", []Segment{{"CW", 10100, 10130}, {"RTTY", 10130, 10150}}, modes(10115, 0, 10140, 0)},
	{"20", []Segment{{"CW", 14000, 14070}, {"RTTY", 14070, 14099}, {"SSB", 14101, 14350}}, modes(14025, 14200, 14080, 0)},
	{"17", []Segment{{"CW", 18068, 18095}, {"RTTY", 18095, 18111}, {"SSB", 18111, 18168}}, modes(18080, 18130, 18100, 0)},
	{"15", []Segment{{"CW", 21000, 21070}, {"RTTY", 21070, 21150}, {"SSB", 21151, 21450}}, modes(21025, 21250, 21080, 0)},
	{"12", []Segment{{"CW", 24890, 24915}, {"RTTY", 24915, 24931}, {"SSB", 24931, 24990}}, modes(24900, 24950, 24920, 0)},
	{"10", []Segment{{"CW", 28000, 28070}, {"RTTY", 28070, 28190}, {"SSB", 28225, 29510}, {"FM", 29510, 29700}}, modes(28025, 28400, 28080, 29600)},
	{"6", []Segment{{"CW", 50000, 50100}, {"SSB", 50100, 50500}, {"FM", 51000, 54000}}, modes(50090, 50150, 0, 51510)},
	{"4", []Segment{{"CW", 70000, 70100}, {"SSB", 70100, 70250}, {"FM", 70250, 71000}}, modes(70050, 70200, 0, 70450)},
	{"2", []Segment{{"CW", 144000, 144150}, {"SSB", 144150, 144400}, {"FM", 144500, 148000}}, modes(144050, 144300, 0, 145500)},
	{"222", []Segment{{"CW", 222000, 222100}, {"SSB", 222100, 222250}, {"FM", 223000, 225000}}, modes(222050, 222100, 0, 223500)},
	{"70", []Segment{{"CW", 432000, 432100}, {"SSB", 432100, 432400}, {"FM", 433000, 450000}}, modes(432050, 432200, 0, 433500)},
	{"23", []Segment{{"CW", 1296000, 1296150}, {"SSB", 1296150, 1296800}, {"FM", 1297000, 1300000}}, modes(1296050, 1296200, 0, 1297500)},
	{"13", []Segment{{"CW", 2320000, 2320150}, {"SSB", 2320150, 2320800}}, modes(2320050, 2320200, 0, 0)},
	{"9", []Segment{{"CW", 3400000, 3400100}, {"SSB", 3400100, 3400800}}, modes(3400050, 3400200, 0, 0)},
	{"6CM", []Segment{{"CW", 5760000, 5760100}, {"SSB", 5760100, 5760800}}, modes(5760050, 5760200, 0, 0)},
	{"3CM", []Segment{{"CW", 10368000, 10368100}, {"SSB", 10368100, 10368800}}, modes(10368050, 10368200, 0, 0)},
	{"24G", []Segment{{"CW", 24048000, 24048100}, {"SSB", 24048100, 24048800}}, modes(24048050, 24048200, 0, 0)},
}}

// modes is a band's default frequencies; 0 leaves a mode out.
func modes(cw, ssb, rtty, fm float64) map[string]float64 {
	m := map[string]float64{}
	for mode, f := range map[string]float64{"CW": cw, "SSB": ssb, "RTTY": rtty, "FM": fm} {
		if f > 0 {
			m[mode] = f
		}
	}
	return m
}

// ModeAt returns the mode for a frequency. When segments overlap the
// narrowest one wins.
func (p *Plan) ModeAt(khz float64) (string, bool) {
	best := ""
	width := 0.0
	for _, b := range p.Bands {
		for _, s := range b.Segments {
			if khz >= s.LowerKHz && khz < s.UpperKHz {
				if w := s.UpperKHz - s.LowerKHz; best == "" || w < width {
					best, width = s.Mode, w
				}
			}
		}
	}
	return best, best != ""
}

// planMode is the band plan mode a logged mode is found under: phone
// modes under SSB, FM under FM, digital modes under RTTY.
func planMode(mode string) string {
	switch m := strings.ToUpper(strings.TrimSpace(mode)); {
	case m == "":
		return "CW"
	case m == "FM":
		return "FM"
	}
	switch ModeFamily(mode) {
	case "CW":
		return "CW"
	case "PH":
		return "SSB"
	}
	return "RTTY"
}

// DefaultKHz is the frequency to start on a band in a mode: the plan's
// default for the mode, else its CW default, else 25 kHz above the
// band's lower edge. ok is false for an unknown band.
func (p *Plan) DefaultKHz(bandName, mode string) (khz float64, ok bool) {
	b, ok := ByName(bandName)
	if !ok {
		return 0, false
	}
	for _, pb := range p.Bands {
		if pb.Name != b.Name {
			continue
		}
		if f, ok := pb.Default[planMode(mode)]; ok {
			return f, true
		}
		if f, ok := pb.Default["CW"]; ok {
			return f, true
		}
	}
	return b.LowerKHz + 25, true
}
