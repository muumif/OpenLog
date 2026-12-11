package app

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// ruleQSO is one QSO with the points and new multipliers the sponsor's
// rules give it.
type ruleQSO struct {
	call, band, mode, rcvd, recinfo string
	points                          float64
	mults                           string // sorted, space separated
}

// TestDefinitionRules checks hand-worked QSOs against the sponsors'
// rules.
func TestDefinitionRules(t *testing.T) {
	d := loadTestData(t)
	tests := []struct {
		id    string
		st    scoring.Station
		qsos  []ruleQSO
		score float64 // 0: not checked
	}{
		{"iaru-hf", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"K1ABC/4", "20", "CW", "08", "", 1, "8"}, // own ITU zone (5.1.1)
			{"DA0HQ", "20", "CW", "DARC", "", 1, "DARC"},
			{"VE3EJ", "20", "CW", "04", "", 3, "4"},
			{"DL1ABC", "20", "CW", "28", "", 5, "28"},
			{"DL1ABC", "20", "SSB", "28", "", 5, ""}, // other mode: a QSO, zone already worked on the band
		}, 15 * 4}, // 15 points x zones 8, 4, 28 and DARC
		{"iaru-hf", scoring.Station{Call: "ES9A", Exchange: "ERAU"}, []ruleQSO{ // an HQ station
			{"OH2BH", "20", "CW", "29", "", 1, "29"}, // its own zone still counts 1 (5.1.1, 7.2)
			{"DL1ABC", "20", "CW", "28", "", 3, "28"},
			{"OH2HQ", "20", "CW", "SRAL", "", 1, "SRAL"},
			{"W1AW", "20", "CW", "08", "", 5, "8"},
		}, 10 * 4},
		{"euhf", scoring.Station{Call: "ES5TV"}, []ruleQSO{
			{"DL1ABC", "20", "CW", "82", "", 1, "82"},
			{"W1AW", "20", "CW", "75", "", 0, ""}, // Europe only
			{"SM5ABC", "40", "CW", "82", "", 1, "82"},
		}, 0},
		{"sac", scoring.Station{Call: "SM7IUN"}, []ruleQSO{
			{"DL1ABC", "20", "CW", "1", "", 2, "DL"},
			{"W1AW", "20", "CW", "2", "", 3, "K"},
			{"OH2BH", "20", "CW", "3", "", 0, ""}, // Scandinavia - Scandinavia
			{"RA3AA", "20", "CW", "4", "", 0, ""}, // 2026: not eligible
		}, 0},
		{"sac", scoring.Station{Call: "ES5TV"}, []ruleQSO{
			{"SM5ABC", "20", "CW", "1", "", 1, "SM5"},
			{"OH0X", "80", "CW", "2", "", 1, "OH0"},
			{"W1AW", "20", "CW", "3", "", 0, ""},
		}, 0},
		{"sac", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"SM5ABC", "80", "CW", "1", "", 3, "SM5"},
			{"SM5ABC", "20", "CW", "2", "", 1, "SM5"},
		}, 0},
		{"wae", scoring.Station{Call: "SM7IUN"}, []ruleQSO{
			{"W1AW", "80", "CW", "1", "", 1, "K1"}, // call areas of big countries
			{"JA1ABC", "80", "CW", "2", "", 1, "JA1"},
			{"DL1ABC", "80", "CW", "3", "", 0, ""}, // Europe - Europe
		}, 2 * (2 * 4)}, // 2 QSOs x 2 multipliers weighted x4 on 80 m
		{"wae-rtty", scoring.Station{Call: "SM7IUN"}, []ruleQSO{
			{"DL1ABC", "40", "RTTY", "1", "", 1, "DL"},
			{"W1AW", "40", "RTTY", "2", "", 1, "K1"},
		}, 2 * (2 * 3)},
		{"iota", scoring.Station{Call: "GM3ABC", Exchange: "EU-005"}, []ruleQSO{
			{"SM7IUN", "20", "CW", "1", "", 5, ""},
			{"EI2ABC", "20", "CW", "2", "EU-115", 15, "EU-115"},
			{"GM4XYZ", "20", "CW", "3", "EU-005", 5, "EU-005"},
		}, 0},
		{"iota", scoring.Station{Call: "SM7IUN"}, []ruleQSO{
			{"W1AW", "20", "CW", "1", "", 2, ""},
			{"EI2ABC", "20", "CW", "2", "EU-115", 15, "EU-115"},
		}, 0},
		{"nrau-baltic-cw", scoring.Station{Call: "ES5TV"}, []ruleQSO{
			{"SM5ABC", "80", "CW", "1", "SL", 2, "SL"},
			{"W1AW", "80", "CW", "2", "TL", 0, ""},
			{"SM5ABC", "40", "CW", "3", "SL", 2, "SL"}, // per band
		}, 4 * 2},
		{"nrau-baltic-ssb", scoring.Station{Call: "ES5TV"}, []ruleQSO{
			{"SM5ABC", "80", "SSB", "1", "SL", 2, "SL"},
			{"OH2BH", "80", "SSB", "2", "PS", 2, "PS"},
		}, 4 * 2},
		{"yota", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"DL1ABC", "20", "CW", "8", "", 13, "8"},
			{"K6XX", "20", "CW", "30", "", 1, "30"},
			{"DL2ABC", "20", "SSB", "30", "", 2, ""},
			{"DL3ABC", "20", "CW", "00", "", 0, ""}, // 00 is no age: no points, no multiplier
		}, 0},
		{"okom", scoring.Station{Call: "SM7IUN"}, []ruleQSO{
			{"OK1ABC", "20", "CW", "APA", "", 10, "APA OK"},
			{"DL1ABC", "20", "CW", "5", "", 3, "DL"},
			{"SM5ABC", "20", "CW", "6", "", 1, "SM"},
			{"W1AW/MM", "20", "CW", "7", "", 5, ""},
		}, 0},
		{"okom", scoring.Station{Call: "OK1ABC", Exchange: "APA"}, []ruleQSO{
			{"OM3XYZ", "20", "CW", "BBA", "", 3, "BBA OM"}, // OK - OM counts as another country
			{"OK2XYZ", "20", "CW", "CKR", "", 2, "CKR OK"},
		}, 0},
		{"wag", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"DL1ABC", "20", "CW", "P05", "", 3, "P"},
			{"DL2ABC", "20", "CW", "NM", "", 3, ""},
			{"SM5ABC", "20", "CW", "1", "", 0, ""},
		}, 0},
		{"9adx", scoring.Station{Call: "9A1A", Exchange: "ZG"}, []ruleQSO{
			{"9A2AA", "20", "CW", "ST", "", 1, "9A ST"}, // 9A - 9A
			{"DL1ABC", "80", "CW", "28", "", 4, "28 DL"},
			{"DL1ABC", "20", "CW", "28", "", 2, "28 DL"},
			{"W1AW", "40", "CW", "08", "", 8, "8 K"},
			{"W1AW", "20", "SSB", "08", "", 6, "8 K"},
			{"9A2AA", "20", "SSB", "ST", "", 1, "9A ST"}, // multipliers per band and mode
		}, 0},
		{"9adx", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"9A1A", "160", "CW", "ZG", "", 10, "9A ZG"},
			{"9A1A", "20", "CW", "ZG", "", 6, "9A ZG"},
			{"W1AW", "40", "CW", "08", "", 6, "8 K"}, // other continent
			{"W1AW", "20", "CW", "08", "", 3, "8 K"},
			{"DL2ABC", "40", "CW", "28", "", 2, "28 DL"}, // own continent, own country
			{"OH2BH", "20", "CW", "18", "", 1, "18 OH"},
		}, 28 * 12},
		{"stew-perry", scoring.Station{Call: "SM7IUN", Grid: "JO65", Power: "QRP"}, []ruleQSO{
			{"OH2BH", "160", "CW", "KP20", "", 2, ""}, // about 760 km
		}, 2 * 3},
		{"arrl-10", scoring.Station{Call: "W1AW", Exchange: "CT"}, []ruleQSO{
			{"K1ABC", "10", "CW", "MA", "", 4, "MA"},
			{"DL1ABC", "10", "CW", "5", "", 4, "DL"},
			{"DL1ABC", "10", "SSB", "6", "", 2, "DL"}, // once per mode
			{"K2XYZ/MM", "10", "CW", "2", "", 4, "2"}, // ITU region
			{"XE1ABC", "10", "CW", "JAL", "", 4, "JAL"},
		}, 18 * 5},
		{"arrl-160", scoring.Station{Call: "W1AW", Exchange: "CT"}, []ruleQSO{
			{"K1ABC", "160", "CW", "EMA", "", 2, "EMA"},
			{"DL1ABC", "160", "CW", "", "", 5, "DL"},
			{"KH6ABC", "160", "CW", "PAC", "", 2, "PAC"},
		}, 9 * 3},
		{"arrl-160", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"W1AW", "160", "CW", "CT", "", 5, "CT"},
			{"OH2BH", "160", "CW", "", "", 0, ""}, // DX - DX
		}, 0},
		{"arrl-rtty-ru", scoring.Station{Call: "W1AW", Exchange: "CT"}, []ruleQSO{
			{"K6XX", "40", "RTTY", "CA", "", 1, "CA"},
			{"DL1ABC", "40", "RTTY", "1", "", 1, "DL"},
			{"DL1ABC", "20", "RTTY", "2", "", 1, ""}, // multipliers once per contest
		}, 3 * 2},
		{"arrl-fd", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"K1ABC", "20", "CW", "3A", "EMA", 2, ""},
			{"K1ABC", "20", "FT8", "3A", "EMA", 2, ""}, // digital counts as DIG
			{"K1ABC", "20", "SSB", "3A", "EMA", 1, ""},
		}, 5},
		{"aadx", scoring.Station{Call: "JA1ABC", Exchange: "55"}, []ruleQSO{
			{"JA2XYZ", "20", "CW", "40", "", 0, ""}, // own country
			{"BV1ABC", "20", "CW", "30", "", 1, "BV"},
			{"BV1ABC", "80", "CW", "30", "", 2, "BV"},
			{"DL1ABC", "20", "CW", "45", "", 3, "DL"},
			{"DL1ABC", "160", "CW", "45", "", 9, "DL"},
		}, 15 * 4},
		{"aadx", scoring.Station{Call: "DL1ABC", Exchange: "45"}, []ruleQSO{
			{"JA1ABC", "20", "CW", "55", "", 1, "JA1"},
			{"W1AW", "20", "CW", "60", "", 0, ""}, // non-Asian stations work Asia
		}, 0},
		{"jidx", scoring.Station{Call: "JA1ABC", Exchange: "10"}, []ruleQSO{
			{"DL1ABC", "20", "CW", "14", "", 1, "14 DL"},
			{"DL1ABC", "80", "CW", "14", "", 2, "14 DL"},
			{"JA2XYZ", "20", "CW", "20", "", 0, ""},
			{"W1AW", "160", "CW", "05", "", 4, "5 K"},
		}, 0},
		{"jidx", scoring.Station{Call: "DL1ABC", Exchange: "14"}, []ruleQSO{
			{"JA1ABC", "20", "CW", "10", "", 1, "10"},
			{"JA1ABC", "40", "CW", "10", "", 1, "10"},
			{"JA2XYZ", "20", "CW", "1", "", 1, "01"}, // prefecture 1 is 01
			{"W1AW", "20", "CW", "05", "", 0, ""},
		}, 3 * 3},
		{"ubadx", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"ON4ABC", "20", "CW", "1", "ACC", 10, "ACC ON4"},
			{"F5ABC", "20", "CW", "2", "", 3, "F"},
			{"W1AW", "20", "CW", "3", "", 1, ""}, // EU countries only
			{"UA3ABC", "20", "CW", "4", "", 0, ""},
		}, 14 * 3},
		{"ubadx", scoring.Station{Call: "ON4XYZ"}, []ruleQSO{
			{"ON4ABC", "20", "CW", "1", "ACC", 1, "ACC ON"},
			{"F5ABC", "20", "CW", "2", "", 2, "F"},
			{"W1AW", "20", "CW", "3", "", 3, "K"},
		}, 6 * 4},
		{"pacc", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"PA3ABC", "20", "CW", "NH", "", 1, "NH"},
			{"PA3ABC", "20", "SSB", "NH", "", 1, "NH"}, // per band and mode
			{"F5ABC", "20", "CW", "1", "", 0, ""},
		}, 2 * 2},
		{"pacc", scoring.Station{Call: "PA3ABC", Exchange: "NH"}, []ruleQSO{
			{"W1AW", "20", "CW", "1", "", 1, "K1"}, // call areas
			{"K6XX", "20", "CW", "2", "", 1, "K6"},
			{"DL1ABC", "20", "CW", "3", "", 1, "DL"},
			{"PA3XYZ", "20", "CW", "ZH", "", 1, "PA"},
		}, 4 * 4},
		{"hadx", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"HA5ABC", "20", "CW", "BP", "", 10, "BP"},
			{"F5ABC", "20", "CW", "1", "", 2, "F"},
			{"W1AW", "20", "CW", "2", "", 5, "K"},
			{"W1AW/MM", "40", "CW", "3", "", 2, ""},
		}, 19 * 3},
		{"helvetia", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"HB9ABC", "20", "CW", "ZH", "", 10, "HB ZH"},
			{"F5ABC", "20", "CW", "1", "", 1, "F"},
			{"W1AW", "20", "CW", "2", "", 3, "K"},
		}, 14 * 4},
		{"yodx", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"YO3ABC", "20", "CW", "BU", "", 8, "BU YO"},
			{"DL2ABC", "20", "CW", "1", "", 1, "DL"},
			{"F5ABC", "20", "CW", "2", "", 2, "F"},
			{"W1AW", "20", "CW", "3", "", 4, "K"},
		}, 15 * 5},
		{"yodx", scoring.Station{Call: "YO3ABC", Exchange: "BU"}, []ruleQSO{
			{"YO2XYZ", "20", "CW", "TM", "", 0, "YO"},
			{"DL1ABC", "20", "CW", "1", "", 4, "DL"},
			{"W1AW", "20", "CW", "2", "", 8, "K"},
		}, 12 * 3},
		{"aridx", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"I2ABC", "20", "CW", "MI", "", 10, "MI"},
			{"IS0ABC", "20", "CW", "CA", "", 10, "CA"},
			{"DL2ABC", "20", "CW", "1", "", 0, "DL"},
			{"F5ABC", "20", "CW", "2", "", 1, "F"},
			{"W1AW", "20", "CW", "3", "", 3, "K"},
			{"I2ABC", "20", "SSB", "MI", "", 10, ""}, // multipliers once per band
		}, 34 * 5},
		{"ea-majestad", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"EA3ABC", "20", "CW", "B", "", 3, "B EA"},
			{"EA8ABC", "20", "CW", "TF", "", 3, "EA8 TF"},
			{"EF0F", "20", "CW", "SMR", "", 3, "SMR"},
			{"F5ABC", "20", "CW", "1", "", 1, "F"},
		}, 10 * 6},
		{"ea-majestad", scoring.Station{Call: "EA3ABC", Exchange: "B"}, []ruleQSO{
			{"EA4XYZ", "20", "CW", "M", "", 2, "EA M"},
			{"DL1ABC", "20", "CW", "1", "", 1, "DL"},
		}, 3 * 3},
		{"baltic", scoring.Station{Call: "ES5TV"}, []ruleQSO{
			{"DL1ABC", "80", "CW", "1", "", 1, ""},
			{"W1AW", "80", "CW", "2", "", 2, ""},
			{"UA3ABC", "80", "CW", "3", "", 0, ""},
			{"YL2ABC", "80", "CW", "4", "", 1, ""},
		}, 4},
		{"baltic", scoring.Station{Call: "DL1ABC"}, []ruleQSO{
			{"ES5TV", "80", "CW", "1", "", 10, ""},
			{"F5ABC", "80", "CW", "2", "", 1, ""},
		}, 11},
		{"baltic", scoring.Station{Call: "W1AW"}, []ruleQSO{
			{"LY2ABC", "80", "CW", "1", "", 20, ""},
		}, 20},
	}
	start := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	for _, tt := range tests {
		def := d.Contests.Find(tt.id)
		if def == nil {
			t.Fatalf("%s missing", tt.id)
		}
		var qs []*qso.QSO
		for i, r := range tt.qsos {
			qs = append(qs, &qso.QSO{ID: i + 1, Nr: i + 1, Call: r.call, Band: r.band, Mode: r.mode,
				Rcvd: r.rcvd, RecInfo: r.recinfo, Time: start.Add(time.Duration(i) * time.Minute)})
		}
		got, err := scoreCopy(d, def, tt.st, qs)
		if err != nil {
			t.Fatal(err)
		}
		for i, r := range tt.qsos {
			c := got.qsos[i].Calc
			if c.Points != r.points || newMults(c) != r.mults || c.Dupe || c.Invalid {
				t.Errorf("%s as %s, %s %s %s %s: points %v mults [%s] dupe %v invalid %v (%s); want %v [%s]",
					tt.id, tt.st.Call, r.call, r.band, r.mode, r.rcvd, c.Points, newMults(c), c.Dupe, c.Invalid, c.Reason, r.points, r.mults)
			}
		}
		if tt.score != 0 && got.sum.Score != tt.score {
			t.Errorf("%s as %s: score %v, want %v", tt.id, tt.st.Call, got.sum.Score, tt.score)
		}
	}
}

