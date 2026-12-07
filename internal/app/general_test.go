package app

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/scoring"
)

// TestGeneralLog logs everyday QSOs in a general log: repeats are not
// dupes, the check counts earlier QSOs, the name is copied from the last
// QSO with the call, the comment keeps its case, and ADIF carries NAME
// and COMMENT both ways.
func TestGeneralLog(t *testing.T) {
	data := loadData(t)
	def := data.Contests.Find("general")
	if def == nil || !def.General() || data.Contests.Definitions[0] != def {
		t.Fatalf("general log definition %v: must be general and listed first", def)
	}
	s, err := NewLog(data, filepath.Join(t.TempDir(), "general.opl"), "general", scoring.Station{Call: "ES1ABC"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	for i, e := range []Entry{
		{Call: "DL1ABC", FreqKHz: 14250, Mode: "SSB", Rcvd: "hans", RecInfo: "Nice chat; 100 W + dipole"},
		{Call: "DL1ABC", FreqKHz: 14251, Mode: "SSB"},
		{Call: "DL1ABC", FreqKHz: 7030, Mode: "CW", Rcvd: "HANS"},
	} {
		e.Time = base.Add(time.Duration(i) * time.Hour)
		if _, err := s.Log(e); err != nil {
			t.Fatal(err)
		}
	}
	qs := s.QSOs()
	for _, q := range qs {
		if q.Calc.Dupe || q.Calc.Points != 1 {
			t.Errorf("%s %s: dupe %v points %v", q.Band, q.Mode, q.Calc.Dupe, q.Calc.Points)
		}
	}
	if qs[0].Rcvd != "HANS" || qs[0].RecInfo != "Nice chat; 100 W + dipole" {
		t.Errorf("name %q comment %q (name upper case, comment as typed)", qs[0].Rcvd, qs[0].RecInfo)
	}
	if sum := s.Summary(); sum.Score != 3 {
		t.Errorf("score %v, want one point per QSO", sum.Score)
	}

	r := s.Check(Entry{Call: "DL1ABC", FreqKHz: 14250, Mode: "SSB"})
	if r.Dupe || r.Worked != 3 || r.Last == nil || !r.Last.Time.Equal(base.Add(2*time.Hour)) || r.Last.Band != "40" {
		t.Errorf("check: dupe %v, worked %d, last %+v", r.Dupe, r.Worked, r.Last)
	}
	if r.Prefill["RCVD"] != "HANS" || r.Prefill["RECINFO"] != "" {
		t.Errorf("prefill %v: the name is copied, the comment is not", r.Prefill)
	}

	var b bytes.Buffer
	if err := s.Export(&b, "adif"); err != nil {
		t.Fatal(err)
	}
	adif := b.String()
	for _, want := range []string{"<NAME:4>HANS", "<COMMENT:25>Nice chat; 100 W + dipole"} {
		if !strings.Contains(adif, want) {
			t.Errorf("ADIF lacks %s", want)
		}
	}
	for _, unwanted := range []string{"<SRX_STRING", "<CONTEST_ID", "<STX"} {
		if strings.Contains(adif, unwanted) {
			t.Errorf("a general log's ADIF has %s", unwanted)
		}
	}

	// Another logger's ADIF: NAME and COMMENT land in the fields.
	foreign := "<EOH>\n<CALL:5>W1ABC <QSO_DATE:8>20261201 <TIME_ON:4>1200 <BAND:3>20m <FREQ:6>14.200 <MODE:3>SSB " +
		"<NAME:3>Bob <COMMENT:14>QSL via bureau <SRX_STRING:2>59 <EOR>\n"
	if n, problems, err := s.ImportADIF(strings.NewReader(foreign)); err != nil || n != 1 {
		t.Fatalf("import: %d QSOs, %v, %v", n, problems, err)
	}
	for _, q := range s.QSOs() {
		if q.Call == "W1ABC" && (q.Rcvd != "BOB" || q.RecInfo != "QSL via bureau") {
			t.Errorf("imported name %q comment %q", q.Rcvd, q.RecInfo)
		}
	}
}
