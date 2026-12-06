package export

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

const def = `format: 1
id: cqww-test
name: CQ World Wide
bands: [160, 80, 40, 20, 15, 10]
modes: [CW, SSB]
sent: [rst]
exchange:
  - id: zone
    kind: cq_zone
points:
  - when: {dest: {continent: same}}
    points: 1
  - points: 3
multipliers:
  - name: Countries
    kind: country
    per: band
  - name: Zones
    kind: cq_zone
    field: zone
    per: band
score: points * mults
cabrillo:
  contest: 'CQ-WW-{mode}'
  qso: [freq, mode, date, time, mycall, rst, cq_zone, call, rst_rcvd, zone, transmitter]
adif:
  STX_STRING: '{cq_zone}'
`

const ctyData = `Sweden:                   14:  18:  EU:   61.20:   -14.57:    -1.0:  SM:
    SM;
United States:            05:  08:  NA:   37.53:    91.67:     5.0:  K:
    K,W;
`

func ctx(t *testing.T) *Context {
	t.Helper()
	d, err := contest.ParseYAML(strings.NewReader(def))
	if err != nil {
		t.Fatal(err)
	}
	r, err := scoring.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	db, _ := cty.Parse(strings.NewReader(ctyData))
	e := scoring.NewEngine(r, db, scoring.Station{Call: "SM7IUN", Grid: "JO65"})
	q := &qso.QSO{ID: 1, Call: "W1AW", Band: "20", FreqKHz: 14025.3, Mode: "CW", Rcvd: "5",
		Time: time.Date(2026, 11, 28, 0, 1, 0, 0, time.UTC)}
	e.EvaluateAll([]*qso.QSO{q})
	return &Context{Def: d, Engine: e, QSOs: []*qso.QSO{q}, Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }}
}

func TestCabrillo(t *testing.T) {
	var b bytes.Buffer
	if err := WriteCabrillo(&b, ctx(t), CabrilloOptions{ClaimedScore: true}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"CONTEST: CQ-WW-CW", "CLAIMED-SCORE: 6", "QSO: 14025 CW 2026-11-28 0001 SM7IUN 599 14 W1AW 599 5\r\n", "END-OF-LOG:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	log, problems, err := ReadCabrillo(strings.NewReader(out), ctx(t).Def.Get("CABRILLO_LINE"))
	if err != nil || len(problems) > 0 || len(log.QSOs) != 1 || log.QSOs[0].Rcvd != "5" || log.QSOs[0].Band != "20" {
		t.Errorf("reimport: %+v %v %v", log, problems, err)
	}
}

func TestADIFRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := WriteADIF(&b, ctx(t)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "<STX_STRING:2>14 ") {
		t.Errorf("ADIF_KEYS not applied:\n%s", b.String())
	}
	qs, problems, err := ReadADIF(&b)
	if err != nil || len(problems) > 0 || len(qs) != 1 {
		t.Fatalf("%v %v %v", qs, problems, err)
	}
	if q := qs[0]; q.Call != "W1AW" || q.Band != "20" || q.Rcvd != "5" || q.Mode != "CW" {
		t.Errorf("got %+v", q)
	}
}