// TestNineADXNightBonus checks the 9A DX Contest's 2 extra points for
// QSOs from 23:00 Saturday to 04:59 Sunday UTC.
func TestNineADXNightBonus(t *testing.T) {
	d := loadTestData(t)
	def := d.Contests.Find("9adx")
	if def == nil {
		t.Fatal("9adx missing")
	}
	for _, tt := range []struct {
		at     time.Time
		points float64
	}{
		{time.Date(2026, 12, 19, 22, 59, 0, 0, time.UTC), 6},
		{time.Date(2026, 12, 19, 23, 0, 0, 0, time.UTC), 8},
		{time.Date(2026, 12, 20, 4, 59, 0, 0, time.UTC), 8},
		{time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC), 6},
	} {
		q := &qso.QSO{ID: 1, Nr: 1, Call: "9A1A", Band: "20", Mode: "CW", Rcvd: "ZG", Time: tt.at}
		got, err := scoreCopy(d, def, scoring.Station{Call: "DL1ABC"}, []*qso.QSO{q})
		if err != nil {
			t.Fatal(err)
		}
		if p := got.qsos[0].Calc.Points; p != tt.points {
			t.Errorf("%s: %v points, want %v", tt.at.Format("Mon 15:04"), p, tt.points)
		}
	}
}

