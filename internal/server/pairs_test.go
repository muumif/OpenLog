package server

import (
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/muumif/openlog/internal/app"
)

// fakeKenwood is a CAT radio on loopback at freqHz, in mode ("1" LSB,
// "2" USB, "3" CW). It returns its port setting.
func fakeKenwood(t *testing.T, freqHz *atomic.Int64, mode *atomic.Value) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 256)
				for {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					if strings.Contains(string(buf[:n]), "IF;") {
						fmt.Fprintf(c, "IF%011d     +0000000000%s0000000;", freqHz.Load(), mode.Load())
					}
				}
			}()
		}
	}()
	return "tcp:" + ln.Addr().String()
}

// radio1 is what a station shows as radio 1, e.g. "RUN1 14025.0 CW 20".
func (st *station) radio1() string {
	_, s := st.m.Current()
	for _, rs := range s.RadioStatuses() {
		if rs.Radio == 1 {
			return fmt.Sprintf("%s %.1f %s %s", rs.From, rs.State.FreqA/1000, rs.Mode, rs.Band)
		}
	}
	return ""
}

// TestPairedStationFollowsRadio pairs RUN2, which has no radio, with
// RUN1: RUN2 has RUN1's frequency and mode, logs with them, reports them,
// and is told when RUN1 is gone.
func TestPairedStationFollowsRadio(t *testing.T) {
	srv := newTestServer(t, "")
	var freq atomic.Int64
	var mode atomic.Value
	freq.Store(14025000)
	mode.Store("3")
	run2 := join(t, srv, "RUN2", "")
	run1 := join(t, srv, "RUN1", "")
	cfg := run1.m.Settings()
	cfg.Radios[0].Model, cfg.Radios[0].Port = "Kenwood TS-590S", fakeKenwood(t, &freq, &mode)
	if err := run1.m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "RUN1's radio", func() bool { return run1.radio1() == " 14025.0 CW 20" })
	if got := run2.radio1(); got != "" {
		t.Fatalf("not paired yet, but RUN2 has radio %q", got)
	}

	events := run2.ses().Events.Subscribe()
	if err := srv.PairRadio("run2", "run1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "RUN2 on RUN1's frequency", func() bool { return run2.radio1() == "RUN1 14025.0 CW 20" })
	if got := run1.radio1(); got != " 14025.0 CW 20" {
		t.Errorf("RUN1 has radio %q", got)
	}

	freq.Store(7100500)
	mode.Store("1")
	waitFor(t, "RUN2 after the QSY", func() bool { return run2.radio1() == "RUN1 7100.5 SSB 40" })
	_, s := run2.m.Current()
	q, err := s.LogEntry(app.Entry{Call: "DL1ABC", Rcvd: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if q.FreqKHz != 7100.5 || q.Mode != "SSB" || q.Band != "40" {
		t.Errorf("logged on %.1f %s %s", q.FreqKHz, q.Mode, q.Band)
	}
	waitFor(t, "RUN2 reporting it", func() bool {
		for _, in := range srv.Stations() {
			if in.ID == "RUN2" {
				return in.FreqHz == 7100500 && in.Mode == "SSB" && in.RadioFrom == "RUN1"
			}
		}
		return false
	})

	run1.net().SetOnline(false)
	waitFor(t, "RUN2 without RUN1", func() bool { return run2.radio1() == "" })
	lost, warned := false, false
	for len(events) > 0 {
		switch ev := <-events; d := ev.Data.(type) {
		case app.RadioStatus:
			lost = d.Lost
		case string:
			warned = warned || ev.Type == app.EventWarning && strings.Contains(d, "RUN1")
		}
	}
	if !lost || !warned {
		t.Errorf("RUN2 not told that RUN1 is gone: lost %v, warned %v", lost, warned)
	}

	run1.net().SetOnline(true)
	waitFor(t, "RUN2 following again", func() bool { return run2.radio1() == "RUN1 7100.5 SSB 40" })
	if err := srv.PairRadio("RUN2", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "RUN2 unpaired", func() bool { return run2.radio1() == "" })
}

// TestPairRadioChecks checks which pairs the server takes, and that they
// are kept over a restart.
func TestPairRadioChecks(t *testing.T) {
	srv := newTestServer(t, "")
	for _, c := range []struct {
		station, from string
		ok            bool
	}{
		{"RUN2", "RUN1", true},
		{"MULT", "RUN2", true}, // a chain
		{"RUN1", "RUN1", false},
		{"RUN1", "RUN2", false},
		{"RUN1", "MULT", false},
		{"RUN 3", "RUN1", false},
		{"", "RUN1", false},
		{"GONE", "", true}, // nothing to end
	} {
		if err := srv.PairRadio(c.station, c.from); (err == nil) != c.ok {
			t.Errorf("%q follows %q: %v", c.station, c.from, err)
		}
	}
	const want = "[{MULT RUN2} {RUN2 RUN1}]"
	if got := fmt.Sprint(srv.RadioPairs()); got != want {
		t.Errorf("pairs %s, want %s", got, want)
	}
	cfg, err := LoadConfig(srv.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.RadioFrom) != 2 || cfg.RadioFrom["RUN2"] != "RUN1" {
		t.Errorf("saved %v", cfg.RadioFrom)
	}
}
