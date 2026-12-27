package scoring

import (
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/contests"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/qso"
)

const ctySample = `Sweden:                   14:  18:  EU:   61.20:   -14.57:    -1.0:  SM:
    7S,8S,SM;
United States:            05:  08:  NA:   37.53:    91.67:     5.0:  K:
    AA,K,N,W;
Canada:                   05:  09:  NA:   44.35:    78.75:     5.0:  VE:
    VA,VE,VO,VY;
Germany:                  14:  28:  EU:   51.00:   -10.00:    -1.0:  DL:
    DA,DJ,DL;
Japan:                    25:  45:  AS:   36.40:  -138.38:    -9.0:  JA:
    JA,JE;
`

const cqwwDef = `format: 1
id: cqww-test
name: CQ World Wide
bands: [160, 80, 40, 20, 15, 10]
modes: [CW, SSB]
dupes: band
exchange:
  - id: zone
    kind: cq_zone
    required: true
    check: '0?[1-9]|[1-3][0-9]|40'
points:
  - when: {dest: {country: same}}
    points: 0
  - when: {dest: {call: {match: '/[AM]M$'}}}
    points: 0
  - when: {my: {continent: NA}, dest: {continent: NA}}
    points: 2
  - when: {dest: {continent: same}}
    points: 1
  - points: 3
multipliers:
  - name: D
    kind: country
    per: band
    skip: {dest: {call: {match: '/[AM]M$'}}}
  - name: Z
    kind: cq_zone
    field: zone
    per: band
score: points * mults
`

func newCQWW(t *testing.T, call string) *Engine {
	t.Helper()
	d, err := contest.ParseYAML(strings.NewReader(cqwwDef))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	db, err := cty.Parse(strings.NewReader(ctySample))
	if err != nil {
		t.Fatal(err)
	}
	return NewEngine(r, db, Station{Call: call})
}

func mk(id int, call, bnd, mode, rcvd string) *qso.QSO {
	return &qso.QSO{ID: id, Call: call, Band: bnd, Mode: mode, Rcvd: rcvd, RST: "599",
		Time: time.Date(2026, 11, 28, 0, id, 0, 0, time.UTC)}
}

func TestCQWWScoring(t *testing.T) {
	e := newCQWW(t, "SM7IUN")
	qsos := []*qso.QSO{
		mk(1, "W1AW", "20", "CW", "5"),    // other cont: 3 pts, new DXCC K, new zone 5
		mk(2, "DL1ABC", "20", "CW", "14"), // same cont: 1 pt, new DL, new 14
		mk(3, "SM5XYZ", "20", "CW", "14"), // own country: 0 pts, new SM
		mk(4, "W1AW", "20", "CW", "5"),    // dupe
		mk(5, "W1AW", "40", "CW", "5"),    // new band: 3 pts, new K & 5 on 40
		mk(6, "K1ZZ/MM", "40", "CW", "5"), // maritime: 0 pts, no DXCC mult
		mk(7, "JA1ZZ", "20", "CW", "99"),  // invalid zone
	}
	e.EvaluateAll(qsos)
	want := []struct {
		pts         float64
		dupe, inval bool
		multKey     int
	}{
		{3, false, false, 3}, {1, false, false, 3}, {0, false, false, 1}, {0, true, false, 0},
		{3, false, false, 3}, {0, false, false, 0}, {0, false, true, 0},
	}
	for i, w := range want {
		c := qsos[i].Calc
		if c.Points != w.pts || c.Dupe != w.dupe || c.Invalid != w.inval || c.MultKey != w.multKey {
			t.Errorf("qso %d (%s): got %+v, want %+v", i+1, qsos[i].Call, c, w)
		}
	}
	s := e.Summary()
	// points 3+1+0+3+0 = 7; mults: DXCC 4 (K,DL,SM on 20; K on 40) + zones 3 (5,14 on 20; 5 on 40) = 7
	if s.Total.Points != 7 || s.Total.MultTotal() != 7 || s.Score != 49 {
		t.Errorf("summary: points %v mults %v score %v", s.Total.Points, s.Total.MultTotal(), s.Score)
	}
	if s.Total.Dupes != 1 || s.Total.Invalid != 1 {
		t.Errorf("dupes %d invalid %d", s.Total.Dupes, s.Total.Invalid)
	}
}

func TestNorthAmericanPoints(t *testing.T) {
	e := newCQWW(t, "W1AW")
	q := mk(1, "VE3XX", "20", "CW", "4")
	e.Add(q)
	if q.Calc.Points != 2 {
		t.Errorf("NA-NA should be 2 points, got %v", q.Calc.Points)
	}
}

// TestAllContestsCompile compiles every built-in contest definition.
func TestAllContestsCompile(t *testing.T) {
	lib, err := contest.LoadLibraries(contests.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, d := range lib.Definitions {
		if _, err := Compile(d); err != nil {
			failed++
			t.Errorf("%v", err)
		}
	}
	t.Logf("compiled %d contests, %d failed", len(lib.Definitions), failed)
}

// TestRgxCheckAlternatives checks *_RGX_CHECK lines with ;-separated
// alternatives and CUSTOM_MULT_LIST (YOTA: an age from the list, or 00).
func TestRgxCheckAlternatives(t *testing.T) {
	d, err := contest.ParseYAML(strings.NewReader(`format: 1
id: age-test
name: Age test
bands: [20]
modes: [SSB]
exchange:
  - id: age
    kind: list
    required: true
    check: '00'
    in_list: true
list:
  - {id: '17', name: '17'}
  - {id: '59', name: '59', aliases: [X59]}
`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	db, err := cty.Parse(strings.NewReader(ctySample))
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(r, db, Station{Call: "SM7IUN"})
	for rcvd, valid := range map[string]bool{"17": true, "59": true, "X59": true, "00": true, "18": false, "1": false} {
		if c := e.Check(mk(1, "DL1ABC", "20", "SSB", rcvd)); c.Invalid == valid {
			t.Errorf("rcvd %q: invalid %v (%s), want valid %v", rcvd, c.Invalid, c.Reason, valid)
		}
	}
}

// TestVarsRSTCut checks {rst_cut}: the report sent with 9 and 0 as the cut
// numbers N and T, the mode's default report when none was entered.
func TestVarsRSTCut(t *testing.T) {
	e := newCQWW(t, "SM7IUN")
	for _, tt := range []struct {
		rst, mode, want string
	}{
		{"599", "CW", "5NN"},
		{"", "CW", "5NN"},
		{"579", "CW", "57N"},
		{"509", "CW", "5TN"},
		{"559", "RTTY", "55N"},
		{"", "SSB", "5N"},
		{"57", "SSB", "57"},
	} {
		q := &qso.QSO{Call: "W1AW", Band: "20", Mode: tt.mode, RST: tt.rst}
		if got, ok := e.Vars(q)("rst_cut"); !ok || got != tt.want {
			t.Errorf("{rst_cut} for RST %q %s = %q, %v; want %q", tt.rst, tt.mode, got, ok, tt.want)
		}
	}
	if _, ok := e.Vars(nil)("rst_cut"); ok {
		t.Error("{rst_cut} resolved without a QSO")
	}
}
