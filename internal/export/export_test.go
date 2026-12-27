package export

import (
	"bytes"
	"strconv"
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

// TestCabrilloState writes the station's state in LOCATION and the QSO
// line; a station outside the USA and Canada without one writes DX.
func TestCabrilloState(t *testing.T) {
	spec := strings.Replace(def, "  qso: [freq, mode, date, time, mycall, rst, cq_zone, call,",
		"  location: state\n  qso: [freq, mode, date, time, mycall, rst, cq_zone, state, call,", 1)
	d, err := contest.ParseYAML(strings.NewReader(spec))
	if err != nil {
		t.Fatal(err)
	}
	r, err := scoring.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	db, _ := cty.Parse(strings.NewReader(ctyData))
	for _, c := range []struct{ call, state, location, sent string }{
		{"SM7IUN", "", "LOCATION: DX\r\n", "SM7IUN 599 14 DX W1AW"},
		{"W1AW", "ct", "LOCATION: CT\r\n", "W1AW 599 5 CT SM7IUN"},
		{"W1AW", "", "", "W1AW 599 5 SM7IUN"}, // a US station that has not set its state
		{"XX9XX", "", "", "XX9XX 599 W1AW"},   // a call cty does not know
	} {
		e := scoring.NewEngine(r, db, scoring.Station{Call: c.call, State: c.state})
		worked := "W1AW"
		if c.call == "W1AW" {
			worked = "SM7IUN"
		}
		q := &qso.QSO{ID: 1, Call: worked, Band: "20", FreqKHz: 14025.3, Mode: "CW", Rcvd: "5",
			Time: time.Date(2026, 11, 28, 0, 1, 0, 0, time.UTC)}
		e.EvaluateAll([]*qso.QSO{q})
		var b bytes.Buffer
		if err := WriteCabrillo(&b, &Context{Def: d, Engine: e, QSOs: []*qso.QSO{q}}, CabrilloOptions{}); err != nil {
			t.Fatal(err)
		}
		out := b.String()
		if c.location != "" && !strings.Contains(out, c.location) || c.location == "" && strings.Contains(out, "LOCATION:") {
			t.Errorf("%s %q: want %q in\n%s", c.call, c.state, c.location, out)
		}
		if !strings.Contains(out, c.sent) {
			t.Errorf("%s %q: want %q in\n%s", c.call, c.state, c.sent, out)
		}
	}
}

func TestADIFRoundTrip(t *testing.T) {
	var b bytes.Buffer
	c := ctx(t)
	c.QSOs[0].Note = "QSL via bureau" // notes are kept beside the log, not exported
	if err := WriteADIF(&b, c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "<STX_STRING:2>14 ") {
		t.Errorf("ADIF_KEYS not applied:\n%s", b.String())
	}
	if strings.Contains(b.String(), "QSL via bureau") {
		t.Errorf("note in the ADIF:\n%s", b.String())
	}
	qs, problems, err := ReadADIF(&b)
	if err != nil || len(problems) > 0 || len(qs) != 1 {
		t.Fatalf("%v %v %v", qs, problems, err)
	}
	if q := qs[0]; q.Call != "W1AW" || q.Band != "20" || q.Rcvd != "5" || q.Mode != "CW" {
		t.Errorf("got %+v", q)
	}
}

// TestReadCabrilloColumns reads QSO lines whose columns differ from the
// line definition, as other loggers write them: a sent exchange left out,
// a received one missing, an extra transmitter column, a portable call.
func TestReadCabrilloColumns(t *testing.T) {
	const spec = "FREQ;MODE;DATE;TIME;MYCALL;SENT;NR;EXCHANGE;CALL;RCVD1;RCVD;RECINFO;(STN)"
	for _, tt := range []struct {
		line                         string
		call, nr, rst, rcvd, recinfo string
		stn                          string
	}{
		{"21307 PH 2026-01-31 1335 ES1TP 59 0001 OR5T 59 0002 NNV", "OR5T", "1", "59", "0002", "NNV", ""},
		{"21307 PH 2026-01-31 1336 ES1TP 59 0002 SP6DVP 59 0006", "SP6DVP", "2", "59", "0006", "", ""},
		{"21307 PH 2026-01-31 1337 ES1TP 59 0003 ANT ON4ABC 59 0009 ARA 1", "ON4ABC", "3", "59", "0009", "ARA", "STN2"},
		{"3626 PH 2026-01-11 0600 ES5G 59 0004 JG F4KMI/P 59 001", "F4KMI/P", "4", "59", "001", "", ""},
		{"14025 CW 2026-01-11 0600 ES5G 599 5 JG 4E0DT 599 7", "4E0DT", "5", "599", "7", "", ""},
	} {
		readCabrilloLine(t, spec, tt.line, tt.call, tt.nr, tt.rst, tt.rcvd, tt.recinfo, tt.stn)
	}
	// The sent column is the station exchange, or the serial without one.
	const orSerial = "FREQ;MODE;DATE;TIME;MYCALL;SENT;EXCHORSERIAL;CALL;RCVD1;RCVD;(STN)"
	readCabrilloLine(t, orSerial, "28033 CW 2025-12-13 0547 ES2MC 599 001 RM9I 599 289", "RM9I", "1", "599", "289", "", "")
	readCabrilloLine(t, orSerial, "28033 CW 2025-12-13 0547 W1AW 599 CT RM9I 599 289", "RM9I", "0", "599", "289", "", "")
}

// readCabrilloLine reads one QSO line with the line definition spec and
// checks its fields.
func readCabrilloLine(t *testing.T, spec, line, call, nr, rst, rcvd, recinfo, stn string) {
	t.Helper()
	log, problems, err := ReadCabrillo(strings.NewReader("QSO: "+line+"\n"), spec)
	if err != nil || len(problems) > 0 || len(log.QSOs) != 1 {
		t.Fatalf("%s: %v %v", line, problems, err)
	}
	q := log.QSOs[0]
	if q.Call != call || strconv.Itoa(q.Nr) != nr || q.RSTRcvd != rst || q.Rcvd != rcvd || q.RecInfo != recinfo || q.Stn != stn {
		t.Errorf("%s:\n got call %s nr %d rst %s rcvd %s recinfo %s stn %s", line, q.Call, q.Nr, q.RSTRcvd, q.Rcvd, q.RecInfo, q.Stn)
	}
}

// TestADIFNotUTF8: Latin-1 text anywhere in the file moves no field.
func TestADIFNotUTF8(t *testing.T) {
	rec := func(call string) string {
		return "<CALL:6>" + call + "<NAME:6>J\xfcrgen<qso_date:8>20261128<TIME_ON:4>1200<FREQ:6>14.025<MODE:2>CW<eor>\n"
	}
	qs, problems, err := ReadADIFFields(strings.NewReader("Exported in K\xf6ln\n<eoh>"+rec("DL1ABC")+rec("DL2ABC")+rec("DL3ABC")),
		map[string]string{"NAME": "RECINFO"})
	if err != nil || len(problems) != 0 || len(qs) != 3 {
		t.Fatalf("%d QSOs, problems %q, %v", len(qs), problems, err)
	}
	for i, want := range []string{"DL1ABC", "DL2ABC", "DL3ABC"} {
		if qs[i].Call != want || qs[i].RecInfo != "Jürgen" || qs[i].FreqKHz != 14025 {
			t.Errorf("QSO %d: %s %q %v", i, qs[i].Call, qs[i].RecInfo, qs[i].FreqKHz)
		}
	}
	for _, bad := range []string{"\x80<EOR>", "<CALL:99999999999999999999>DL1ABC", "<CALL:9223372036854775807>X<EOR>"} {
		ReadADIF(strings.NewReader(bad)) // must not panic
	}
}
