package server

import (
	"sync/atomic"
	"testing"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
)

// TestTwoRadioStation: a station working two radios reports the second
// in its info, and the server reserves a serial number for each entry
// line, so the two lines never send the same one.
func TestTwoRadioStation(t *testing.T) {
	srv := newTestServer(t, "")
	var f1, f2 atomic.Int64
	var m1, m2 atomic.Value
	f1.Store(14025000)
	m1.Store("3")
	f2.Store(7012500)
	m2.Store("3")
	run := join(t, srv, "RUN", "")
	cfg := run.m.Settings()
	cfg.SO2R.Setup = config.SetupSO2R
	cfg.Radios[0].Model, cfg.Radios[0].Port = "Kenwood TS-590S", fakeKenwood(t, &f1, &m1)
	cfg.Radios[1].Model, cfg.Radios[1].Port = "Kenwood TS-590S", fakeKenwood(t, &f2, &m2)
	if err := run.m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "radio 2 in the station list", func() bool {
		for _, in := range srv.Stations() {
			if in.ID == "RUN" {
				return in.FreqHz == 14025000 && in.Band == "20" && in.Running &&
					in.FreqHz2 == 7012500 && in.Band2 == "40" && in.Mode2 == "CW" && !in.Running2
			}
		}
		return false
	})

	st := run.st()
	entry := func(radio int, call string) app.Entry {
		return app.Entry{Call: call, Mode: "CW", Rcvd: "1", Radio: radio}
	}
	var sent [2]*app.SentSerial
	for i := range sent {
		waitFor(t, "a number reserved for each line", func() bool {
			sent[i] = st.SerialFor(entry(i+1, "X"))
			return sent[i].Reserved
		})
	}
	if sent[0].Nr == sent[1].Nr {
		t.Fatalf("both lines got number %d", sent[0].Nr)
	}
	// Line 2 logs first, then line 1, each with what it sent.
	for _, i := range []int{1, 0} {
		e := entry(i+1, []string{"DL1AA", "DL2BB"}[i])
		e.Sent = sent[i]
		q, err := st.LogEntry(e)
		if err != nil {
			t.Fatal(err)
		}
		if q.Nr != sent[i].Nr {
			t.Errorf("line %d logged number %d, sent %d", i+1, q.Nr, sent[i].Nr)
		}
	}
	waitFor(t, "the next number for each line", func() bool {
		a, b := st.SerialFor(entry(1, "X")), st.SerialFor(entry(2, "X"))
		return a.Reserved && b.Reserved && a.Nr != b.Nr && a.Nr > max(sent[0].Nr, sent[1].Nr) && b.Nr > max(sent[0].Nr, sent[1].Nr)
	})
}
