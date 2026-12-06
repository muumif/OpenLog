package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/scoring"
)

// TestLocalContestScoring follows an ES-LL-KV evening: the contest has no
// fixed start hour, four 15-minute periods, and 2 points per EU CW QSO.
func TestLocalContestScoring(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewLog(d, filepath.Join(t.TempDir(), "es.dxl"), "ESLLKV", scoring.Station{Call: "ES2MU"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	start := time.Date(2026, 10, 28, 18, 5, 0, 0, time.UTC)
	if _, err := s.Log(Entry{Call: "ES1TP", Rcvd: "1", Mode: "CW", Time: start}); !errors.Is(err, ErrNoBand) {
		t.Fatalf("QSO without frequency: err = %v, want ErrNoBand", err)
	}
	if got := s.DefaultFreqKHz(); got != 3525 {
		t.Errorf("default frequency %v, want 3525 (80 m)", got)
	}

	for i, c := range []struct {
		call, mode string
		min        int
		period     int
		points     float64
	}{
		{"ES1TP", "CW", 0, 1, 2},
		{"ES2MC", "SSB", 1, 1, 1},
		{"ES1TP", "CW", 20, 2, 2}, // new period: not a dupe
		{"ES5TV", "CW", 85, 4, 2}, // past the 60 minutes: last period
	} {
		q, err := s.Log(Entry{Call: c.call, Rcvd: "1", Mode: c.mode, FreqKHz: 3525, Time: start.Add(time.Duration(c.min) * time.Minute)})
		if err != nil {
			t.Fatalf("QSO %d: %v", i+1, err)
		}
		if q.Period != c.period || q.Calc.Points != c.points || q.Calc.Invalid || q.Calc.Dupe {
			t.Errorf("QSO %d %s: period %d points %v invalid %v dupe %v; want period %d points %v",
				i+1, c.call, q.Period, q.Calc.Points, q.Calc.Invalid, q.Calc.Dupe, c.period, c.points)
		}
		if q.RSTRcvd != scoring.DefaultRST(c.mode) {
			t.Errorf("QSO %d: received RST %q", i+1, q.RSTRcvd)
		}
	}
	if score := s.Summary().Score; score != 7 {
		t.Errorf("score %v, want 7", score)
	}
}

// TestCheckCallStatus colours check-window calls: not worked,
// worked but needed on this band/mode, and dupe.
func TestCheckCallStatus(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewLog(d, filepath.Join(t.TempDir(), "cq.dxl"), "CQWW", scoring.Station{Call: "SM7IUN", Exchange: "14"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Log(Entry{Call: "DL1ABC", Rcvd: "14", Mode: "CW", FreqKHz: 14025}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Log(Entry{Call: "DL1ABD", Rcvd: "14", Mode: "CW", FreqKHz: 7025}); err != nil {
		t.Fatal(err)
	}
	r := s.Check(Entry{Call: "DL1AB", Mode: "CW", FreqKHz: 14030})
	want := map[string]CallStatus{"DL1ABC": CallDupe, "DL1ABD": CallNeeded}
	for call, st := range want {
		if got, ok := r.CallStatus[call]; !ok || got != st {
			t.Errorf("%s: status %v (listed %v), want %v", call, got, ok, st)
		}
	}
	for call, st := range r.CallStatus {
		if want[call] == 0 && st != CallNotWorked {
			t.Errorf("%s: status %v, want not worked", call, st)
		}
	}
}

// TestCheckWindows covers the Check callsign (periods for ES-LL-KV,
// bands for CQ WW) and Check multipliers.
func TestCheckWindows(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	es, err := NewLog(d, filepath.Join(t.TempDir(), "es.dxl"), "ESLLKV", scoring.Station{Call: "ES2MU"})
	if err != nil {
		t.Fatal(err)
	}
	defer es.Close()
	start := time.Date(2026, 10, 28, 18, 5, 0, 0, time.UTC)
	for _, c := range []struct {
		mode string
		min  int
	}{{"CW", 0}, {"SSB", 20}} {
		if _, err := es.Log(Entry{Call: "ES1TP", Rcvd: "1", Mode: c.mode, FreqKHz: 3525, Time: start.Add(time.Duration(c.min) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	g := es.CheckCall(Entry{Call: "ES1TP", Mode: "CW", FreqKHz: 3525, Time: start.Add(50 * time.Minute)})
	if strings.Join(g.Columns, " ") != "P1 P2 P3 P4" || strings.Join(g.Rows, " ") != "CW PH" {
		t.Fatalf("ES-LL-KV grid: rows %v columns %v", g.Rows, g.Columns)
	}
	if g.Cell("CW", "P1") == nil || g.Cell("PH", "P2") == nil || g.Cell("CW", "P2") != nil || g.Column != "P4" {
		t.Errorf("ES-LL-KV cells %v, current %s", g.Cells, g.Column)
	}

	cq, err := NewLog(d, filepath.Join(t.TempDir(), "cq.dxl"), "CQWW", scoring.Station{Call: "ES2MU"})
	if err != nil {
		t.Fatal(err)
	}
	defer cq.Close()
	if _, err := cq.Log(Entry{Call: "K1ABC", Rcvd: "5", Mode: "CW", FreqKHz: 14025}); err != nil {
		t.Fatal(err)
	}
	if _, err := cq.Log(Entry{Call: "DL1ABC", Rcvd: "14", Mode: "CW", FreqKHz: 14025}); err != nil {
		t.Fatal(err)
	}
	g = cq.CheckCall(Entry{Call: "DL1ABC", Mode: "CW", FreqKHz: 7025})
	if g.Columns[0] != "160" || g.Cell("CW", "20") == nil || g.Column != "40" {
		t.Errorf("CQ WW grid: columns %v cells %v current %s", g.Columns, g.Cells, g.Column)
	}
	mi := cq.CheckMults(Entry{Call: "DL2XYZ", Mode: "CW", FreqKHz: 7025})
	if len(mi.Mults) != 2 || mi.Mults[0].Value != "DL" || mi.Mults[1].Value != "14" {
		t.Fatalf("mults %+v", mi.Mults)
	}
	if mi.Mults[0].Worked["20"] == nil || mi.Mults[0].Worked["40"] != nil || mi.Mults[0].Current != "40" {
		t.Errorf("DL worked %v current %q", mi.Mults[0].Worked, mi.Mults[0].Current)
	}
	// A one-digit zone, before the exchange is typed, matches the logged one.
	if k := cq.CheckMults(Entry{Call: "W1XYZ", Mode: "CW", FreqKHz: 14025}); len(k.Mults) != 2 || k.Mults[1].Worked["20"] == nil {
		t.Errorf("zone 5 not found as worked on 20 m: %+v", k.Mults)
	}
	if mi.Country == "" || !mi.Located {
		t.Errorf("info %+v", mi)
	}
}
