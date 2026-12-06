package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/scoring"
)

func loadData(t *testing.T) *Data {
	t.Helper()
	if _, err := os.Stat("../../data/cty_wt_mod.dat"); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData("../../data", "")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCQWWSession(t *testing.T) {
	data := loadData(t)
	path := filepath.Join(t.TempDir(), "cqww.dxl")
	s, err := NewLog(data, path, "CQWW", scoring.Station{Call: "SM7IUN", Grid: "JO65", Operators: "SM7IUN"})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	chk := s.Check(Entry{Call: "K1XM", FreqKHz: 14025})
	if chk.Dupe || chk.DXCC != "K" || len(chk.NewMults) == 0 || chk.Continent != "NA" {
		t.Errorf("check %+v", chk)
	}
	for i, e := range []Entry{
		{Call: "K1XM", FreqKHz: 14025, Mode: "CW", Rcvd: "5"},
		{Call: "DL1ABC", FreqKHz: 14030, Mode: "CW", Rcvd: "14"},
		{Call: "K1XM", FreqKHz: 14026, Mode: "CW", Rcvd: "5"},
	} {
		e.Time = base.Add(time.Duration(i) * time.Minute)
		if _, err := s.Log(e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Log(Entry{Call: "JA1ZZZ", FreqKHz: 14030, Mode: "CW"}); err == nil {
		t.Error("missing mandatory zone should fail")
	}
	qs := s.QSOs()
	if len(qs) != 3 || !qs[2].Calc.Dupe || qs[0].Calc.Points != 3 || qs[1].Calc.Points != 1 || qs[2].Nr != 3 {
		t.Errorf("qsos: %+v / %+v / %+v", qs[0].Calc, qs[1].Calc, qs[2])
	}
	if sum := s.Summary(); sum.Score != 4*4 {
		t.Errorf("score %v", sum.Score)
	}
	if msg := s.Message("2", false, Entry{Call: "W1AW", FreqKHz: 7025, Mode: "CW"}); msg != "599 14" {
		t.Errorf("F2 message %q", msg)
	}
	var b bytes.Buffer
	if err := s.Export(&b, "cabrillo"); err != nil || !strings.Contains(b.String(), "CONTEST: CQ-WW-CW") {
		t.Errorf("cabrillo %v\n%s", err, b.String())
	}
	s.Close()
	s2, err := OpenLog(data, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if n := len(s2.QSOs()); n != 3 || s2.Station().Call != "SM7IUN" {
		t.Errorf("reopen: %d qsos", n)
	}
}

// TestContestByName opens logs that name their contest by its name, its
// id, or the older names log headers may carry (the definitions'
// aliases), and checks new logs store the name.
func TestContestByName(t *testing.T) {
	data := loadData(t)
	for _, tc := range []struct{ id, stored string }{
		{"es-ll-kv", "ESLLKV"},     // alias
		{"es-ll-kv", "ES-LL-KV"},   // the name
		{"cqww", "CQWW"},           // alias
		{"cqww", "CQ World Wide"},  // the name
		{"wae-rtty", "WAEDC RTTY"}, // alias
		{"iaru-hf", "iaru-hf"},     // the id
	} {
		path := filepath.Join(t.TempDir(), "log.opl")
		s, err := NewLog(data, path, tc.id, scoring.Station{Call: "ES9C"})
		if err != nil {
			t.Fatal(err)
		}
		want := s.Def.Name()
		if h, _ := s.Store.Header(); h[logstore.HdrContestName] != want {
			t.Errorf("%s: new log stores %q, want %q", tc.id, h[logstore.HdrContestName], want)
		}
		if err := s.Store.SetHeader(map[string]string{logstore.HdrContestName: tc.stored}); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s, err = OpenLog(data, path)
		if err != nil {
			t.Fatalf("open with ContestName %q: %v", tc.stored, err)
		}
		if !strings.EqualFold(s.Def.ID, tc.id) {
			t.Errorf("ContestName %q: contest %s, want %s", tc.stored, s.Def.ID, tc.id)
		}
		if h, _ := s.Store.Header(); h[logstore.HdrContestName] != want {
			t.Errorf("ContestName %q not rewritten to %q", tc.stored, want)
		}
		s.Close()
	}
}
