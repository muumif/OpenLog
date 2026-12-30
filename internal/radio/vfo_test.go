package radio

import (
	"bytes"
	"errors"
	"testing"

	"github.com/muumif/openlog/internal/transport"
)

// kenwoodIF is an IF answer: freqHz on the receiving VFO vfo ('0' A,
// '1' B), split '0' or '1', in CW.
func kenwoodIF(freqHz int64, vfo, split byte) []byte {
	a := []byte("00000000000     +000000000030000000")
	copy(a, []byte(fmtFreq(freqHz)))
	a[28], a[30] = vfo, split
	return append([]byte("IF"), a...)
}

func fmtFreq(hz int64) string {
	b := []byte("00000000000")
	for i := len(b) - 1; hz > 0; i-- {
		b[i] = byte('0' + hz%10)
		hz /= 10
	}
	return string(b)
}

// TestKenwoodVFOs: IF gives the receiving VFO's frequency, so with VFO
// B receiving it is B's; FA and FB stay A's and B's.
func TestKenwoodVFOs(t *testing.T) {
	k := NewKenwood("TS-590S")
	var s State
	k.Decode([]byte("FA00014025000"), &s)
	k.Decode([]byte("FB00014040000"), &s)
	k.Decode(kenwoodIF(14040000, '1', '0'), &s)
	if s.FreqA != 14025000 || s.FreqB != 14040000 || s.ActiveVFO != 1 || s.Freq(s.ActiveVFO) != 14040000 || s.TXVFO() != 1 {
		t.Errorf("receiving on B: %+v", s)
	}
	// Receiving on B, transmitting on A.
	k.Decode(kenwoodIF(14040000, '1', '1'), &s)
	if s.TXVFO() != 0 || s.TXFreq() != 14025000 {
		t.Errorf("split from B: %+v", s)
	}
	k.Decode(kenwoodIF(14025000, '0', '1'), &s)
	if s.ActiveVFO != 0 || s.TXVFO() != 1 || s.TXFreq() != 14040000 {
		t.Errorf("split from A: %+v", s)
	}
	if got := string(k.SelectVFO(1, 0, true)); got != "FR1;FT0;" {
		t.Errorf("Kenwood select %q", got)
	}
	if got := string(NewElecraft("Elecraft K3").SelectVFO(0, 1, true)); got != "FR0;FT1;SB1;" {
		t.Errorf("Elecraft select %q", got)
	}
}

// TestYaesuVFOs: VS is the receiving VFO, FT the transmitting one.
func TestYaesuVFOs(t *testing.T) {
	y := NewYaesuCAT("FTDX101D")
	var s State
	for _, f := range []string{"FA014025000", "FB014040000", "VS1", "FT1"} {
		y.Decode([]byte(f), &s)
	}
	if s.ActiveVFO != 1 || s.Split || s.Freq(s.ActiveVFO) != 14040000 || s.TXFreq() != 14040000 {
		t.Errorf("on B: %+v", s)
	}
	y.Decode([]byte("VS0"), &s)
	y.Decode([]byte("FT1"), &s)
	if !s.Split || s.TXFreq() != 14040000 || s.Freq(s.ActiveVFO) != 14025000 {
		t.Errorf("split: %+v", s)
	}
	if got := string(y.SelectVFO(1, 1, false)); got != "VS1;FT3;" {
		t.Errorf("select %q", got)
	}
}

// TestIcomVFOs: Icom reads the selected and the unselected VFO; after
// selecting B the selected one is B.
func TestIcomVFOs(t *testing.T) {
	c := NewIcom("IC-7610", 0x98)
	reply := func(payload ...byte) []byte {
		return append(append([]byte{0xFE, 0xFE, 0xE0, 0x98}, payload...), 0xFD)
	}
	var s State
	c.Decode(reply(append([]byte{0x03}, BCD(14025000)...)...), &s)
	c.Decode(reply(append([]byte{0x25, 0x01}, BCD(14040000)...)...), &s)
	if s.FreqA != 14025000 || s.FreqB != 14040000 || s.ActiveVFO != 0 {
		t.Errorf("on A: %+v", s)
	}
	sel := c.SelectVFO(1, 0, true)
	want := append(append(c.frame(0x07, 0x01), c.frame(0x0F, 0x01)...), c.frame(0x07, 0xC1)...)
	if !bytes.Equal(sel, want) {
		t.Errorf("select % X, want % X", sel, want)
	}
	c.Decode(reply(append([]byte{0x03}, BCD(14041000)...)...), &s)
	c.Decode(reply(append([]byte{0x25, 0x01}, BCD(14025000)...)...), &s)
	c.Decode(reply(0x0F, 0x01), &s)
	if s.FreqA != 14025000 || s.FreqB != 14041000 || s.ActiveVFO != 1 || s.TXVFO() != 0 {
		t.Errorf("on B: %+v", s)
	}
	// VFO B is now the selected one: tuning it is the operating frequency.
	if got, want := c.SetFreq(1, 14042000), c.frame(append([]byte{0x05}, BCD(14042000)...)...); !bytes.Equal(got, want) {
		t.Errorf("tune B % X", got)
	}
	if got := c.SetSplit(true); !bytes.Equal(got, c.frame(0x0F, 0x01)) {
		t.Errorf("split % X", got)
	}
	// Only what changed goes out again: the transmitting VFO (split),
	// then dual watch.
	if got := c.SelectVFO(1, 1, true); !bytes.Equal(got, c.frame(0x0F, 0x00)) {
		t.Errorf("transmit on B % X, want split off alone", got)
	}
	if got := c.SelectVFO(1, 1, false); !bytes.Equal(got, c.frame(0x07, 0xC0)) {
		t.Errorf("stereo off % X, want dual watch off alone", got)
	}
	if got := c.SelectVFO(1, 1, false); len(got) != 0 {
		t.Errorf("nothing changed, sent % X", got)
	}
}

// TestSelectVFOFallback: a codec without VFO selection transmits on B
// with split and cannot receive on B.
func TestSelectVFOFallback(t *testing.T) {
	a, b := transport.Pipe()
	defer b.Close()
	got := make(chan []byte, 2)
	go func() {
		for {
			buf := make([]byte, 5)
			n, err := b.Read(buf)
			if err != nil {
				return
			}
			got <- buf[:n]
		}
	}()
	r := New(&YaesuLegacy{Family: "FT-817"}, a, 0)
	if err := r.SelectVFO(0, 1, false); err != nil {
		t.Fatal(err)
	}
	if f := <-got; !bytes.Equal(f, []byte{0, 0, 0, 0, 0x02}) {
		t.Errorf("split on % X", f)
	}
	if err := r.SelectVFO(1, 1, false); !errors.Is(err, ErrNotSupported) {
		t.Errorf("receive on B: %v", err)
	}
}
