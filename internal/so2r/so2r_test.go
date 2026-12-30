package so2r

import (
	"fmt"
	"slices"
	"testing"
)

// recBox records what a controller is told.
type recBox struct{ got []string }

func (b *recBox) SetTX(n int) error    { b.got = append(b.got, fmt.Sprintf("TX%d", n)); return nil }
func (b *recBox) SetRX(m RXMode) error { b.got = append(b.got, fmt.Sprintf("RX%d", m)); return nil }
func (b *recBox) SetAux(n, value int) error {
	b.got = append(b.got, fmt.Sprintf("AUX%d%d", n, value))
	return nil
}
func (b *recBox) Name() string { return "rec" }
func (b *recBox) Close() error { return nil }

// TestBandOutputs: a radio's band output goes to the controller when the
// band changes, and again when the controller is synced.
func TestBandOutputs(t *testing.T) {
	box := &recBox{}
	s := NewState(box)
	s.SetBand(1, "20")
	s.SetBand(1, "20")
	s.SetBand(2, "40")
	s.SetBand(2, "60") // no code: 0
	s.Sync()
	want := []string{"AUX15", "AUX23", "AUX20", "TX1", "RX0", "AUX15"}
	if !slices.Equal(box.got, want) {
		t.Errorf("got %q, want %q", box.got, want)
	}
	if BandCode("160") != 1 || BandCode("6") != 10 || BandCode("2") != 0 {
		t.Error("band codes")
	}
	var none *State
	if err := none.SetBand(1, "20"); err != nil {
		t.Error(err)
	}
}

// TestSetController checks that a controller given to a state in use
// gets the whole focus and the band outputs on Sync, and the changes
// after it.
func TestSetController(t *testing.T) {
	s := NewState(nil)
	s.SetBand(1, "20") // a radio answered before the controller opened
	box := &recBox{}
	s.SetController(box)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	s.SetTX(2)
	if want := []string{"TX1", "RX0", "AUX15", "TX2"}; !slices.Equal(box.got, want) {
		t.Errorf("controller got %q, want %q", box.got, want)
	}
}
