package keyer

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/radio"
)

func TestParisTiming(t *testing.T) {
	// "PARIS " is 50 dit units long.
	tm := Timing{WPM: 20}
	if got, want := Duration("PARIS ", tm), 50*tm.DitLength(); got != want {
		t.Errorf("PARIS = %v, want %v", got, want)
	}
	if !Encodable("CQ TEST K1XM/P") || Encodable("Ä") {
		t.Error("Encodable")
	}
}

func TestSplitSpeed(t *testing.T) {
	runs := splitSpeed("5NN ++14--TU")
	if len(runs) != 3 || runs[1].delta != 2 || runs[1].text != "14" || runs[2].delta != 0 {
		t.Errorf("%+v", runs)
	}
	_ = time.Second
}

// fakeCAT records the CAT CW calls; without cw it answers speed and stop
// with radio.ErrNotSupported, as a radio that is not a CWController.
type fakeCAT struct {
	cw    bool
	calls []string
}

func (f *fakeCAT) SendCW(text string) error { f.calls = append(f.calls, "send "+text); return nil }

func (f *fakeCAT) SetCWSpeed(wpm int) error {
	if !f.cw {
		return radio.ErrNotSupported
	}
	f.calls = append(f.calls, fmt.Sprint("speed ", wpm))
	return nil
}

func (f *fakeCAT) StopCW() error {
	if !f.cw {
		return radio.ErrNotSupported
	}
	f.calls = append(f.calls, "stop")
	return nil
}

// TestCATKeyer checks that speed and Esc reach a radio that can take them,
// and are no error for one that cannot.
func TestCATKeyer(t *testing.T) {
	for _, cw := range []bool{true, false} {
		f := &fakeCAT{cw: cw}
		k := NewCATKeyer(f, 25)
		if err := k.SetSpeed(30); err != nil {
			t.Fatal(err)
		}
		if err := k.Send("CQ TEST"); err != nil || !k.Busy() {
			t.Fatalf("send: %v busy %v", err, k.Busy())
		}
		if err := k.Abort(); err != nil || k.Busy() {
			t.Fatalf("abort: %v busy %v", err, k.Busy())
		}
		want := []string{"send CQ TEST"}
		if cw {
			want = []string{"speed 30", "send CQ TEST", "stop"}
		}
		if !slices.Equal(f.calls, want) || k.Speed() != 30 {
			t.Errorf("cw %v: calls %q speed %d", cw, f.calls, k.Speed())
		}
	}
}
