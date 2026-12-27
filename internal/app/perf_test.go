package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/logstore"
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

// TestApplyRemoteAppendScoresLikeRescore: QSOs from the network after
// the last one are scored one by one; the result must be what a full
// re-score gives.
func TestApplyRemoteAppendScoresLikeRescore(t *testing.T) {
	s := bigLog(t, 200)
	last := s.QSOs()[199].Time
	var in []*qso.QSO
	for i, call := range []string{"DL1ABC", "JA1XYZ", "DL1ABC", "K1XM"} {
		q := s.toQSO(Entry{Call: call, FreqKHz: 14025, Mode: "CW", Rcvd: "14", Time: last.Add(time.Duration(i+1) * time.Minute), Nr: 300 + i})
		q.GUID = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		in = append(in, q)
	}
	if err := s.ApplyRemote(in, nil); err != nil {
		t.Fatal(err)
	}
	got := map[string]qso.Calc{}
	for _, q := range s.QSOs() {
		got[q.GUID] = q.Calc
	}
	if err := s.Rescore(); err != nil {
		t.Fatal(err)
	}
	for _, q := range s.QSOs() {
		if got[q.GUID] != q.Calc {
			t.Errorf("%s %s: appended %+v, re-scored %+v", q.Call, q.Time.Format("15:04"), got[q.GUID], q.Calc)
		}
	}
	if q, _ := s.QSOByGUID(in[2].GUID); !q.Calc.Dupe {
		t.Error("the second DL1ABC on 20 m should be a dupe")
	}
}

// TestApplyRemoteScoresTogether: older QSOs, edits and deletes from the
// network are scored together; whoever asks for the score gets it right.
func TestApplyRemoteScoresTogether(t *testing.T) {
	s := bigLog(t, 200)
	first := s.QSOs()[0]
	rescored := s.Events.Subscribe()
	for i := range 20 {
		q := *first
		q.ID, q.GUID, q.Call = 0, logstore.NewGUID(), fmt.Sprintf("VK%dXYZ", i%10)
		q.Time = first.Time.Add(-time.Duration(i+1) * time.Minute)
		if err := s.ApplyRemote([]*qso.QSO{&q}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ApplyRemote(nil, []string{first.GUID}); err != nil {
		t.Fatal(err)
	}
	got := s.Summary()
	n := 0
	for len(rescored) > 0 {
		if (<-rescored).Type == EventRescore {
			n++
		}
	}
	if n > 5 { // one per scoreDelay, however slow the machine
		t.Errorf("scored %d times for 21 changes", n)
	}
	if err := s.Rescore(); err != nil {
		t.Fatal(err)
	}
	if want := s.Summary(); got.Score != want.Score || got.Total.QSOs != want.Total.QSOs {
		t.Errorf("score %v of %d QSOs, a full re-score gives %v of %d", got.Score, got.Total.QSOs, want.Score, want.Total.QSOs)
	}
	// Without anyone asking, the timer scores the log and says so.
	q := *first
	q.GUID, q.Call = logstore.NewGUID(), "ZL1ABC"
	if err := s.ApplyRemote([]*qso.QSO{&q}, nil); err != nil {
		t.Fatal(err)
	}
	for timeout := time.After(5 * time.Second); ; {
		select {
		case ev := <-rescored:
			if ev.Type == EventRescore {
				if stored, _ := s.QSOByGUID(q.GUID); stored.Calc.DXCC == "" {
					t.Error("not scored")
				}
				return
			}
		case <-timeout:
			t.Fatal("the log was not scored")
		}
	}
}

// TestAutoBackupOnlyWhenChanged: no backup of a log that is unchanged; a
// backup has the notes on its QSOs, signed and timed as in the log.
func TestAutoBackupOnlyWhenChanged(t *testing.T) {
	s := bigLog(t, 20)
	backup := func() string {
		t.Helper()
		path, err := s.AutoBackup(t.TempDir(), "auto")
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	if backup() == "" {
		t.Error("no first backup")
	}
	if p := backup(); p != "" {
		t.Errorf("unchanged log copied to %s", p)
	}
	q := s.QSOs()[3]
	q.Rcvd, q.Note = "9", "QSL via bureau"
	if err := s.Update(q); err != nil {
		t.Fatal(err)
	}
	noted, _ := s.QSO(q.ID)
	if noted.NoteBy != DefaultStationID() || noted.NoteTime.IsZero() {
		t.Errorf("note signed %q at %v, want this computer's station ID and a time", noted.NoteBy, noted.NoteTime)
	}
	p := backup()
	if p == "" {
		t.Fatal("no backup after an edit")
	}
	c, err := OpenLog(s.Data, p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := c.QSOs(); len(got) != 20 || got[3].Rcvd != "9" {
		t.Errorf("the backup has %d QSOs", len(got))
	} else if n := got[3]; n.Note != noted.Note || n.NoteBy != noted.NoteBy || !n.NoteTime.Equal(noted.NoteTime) {
		t.Errorf("the backup's note %q by %q at %v, want %q by %q at %v", n.Note, n.NoteBy, n.NoteTime, noted.Note, noted.NoteBy, noted.NoteTime)
	}
	if err := s.DeleteGUID(q.GUID); err != nil {
		t.Fatal(err)
	}
	if backup() == "" {
		t.Error("no backup after a delete")
	}
}
