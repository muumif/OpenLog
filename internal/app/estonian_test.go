package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/scoring"
)

func loadTestData(t *testing.T) *Data {
	t.Helper()
	dir, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(dir, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := LoadData(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestKasivotiScore follows the straight key rules: each QSO scores the
// other operator's experience plus the extra points for short
// experience, one QSO per station per 15-minute round, and the own
// experience points are added once per round worked.
func TestKasivotiScore(t *testing.T) {
	d := loadTestData(t)
	s, err := NewLog(d, filepath.Join(t.TempDir(), "kv.opl"), "es-kasivoti", scoring.Station{Call: "ES1TP", Exchange: "1544"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Date(2026, 3, 14, 7, 30, 0, 0, time.UTC) // 09:30 Estonian time
	for i, c := range []struct {
		call, exp string
		min       int
		period    int
		points    float64
		dupe      bool
	}{
		{"ES2MC", "05", 1, 1, 25, false},  // 5 + 20
		{"ES5TV", "30", 5, 1, 30, false},  // no extra points
		{"ES2MC", "05", 6, 1, 0, true},    // same round
		{"ES2MC", "05", 16, 2, 25, false}, // next round
		{"ES3BQ", "12", 31, 3, 22, false}, // 12 + 10
	} {
		q, err := s.Log(Entry{Call: c.call, Rcvd: c.exp, RecInfo: "40", RecInfo2: "07", Mode: "CW", FreqKHz: 3540,
			Time: start.Add(time.Duration(c.min) * time.Minute)})
		if err != nil {
			t.Fatalf("QSO %d: %v", i+1, err)
		}
		if q.Period != c.period || q.Calc.Points != c.points || q.Calc.Dupe != c.dupe || q.Calc.Invalid {
			t.Errorf("QSO %d %s: period %d points %v dupe %v invalid %v (%s); want period %d points %v dupe %v",
				i+1, c.call, q.Period, q.Calc.Points, q.Calc.Dupe, q.Calc.Invalid, q.Calc.Reason, c.period, c.points, c.dupe)
		}
	}
	// 102 QSO points + 3 rounds x (15 + 10) own points.
	if score := s.Summary().Score; score != 177 {
		t.Errorf("score %v, want 177", score)
	}
}
