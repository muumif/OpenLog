package app

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// TestCallIndexFollowsTheLog makes each kind of change to the log and
// checks the index a check would use against one built afresh.
func TestCallIndexFollowsTheLog(t *testing.T) {
	s := bigLog(t, 200)
	same := func(step string) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		got := s.callsLocked()
		s.calls = nil
		want := s.callsLocked()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the index was not rebuilt", step)
		}
	}
	same("open")
	last := s.QSOs()[199].Time
	if _, err := s.Log(Entry{Call: "DL1ABC", FreqKHz: 14025, Mode: "CW", Rcvd: "14", Time: last.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	same("log")
	q := *s.QSOs()[5]
	q.Call, q.Time = "JA1XYZ", last.Add(-time.Hour*24)
	if err := s.Update(&q); err != nil {
		t.Fatal(err)
	}
	same("update")
	if err := s.Delete(s.QSOs()[7].ID); err != nil {
		t.Fatal(err)
	}
	same("delete")
	if _, err := s.Merge([]*qso.QSO{s.toQSO(Entry{Call: "K1XM", FreqKHz: 7025, Mode: "CW", Rcvd: "5", Time: last})}); err != nil {
		t.Fatal(err)
	}
	same("merge")
	var put []*qso.QSO
	for i, call := range []string{"SM7IUN", "OH2BH"} {
		r := s.toQSO(Entry{Call: call, FreqKHz: 21025, Mode: "CW", Rcvd: "15", Time: last.Add(time.Duration(i+2) * time.Hour)})
		r.GUID = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		put = append(put, r)
	}
	if err := s.ApplyRemote(put, nil); err != nil {
		t.Fatal(err)
	}
	same("apply remote (append)")
	if err := s.ApplyRemote(nil, []string{put[0].GUID}); err != nil {
		t.Fatal(err)
	}
	same("apply remote (delete)")
	if err := s.Rescore(); err != nil {
		t.Fatal(err)
	}
	same("rescore")
	if err := s.DeleteAll(); err != nil {
		t.Fatal(err)
	}
	same("delete all")
}
