package logstore

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// TestNotes checks the notes file beside a log: a row per change of a
// note, with its station and time, the latest row of a QSO as its note
// when the log is opened again, an emptied note removed, half a row left
// by a crash skipped, and a new QSO on a reused number without the old
// QSO's note.
func TestNotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.opl")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 28, 10, 15, 30, 0, time.UTC)
	a := &qso.QSO{Band: "20", Mode: "CW", Call: "W1AW", Note: "QSL via bureau, ölja", NoteBy: "RUN1", NoteTime: at}
	b := &qso.QSO{Band: "40", Mode: "SSB", Call: "K1ZZ"}
	if err := s.SaveAll([]*qso.QSO{a, b}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(NotesPath(path)); err != nil {
		t.Fatalf("no notes file: %v", err)
	}
	a.Note, a.NoteBy, a.NoteTime = "QSL direct\nvia W1XYZ", "MULT2", at.Add(time.Minute)
	b.Note, b.NoteBy = "worked on 80 too", "RUN1" // no time: the present one
	if err := s.SaveAll([]*qso.QSO{a, b}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAll([]*qso.QSO{a}); err != nil { // the same note again: no row
		t.Fatal(err)
	}
	s.Close()

	rows := func() [][]string {
		t.Helper()
		b, err := os.ReadFile(NotesPath(path))
		if err != nil {
			t.Fatal(err)
		}
		var out [][]string
		for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			if rec, err := csv.NewReader(strings.NewReader(line)).Read(); err == nil {
				out = append(out, rec) // half a row is left out
			}
		}
		return out
	}
	got := rows()
	if len(got) != 4 || strings.Join(got[0], ",") != "time_utc,station,qso,call,band,mode,note,guid" {
		t.Fatalf("notes file rows %q", got)
	}
	if want := []string{"2026-12-28 10:15:30", "RUN1", strconv.Itoa(a.ID), "W1AW", "20", "CW", "QSL via bureau, ölja", a.GUID}; !slices.Equal(got[1], want) {
		t.Errorf("first row %q, want %q", got[1], want)
	}

	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	notes := func() []string {
		t.Helper()
		qs, err := s.QSOs()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, q := range qs {
			out = append(out, q.Call+"="+q.Note+"@"+q.NoteBy)
		}
		return out
	}
	if got, want := notes(), []string{"W1AW=QSL direct via W1XYZ@MULT2", "K1ZZ=worked on 80 too@RUN1"}; !slices.Equal(got, want) {
		t.Fatalf("notes after opening %q, want %q", got, want)
	}
	if qs, _ := s.QSOs(); !qs[0].NoteTime.Equal(at.Add(time.Minute)) || qs[1].NoteTime.IsZero() {
		t.Errorf("note times %v / %v", qs[0].NoteTime, qs[1].NoteTime)
	}
	a.Note = ""
	if err := s.SaveAll([]*qso.QSO{a}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// The computer stopped in the middle of a row.
	f, err := os.OpenFile(NotesPath(path), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`2026-12-28 11:00:00,RUN1,2,K1ZZ,40,SSB,"half a no`)
	f.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, want := notes(), []string{"W1AW=@", "K1ZZ=worked on 80 too@RUN1"}; !slices.Equal(got, want) {
		t.Errorf("after a removed note and half a row: %q, want %q", got, want)
	}

	// The last QSO is deleted and the next one takes its number.
	if err := s.Delete(b.ID); err != nil {
		t.Fatal(err)
	}
	d := &qso.QSO{Band: "40", Mode: "CW", Call: "OH2BH"}
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	if d.ID != b.ID {
		t.Fatalf("new QSO got number %d, want the deleted one's %d", d.ID, b.ID)
	}
	if got, want := notes(), []string{"W1AW=@", "OH2BH=@"}; !slices.Equal(got, want) {
		t.Errorf("a new QSO on a deleted one's number: %q, want %q", got, want)
	}
	d.Note = "new note after the torn row"
	if err := s.SaveAll([]*qso.QSO{d}); err != nil {
		t.Fatal(err)
	}
	if last := rows(); last[len(last)-1][6] != d.Note {
		t.Errorf("the row after half a row: %q", last[len(last)-1])
	}
}
