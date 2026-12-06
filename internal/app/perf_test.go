package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// bigLog opens a CQWW log with n QSOs logged from master.scp calls,
// skipping without the reference data.
func bigLog(tb testing.TB, n int) *Session {
	tb.Helper()
	if _, err := os.Stat("../../data/cty_wt_mod.dat"); err != nil {
		tb.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	data, err := LoadData("../../data", "")
	if err != nil {
		tb.Fatal(err)
	}
	s, err := NewLog(data, filepath.Join(tb.TempDir(), "big.opl"), "CQWW", scoring.Station{Call: "SM7IUN", Grid: "JO65"})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	calls := data.SCP.Calls()
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	bands := []float64{3525, 7025, 14025, 21025, 28025}
	var in []*qso.QSO
	for i := 0; i < n; i++ {
		e := Entry{Call: calls[(i*37)%len(calls)], FreqKHz: bands[i%5], Mode: "CW", Rcvd: fmt.Sprint(1 + i%40),
			Time: base.Add(time.Duration(i) * 20 * time.Second), Nr: i + 1}
		in = append(in, s.toQSO(e))
	}
	if _, err := s.Merge(in); err != nil {
		tb.Fatal(err)
	}
	return s
}

func TestMergeKeepsIDOrderAndGUIDs(t *testing.T) {
	s := bigLog(t, 300)
	qs := s.QSOs()
	if !slices.IsSortedFunc(qs, func(a, b *qso.QSO) int { return a.ID - b.ID }) {
		t.Fatal("QSOs not in id order")
	}
	// A merged QSO with a known GUID replaces it; DeleteGUID removes it.
	upd := *qs[10]
	upd.Rcvd = "33"
	if n, err := s.Merge([]*qso.QSO{&upd}); err != nil || n != 0 {
		t.Fatalf("merge: %d added, %v", n, err)
	}
	if q, _ := s.QSO(upd.ID); q.Rcvd != "33" {
		t.Errorf("merged QSO rcvd %q", q.Rcvd)
	}
	if err := s.DeleteGUID(upd.GUID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.QSO(upd.ID); ok || len(s.QSOs()) != 299 {
		t.Errorf("QSO %d still in the log (%d QSOs)", upd.ID, len(s.QSOs()))
	}
	if err := s.DeleteGUID("no-such-guid"); err != nil {
		t.Error(err)
	}
}

func BenchmarkRescore(b *testing.B) {
	s := bigLog(b, 3000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.Rescore(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkUpdate is an edit that changes the score: the full rescore
// plus storing the calc data.
func BenchmarkUpdate(b *testing.B) {
	s := bigLog(b, 3000)
	q := *s.QSOs()[0]
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q.Rcvd = fmt.Sprint(1 + i%40)
		if err := s.Update(&q); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCheck(b *testing.B) {
	s := bigLog(b, 3000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Check(Entry{Call: "DL1AB", FreqKHz: 14025, Mode: "CW"})
	}
}

func BenchmarkSpotStatus(b *testing.B) {
	s := bigLog(b, 3000)
	st := &Station{Session: s}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.spotStatus("DL1ABC", 14025)
	}
}
