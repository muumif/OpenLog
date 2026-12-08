package app

import (
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
)

// TestRadioPortConfig checks how the radio's serial settings combine with
// the port spec and the model's defaults.
func TestRadioPortConfig(t *testing.T) {
	yaesu, _ := radio.Lookup("Yaesu FTDX5000")
	icom, _ := radio.Lookup("Icom IC-7300")
	def := config.Defaults().Radios[0]
	with := func(f func(*config.Radio)) config.Radio {
		rc := def
		rc.Port = "serial:/dev/cu.usbserial-1130"
		f(&rc)
		return rc
	}
	for _, tc := range []struct {
		name       string
		m          radio.Model
		rc         config.Radio
		baud, data int
		stop       int
		parity     string
		rts, dtr   bool
	}{
		{"yaesu defaults", yaesu, with(func(*config.Radio) {}), 4800, 8, 1, "N", true, false},
		{"rate in port", yaesu, with(func(r *config.Radio) { r.Port += ":38400" }), 38400, 8, 1, "N", true, false},
		{"setting beats port", yaesu, with(func(r *config.Radio) { r.Port += ":38400"; r.Baud = 9600 }), 9600, 8, 1, "N", true, false},
		{"rts off", yaesu, with(func(r *config.Radio) { r.RTS = config.LineOff }), 4800, 8, 1, "N", false, false},
		{"icom defaults", icom, with(func(*config.Radio) {}), 9600, 8, 1, "N", false, false},
		{"all set", icom, with(func(r *config.Radio) {
			r.Baud, r.DataBits, r.StopBits, r.Parity, r.RTS, r.DTR = 19200, 7, 2, config.ParityEven, config.LineOn, config.LineOn
		}), 19200, 7, 2, "E", true, true},
	} {
		c, err := radioPortConfig(tc.m, tc.rc)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		baud := c.Baud
		if baud == 0 {
			baud = 9600 // transport.DefaultBaud, applied by Open
		}
		if baud != tc.baud || c.DataBits != tc.data || c.StopBits != tc.stop || c.Parity != tc.parity || c.RTS != tc.rts || c.DTR != tc.dtr {
			t.Errorf("%s: %+v", tc.name, c)
		}
	}
}

// TestRadioStatusesBeforeView checks that a radio's state is kept for a
// view that subscribes after the radio's only change: a radio left on one
// frequency sends no further events.
func TestRadioStatusesBeforeView(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "r.opl"), "CQWW", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { // a Kenwood that answers every IF; with the same state, so one change
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 256)
		for {
			n, err := c.Read(buf)
			if err != nil {
				return
			}
			if strings.Contains(string(buf[:n]), "IF;") {
				c.Write([]byte("IF00014025000     +000000000030000000;"))
			}
		}
	}()
	cfg := config.Defaults()
	cfg.Radios[0].Model, cfg.Radios[0].Port = "Kenwood TS-590S", "tcp:"+ln.Addr().String()
	st := StartStation(s, cfg)
	defer st.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := st.RadioStatuses(); len(got) == 1 {
			if got[0].Radio != 1 || got[0].State.FreqA != 14025000 || got[0].Band != "20" || got[0].Mode != "CW" {
				t.Fatalf("%+v", got[0])
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no radio status kept")
}
