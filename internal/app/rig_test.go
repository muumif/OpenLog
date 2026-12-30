package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/so2r"
	"github.com/muumif/openlog/internal/transport"
)

// twoRadios starts two fake Yaesu radios, radio 1 on 14.200 MHz CW and
// radio 2 on 7.010 MHz USB, and waits until both have answered.
func twoRadios(t *testing.T) (*Station, [2]*fakeYaesu) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st := &Station{SO2R: so2r.NewState(nil), ctx: ctx}
	st.Settings.SO2R.Setup = config.SetupSO2R
	fakes := [2]*fakeYaesu{{freq: "14200000", mode: "3"}, {freq: "07010000", mode: "2"}}
	for i, f := range fakes {
		a, b := transport.Pipe()
		t.Cleanup(func() { b.Close() })
		go f.run(b)
		r := radio.New(radio.NewYaesuCAT8("FTDX101"), a, 10*time.Millisecond)
		go r.Run(ctx)
		st.Radios[i] = r
	}
	for _, r := range st.Radios {
		for deadline := time.Now().Add(2 * time.Second); r.State().Mode == ""; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("a fake radio does not answer")
			}
		}
	}
	return st, fakes
}

// TestEntryRadio checks that an entry takes its frequency and mode from
// its own radio, radio 1 when it names none, and that QSY tunes only the
// radio asked for.
func TestEntryRadio(t *testing.T) {
	st, fakes := twoRadios(t)
	for _, c := range []struct {
		radio int
		khz   float64
		mode  string
	}{{0, 14200, "CW"}, {1, 14200, "CW"}, {2, 7010, "SSB"}} {
		e := st.entryFreq(Entry{Radio: c.radio})
		if e.FreqKHz != c.khz || e.Mode != c.mode {
			t.Errorf("radio %d: %.1f kHz %s, want %.1f %s", c.radio, e.FreqKHz, e.Mode, c.khz, c.mode)
		}
	}
	if e := st.entryFreq(Entry{Radio: 2, FreqKHz: 3510, Mode: "CW"}); e.FreqKHz != 3510 || e.Mode != "CW" {
		t.Errorf("a typed frequency gave way to the radio's: %+v", e)
	}

	if err := st.QSY(2, 7025, ""); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); len(fakes[1].sent()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("radio 2 was not tuned")
		}
	}
	if got := fakes[1].sent(); !slices.Equal(got, []string{"FA07025000;"}) {
		t.Errorf("radio 2 got %q", got)
	}
	if got := fakes[0].sent(); len(got) != 0 {
		t.Errorf("radio 1 got %q", got)
	}

	st.Radios[1] = nil
	if err := st.QSY(2, 7025, ""); !errors.Is(err, ErrNoRadio) {
		t.Errorf("QSY without radio 2: %v", err)
	}
	if e := st.entryFreq(Entry{Radio: 2}); e.FreqKHz != 0 {
		t.Errorf("radio 2 not connected, yet the entry took %.1f kHz", e.FreqKHz)
	}
}

// waitSent waits until fake f has had n commands and returns them.
func waitSent(t *testing.T, f *fakeYaesu, n int) []string {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); len(f.sent()) < n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %d commands, have %q", n, f.sent())
		}
	}
	return f.sent()
}

// TestTXRadio checks that CAT CW goes to the radio that transmits, and
// that the voice keyer keys it and, when a message on the other radio
// follows without an off between them, unkeys the first radio.
func TestTXRadio(t *testing.T) {
	st, fakes := twoRadios(t)
	cat := catTX{st}
	st.SO2R.SetTX(2)
	if err := cat.SendCW("TEST"); err != nil {
		t.Fatal(err)
	}
	if got := waitSent(t, fakes[1], 2); !slices.Equal(got, []string{"KM1TEST;", "KY1;"}) {
		t.Errorf("radio 2 got %q", got)
	}
	if got := fakes[0].sent(); len(got) != 0 {
		t.Errorf("radio 1 got the CW: %q", got)
	}

	before := len(fakes[1].sent())
	st.voicePTT(true, false) // on radio 2
	st.SO2R.SetTX(1)
	st.voicePTT(true, false) // the next message, on radio 1
	st.voicePTT(false, false)
	if got := waitSent(t, fakes[1], before+2)[before:]; !slices.Equal(got, []string{"TX1;", "TX0;"}) {
		t.Errorf("radio 2 keyed %q, want on and off", got)
	}
	if got := waitSent(t, fakes[0], 2); !slices.Equal(got, []string{"TX1;", "TX0;"}) {
		t.Errorf("radio 1 keyed %q, want on and off", got)
	}
}

// TestRunningByRadio checks that each radio has its own run or S&P mode:
// radio 1 starts running, radio 2 in S&P, and 0 is radio 1.
func TestRunningByRadio(t *testing.T) {
	st := &Station{running: [2]bool{true, false}}
	if !st.Running(1) || !st.Running(0) || st.Running(2) {
		t.Fatalf("start: radio 1 %v, radio 2 %v", st.Running(1), st.Running(2))
	}
	st.SetRunning(2, true)
	st.SetRunning(1, false)
	if st.Running(1) || !st.Running(2) {
		t.Errorf("after switching both: radio 1 %v, radio 2 %v", st.Running(1), st.Running(2))
	}
}

// TestTransverterOffset checks that the log takes a radio's frequency
// with its transverter offset, and that QSY tunes the radio to the
// frequency less it.
func TestTransverterOffset(t *testing.T) {
	st, fakes := twoRadios(t)
	st.Settings.Radios[0].TransverterOffsetKHz = 130000 // 14.2 MHz IF for 144.2
	if e := st.entryFreq(Entry{Radio: 1}); e.FreqKHz != 144200 {
		t.Errorf("logged on %.1f kHz, want 144200", e.FreqKHz)
	}
	if e := st.entryFreq(Entry{Radio: 2}); e.FreqKHz != 7010 {
		t.Errorf("radio 2 has no offset, yet logged on %.1f kHz", e.FreqKHz)
	}
	if err := st.QSY(1, 144250, ""); err != nil {
		t.Fatal(err)
	}
	if got := waitSent(t, fakes[0], 1); !slices.Equal(got, []string{"FA14250000;"}) {
		t.Errorf("radio 1 got %q, want the IF", got)
	}
}

// TestRadioPlaceholders: {radio} is the entry line's radio and
// {otherfreq} the other line's frequency.
func TestRadioPlaceholders(t *testing.T) {
	st, _ := twoRadios(t)
	for _, c := range []struct {
		n          int
		radio, khz string
	}{{1, "1", "7010.0"}, {2, "2", "14200.0"}} {
		other := st.otherRadio(c.n)
		if v, ok := other("otherfreq"); !ok || v != c.khz {
			t.Errorf("line %d: {otherfreq} %q, want %q", c.n, v, c.khz)
		}
		if _, ok := other("radio"); ok {
			t.Errorf("line %d: the station resolves {radio}", c.n)
		}
	}
	st.Settings.SO2R.Setup = config.SetupSO1R
	if v, ok := st.otherRadio(1)("otherfreq"); !ok || v != "" {
		t.Errorf("one line: {otherfreq} %q", v)
	}
}