// TestESOpenPeriods logs ES Open QSOs through a session: one-hour periods
// from 05:00 UTC, a station once per period on each band and mode, the
// call areas once per band and mode, never your own.
func TestESOpenPeriods(t *testing.T) {
	d := loadTestData(t)
	s, err := NewLog(d, filepath.Join(t.TempDir(), "open.opl"), "es-open", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := func(h, m int) time.Time { return time.Date(2026, 4, 18, h, m, 0, 0, time.UTC) }
	for i, c := range []struct {
		call, mode string
		khz        float64
		at         time.Time
		period     int
		points     float64
		mults      string
		dupe       bool
	}{
		{"ES1ABC", "CW", 3540, at(5, 0), 1, 2, "ES1", false},
		{"ES5ABC", "CW", 3540, at(5, 1), 1, 2, "", false}, // own call area
		{"ES1ABC", "SSB", 3700, at(5, 2), 1, 1, "ES1", false},
		{"ES1ABC", "CW", 7020, at(5, 3), 1, 2, "ES1", false},
		{"OH2BH", "CW", 3540, at(5, 4), 1, 2, "", false},
		{"ES1ABC", "CW", 3540, at(5, 30), 1, 0, "", true}, // same period
		{"ES1ABC", "CW", 3540, at(6, 0), 2, 2, "", false}, // next period
	} {
		q, err := s.Log(Entry{Call: c.call, Rcvd: "1", Mode: c.mode, FreqKHz: c.khz, Time: c.at})
		if err != nil {
			t.Fatalf("QSO %d: %v", i+1, err)
		}
		if q.Period != c.period || q.Calc.Points != c.points || newMults(q.Calc) != c.mults || q.Calc.Dupe != c.dupe || q.Calc.Invalid {
			t.Errorf("QSO %d %s %s %s: period %d points %v mults [%s] dupe %v invalid %v (%s); want period %d points %v [%s] dupe %v",
				i+1, c.call, c.mode, c.at.Format("15:04"), q.Period, q.Calc.Points, newMults(q.Calc), q.Calc.Dupe, q.Calc.Invalid, q.Calc.Reason,
				c.period, c.points, c.mults, c.dupe)
		}
	}
	if score := s.Summary().Score; score != 11*3 {
		t.Errorf("score %v, want %v", score, 11*3)
	}
}

// TestDefinitionFormats checks the format expressions applied when a QSO
// is logged: IOTA references get their dash, ages lose leading zeros.
func TestDefinitionFormats(t *testing.T) {
	d := loadTestData(t)
	for _, tt := range []struct {
		id, rcvd, recinfo, wantRcvd, wantRecInfo string
	}{
		{"iota", "1", "eu115", "1", "EU-115"},
		{"yota", "08", "", "8", ""},
	} {
		s, err := NewLog(d, t.TempDir()+"/f.opl", tt.id, scoring.Station{Call: "SM7IUN"})
		if err != nil {
			t.Fatal(err)
		}
		q, err := s.Log(Entry{Call: "DL1ABC", Rcvd: tt.rcvd, RecInfo: tt.recinfo, Mode: "CW", FreqKHz: 14025})
		s.Close()
		if err != nil {
			t.Fatalf("%s: %v", tt.id, err)
		}
		if q.Rcvd != tt.wantRcvd || q.RecInfo != tt.wantRecInfo {
			t.Errorf("%s: logged %q %q, want %q %q", tt.id, q.Rcvd, q.RecInfo, tt.wantRcvd, tt.wantRecInfo)
		}
	}
}

type scored struct {
	qsos []*qso.QSO
	sum  scoring.Summary
}

// scoreCopy scores copies of qsos with def.
func scoreCopy(data *Data, def *contest.Definition, st scoring.Station, qsos []*qso.QSO) (scored, error) {
	rules, err := scoring.Compile(def)
	if err != nil {
		return scored{}, err
	}
	e := scoring.NewEngine(rules, data.CountryFile(def), st)
	cp := make([]*qso.QSO, len(qsos))
	for i, q := range qsos {
		c := *q
		c.Calc = qso.Calc{}
		cp[i] = &c
	}
	e.EvaluateAll(cp)
	return scored{qsos: cp, sum: e.Summary()}, nil
}

// newMults lists the multiplier values a QSO set, in sorted order.
func newMults(c qso.Calc) string {
	var v []string
	for i, m := range c.Mults {
		if c.IsNewMult(i + 1) {
			v = append(v, m)
		}
	}
	sort.Strings(v)
	return strings.Join(v, " ")
}

// TestBandChanges follows YOTA's 10-minute rule for run stations: the
// wait counts from the first QSO on the new band, changes per hour are
// counted, S&P is free, and another station's QSOs in a multi-op log do
// not count.
func TestBandChanges(t *testing.T) {
	d := loadTestData(t)
	s, err := NewLog(d, filepath.Join(t.TempDir(), "yota.opl"), "yota", scoring.Station{Call: "ES5TV", Exchange: "17"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := func(m, sec int) time.Time { return time.Date(2026, 12, 28, 10, m, sec, 0, time.UTC) }
	log := func(call string, khz float64, when time.Time) {
		t.Helper()
		if _, err := s.Log(Entry{Call: call, Rcvd: "17", Mode: "CW", FreqKHz: khz, Time: when}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.BandChanges(at(0, 0), false); ok {
		t.Error("S&P: the rule is for run stations")
	}
	if b, ok := s.BandChanges(at(0, 0), true); !ok || b.Band != "" || b.Warning("40") != "" {
		t.Errorf("before the first QSO: %+v %v", b, ok)
	}
	log("OH2BH", 14025, at(0, 0))
	log("DL1ABC", 14026, at(4, 0))
	b, _ := s.BandChanges(at(5, 0), true)
	if b.Band != "20" || b.Wait() != 5*time.Minute || b.Changes != 0 {
		t.Errorf("on 20 m: %+v, wait %v", b, b.Wait())
	}
	if w := b.Warning("40"); w != "10-minute rule: stay on 20 m 5:00 more" {
		t.Errorf("warning %q", w)
	}
	if b.Warning("20") != "" {
		t.Error("warning for the same band")
	}
	log("SP9XYZ", 7025, at(12, 30)) // a band change after 12:30: allowed
	b, _ = s.BandChanges(at(13, 0), true)
	if b.Band != "40" || !b.Since.Equal(at(12, 30)) || b.Wait() != 9*time.Minute+30*time.Second || b.Changes != 1 {
		t.Errorf("on 40 m: %+v, wait %v", b, b.Wait())
	}
	if b, _ := s.BandChanges(at(22, 30), true); b.Wait() != 0 || b.Warning("20") != "" {
		t.Errorf("after 10 minutes: wait %v, warning %q", b.Wait(), b.Warning("20"))
	}

	// Another station of a multi-op log: its QSOs are not this station's.
	s.StationID = "STN2"
	if b, _ := s.BandChanges(at(13, 0), true); b.Band != "" {
		t.Errorf("STN2 sees the other station's band %q", b.Band)
	}
	s.StationID = ""
}

// TestContestClock finds the contest period from a weekday start (CQ
// WPX), set dates (YOTA), several sessions a week (CWT), periods (ES
// Open) and a local-time start (Käsivõti), and counts operating time
// against the single-op limit with breaks of an hour or more off.
func TestContestClock(t *testing.T) {
	d := loadTestData(t)
	open := func(id string, st scoring.Station) *Session {
		t.Helper()
		s, err := NewLog(d, filepath.Join(t.TempDir(), id+".opl"), id, st)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, time.UTC) }

	wpx := open("cqwpx", scoring.Station{Call: "ES5TV"})
	if c, ok := wpx.Clock(at(27, 22, 0)); !ok || !c.Start.Equal(at(28, 0, 0)) || c.Started() || !c.End.Equal(at(30, 0, 0)) {
		t.Errorf("WPX the evening before: %+v %v", c, ok)
	}
	if _, ok := wpx.Clock(at(25, 12, 0)); ok {
		t.Error("WPX on Wednesday: no contest near")
	}
	for _, q := range []struct {
		call string
		h, m int
	}{{"OH2BH", 0, 5}, {"DL1ABC", 0, 30}, {"K1XM", 3, 0}} {
		if _, err := wpx.Log(Entry{Call: q.call, Rcvd: "1", Mode: "CW", FreqKHz: 14025, Time: at(28, q.h, q.m)}); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := wpx.Clock(at(28, 3, 30))
	if c.MaxOperating != 36*time.Hour || c.Operated != time.Hour || c.Off != 150*time.Minute {
		t.Errorf("WPX at 03:30: max %v, operated %v, off %v", c.MaxOperating, c.Operated, c.Off)
	}
	if c, _ := wpx.Clock(at(30, 1, 0)); !c.Over() {
		t.Error("WPX on Monday: not over")
	}

	if c, _ := open("cq160", scoring.Station{Call: "ES5TV", Category: "MULTI-OP"}).Clock(at(27, 23, 0)); c.MaxOperating != 40*time.Hour || !c.Start.Equal(at(27, 22, 0)) {
		t.Errorf("CQ 160 multi-op: %+v", c)
	}
	if c, _ := open("cqww", scoring.Station{Call: "ES5TV"}).Clock(at(28, 1, 0)); c.MaxOperating != 0 {
		t.Errorf("CQ WW has no operating limit: %v", c.MaxOperating)
	}

	yota := open("yota", scoring.Station{Call: "ES5TV", Exchange: "17"})
	dec := func(h int) time.Time { return time.Date(2026, 12, 28, h, 0, 0, 0, time.UTC) }
	if c, ok := yota.Clock(dec(9)); !ok || !c.Start.Equal(dec(10)) || c.Started() {
		t.Errorf("YOTA before the round: %+v %v", c, ok)
	}
	if c, _ := yota.Clock(dec(12)); !c.Started() || !c.End.Equal(dec(22)) {
		t.Errorf("YOTA during the round: %+v", c)
	}

	if c, _ := open("cwt", scoring.Station{Call: "ES5TV"}).Clock(time.Date(2026, 12, 2, 19, 30, 0, 0, time.UTC)); c.Start.Hour() != 19 || c.End.Sub(c.Start) != time.Hour {
		t.Errorf("CWT Wednesday 19:30: %+v", c)
	}

	if c, ok := open("es-open", scoring.Station{Call: "ES5TV"}).Clock(time.Date(2026, 4, 18, 6, 0, 0, 0, time.UTC)); !ok || c.Start.Hour() != 5 || c.End.Hour() != 9 {
		t.Errorf("ES Open from its periods: %+v %v", c, ok)
	}

	kv := open("es-kasivoti", scoring.Station{Call: "ES5TV"})
	if _, ok := kv.Clock(at(28, 7, 0)); ok {
		t.Error("Käsivõti before the first QSO: a local start is not known")
	}
	if _, err := kv.Log(Entry{Call: "ES2MU", Rcvd: "15", RecInfo: "30", RecInfo2: "1", Mode: "CW", FreqKHz: 3540, Time: at(28, 7, 31)}); err != nil {
		t.Fatal(err)
	}
	if c, ok := kv.Clock(at(28, 7, 40)); !ok || !c.Start.Equal(at(28, 7, 30)) || c.End.Sub(c.Start) != 45*time.Minute {
		t.Errorf("Käsivõti from its first QSO: %+v %v", c, ok)
	}

	if open("general", scoring.Station{Call: "ES5TV"}).HasClock() {
		t.Error("a general log has no contest clock")
	}
}
