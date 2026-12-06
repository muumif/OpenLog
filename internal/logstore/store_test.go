package logstore

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.dxl")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 11, 28, 12, 34, 56, 0, time.UTC)
	q := &qso.QSO{Band: "20", FreqKHz: 14025.1, Mode: "CW", Time: when, Call: "W1AW", RST: "599", Nr: 1, Rcvd: "5",
		Calc: qso.Calc{Points: 3, Mults: [3]string{"K", "5"}, MultKey: 3, DXCC: "K"}}
	if err := s.Save(q); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHeader(map[string]string{HdrCallsign: "SM7IUN", HdrContestName: "CQWW"}); err != nil {
		t.Fatal(err)
	}
	if err := s.QuickCheck(); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	qs, err := s.QSOs()
	if err != nil || len(qs) != 1 {
		t.Fatalf("qsos %v %v", qs, err)
	}
	got := qs[0]
	if got.Call != "W1AW" || !got.Time.Equal(when) || got.FreqKHz != 14025.1 || got.GUID != q.GUID || got.Calc.Mults[1] != "5" {
		t.Errorf("got %+v", got)
	}
	h, _ := s.Header()
	if h[HdrCallsign] != "SM7IUN" {
		t.Errorf("header %v", h)
	}
	if err := s.Delete(got.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Count(); n != 0 {
		t.Errorf("count after delete %d", n)
	}
}

// calcLog makes n QSOs, saved, with calc data in each.
func calcLog(tb testing.TB, n int) (*Store, []*qso.QSO) {
	tb.Helper()
	s, err := Open(filepath.Join(tb.TempDir(), "calc.opl"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	var qs []*qso.QSO
	for i := 0; i < n; i++ {
		qs = append(qs, &qso.QSO{Call: "K1ABC", Band: "20", Mode: "CW", Time: time.Date(2026, 1, 1, 0, i%60, 0, 0, time.UTC),
			Calc: qso.Calc{Points: float64(i % 3), DXCC: "K", Mults: [3]string{"K", "5", ""}, MultKey: 1}})
	}
	if err := s.SaveAll(qs); err != nil {
		tb.Fatal(err)
	}
	return s, qs
}

func TestSaveCalcRewritesAll(t *testing.T) {
	s, qs := calcLog(t, 1200) // more than one deleteChunk
	for _, q := range qs {
		q.Calc.Points, q.Calc.Dupe = 7, q.ID%2 == 0
	}
	if err := s.SaveCalc(qs); err != nil {
		t.Fatal(err)
	}
	// Replacing existing QSOs keeps one calc row each.
	qs[0].Call = "W1AW"
	if err := s.SaveAll(qs[:600]); err != nil {
		t.Fatal(err)
	}
	got, err := s.QSOs()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(qs) {
		t.Fatalf("%d QSOs, want %d", len(got), len(qs))
	}
	var rows int
	if err := s.db.QueryRow("select count(*) from qsodatacalc").Scan(&rows); err != nil || rows != len(qs) {
		t.Fatalf("%d calc rows (%v), want %d", rows, err, len(qs))
	}
	for i, q := range got {
		if q.Calc.Points != 7 || q.Calc.Dupe != (q.ID%2 == 0) || q.Calc.DXCC != "K" {
			t.Fatalf("QSO %d calc %+v", i, q.Calc)
		}
	}
	if got[0].Call != "W1AW" {
		t.Errorf("replaced QSO call %q", got[0].Call)
	}
}

func BenchmarkSaveCalc(b *testing.B) {
	s, qs := calcLog(b, 3000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.SaveCalc(qs); err != nil {
			b.Fatal(err)
		}
	}
}
