package radio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/transport"
)

func TestKenwoodIF(t *testing.T) {
	k := NewKenwood("TS-590S")
	var s State
	// IF + freq(11) + step(5) + rit(5) + rit on + xit + bank + mem(2) + tx + mode + vfo + scan + split ...
	k.Decode([]byte("IF00014025000     +000000000030000000"), &s)
	if s.FreqA != 14025000 || s.Mode != CW || s.TX || s.Split {
		t.Errorf("%+v", s)
	}
	if got := string(k.SetFreq(0, 7012345)); got != "FA00007012345;" {
		t.Error(got)
	}
}

func TestYaesu(t *testing.T) {
	y := NewYaesuCAT("FTDX101D")
	var s State
	y.Decode([]byte("FA014074000"), &s)
	y.Decode([]byte("MD03"), &s)
	if s.FreqA != 14074000 || s.Mode != CW {
		t.Errorf("%+v", s)
	}
}

// TestYaesuDigits checks the FA width per model and the serial defaults
// the Yaesu models carry (factory 4800 baud, CAT RTS on).
func TestYaesuDigits(t *testing.T) {
	for _, tc := range []struct{ model, want string }{
		{"Yaesu FTDX5000", "FA14025000;"},
		{"Yaesu FT-2000", "FA14025000;"},
		{"Yaesu FTDX101D", "FA014025000;"},
		{"Yaesu FT-991", "FA014025000;"},
	} {
		m, ok := Lookup(tc.model)
		if !ok {
			t.Fatalf("%s not in registry", tc.model)
		}
		if got := string(m.New().SetFreq(0, 14025000)); got != tc.want {
			t.Errorf("%s: SetFreq = %q, want %q", tc.model, got, tc.want)
		}
		if m.Baud != 4800 || !m.RTS {
			t.Errorf("%s: Baud %d RTS %v", tc.model, m.Baud, m.RTS)
		}
	}
	y := NewYaesuCAT8("FTDX5000")
	var s State
	y.Decode([]byte("FA07012345"), &s)
	if s.FreqA != 7012345 {
		t.Errorf("%+v", s)
	}
}

// TestRadioClose checks that Close ends Run and closes the port, so the
// same port can be opened again.
func TestRadioClose(t *testing.T) {
	a, b := transport.Pipe()
	defer b.Close()
	go func() { // the "radio": swallow the polls
		buf := make([]byte, 64)
		for {
			if _, err := b.Read(buf); err != nil {
				return
			}
		}
	}()
	r := New(NewYaesuCAT8("FTDX5000"), a, 10*time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- r.Run(context.Background()) }()
	time.Sleep(30 * time.Millisecond)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r.Close() // a second Close is harmless
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run still running after Close")
	}
	if _, err := a.Write([]byte("FA;")); err == nil {
		t.Error("port still open after Close")
	}
}

// fakeCIV plays a half-duplex CI-V radio at addr on p: it echoes each
// command, answers it after a delay, and drops it when another byte comes
// in before it has answered (a collision), as an IC-9700 on USB does.
func fakeCIV(p transport.Port, addr byte, hz float64) {
	p.SetReadTimeout(5 * time.Millisecond)
	codec := NewIcom("fake", addr)
	var buf []byte
	tmp := make([]byte, 64)
	for {
		n, err := p.Read(tmp)
		if err != nil {
			return
		}
		buf = append(buf, tmp[:n]...)
		frames, rest := codec.Split(buf)
		buf = append(buf[:0], rest...)
		for i, f := range frames {
			p.Write(f) // echo
			if i < len(frames)-1 {
				continue // the next frame was already here: collision
			}
			busy := time.Now().Add(15 * time.Millisecond)
			collided := false
			for time.Now().Before(busy) {
				if n, _ := p.Read(tmp); n > 0 {
					buf = append(buf, tmp[:n]...)
					collided = true
				}
			}
			if collided {
				continue
			}
			var reply []byte
			switch f[4] {
			case 0x03:
				reply = append([]byte{0x03}, BCD(hz)...)
			case 0x04:
				reply = []byte{0x04, 0x03, 0x01} // CW
			default:
				reply = []byte{0xFA} // NG
			}
			p.Write(append(append([]byte{0xFE, 0xFE, 0xE0, addr}, reply...), 0xFD))
		}
	}
}

// TestIcomHalfDuplex checks that CI-V polls go one at a time, so a radio
// that drops colliding commands still reports frequency and mode.
func TestIcomHalfDuplex(t *testing.T) {
	a, b := transport.Pipe()
	defer b.Close()
	go fakeCIV(b, 0xA2, 144065000)
	r := New(NewIcom("IC-9700", 0xA2), a, 50*time.Millisecond)
	defer r.Close()
	go r.Run(context.Background())
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := r.State(); s.FreqA == 144065000 && s.Mode == CW {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no frequency/mode from the half-duplex radio: %+v", r.State())
}

// TestIcomSplitPieces feeds the CI-V splitter replies cut between reads as
// a real IC-7600 delivered them on Windows: the first FE of a frame alone.
func TestIcomSplitPieces(t *testing.T) {
	echo := []byte{0xFE, 0xFE, 0x7A, 0xE0, 0x03, 0xFD}
	reply := []byte{0xFE, 0xFE, 0xE0, 0x7A, 0x03, 0x50, 0x29, 0x10, 0x07, 0x00, 0xFD}
	whole := append(slices.Clone(echo), reply...)
	tests := []struct {
		name   string
		pieces [][]byte
	}{
		{"IC-7600 on Windows", [][]byte{{0xFE}, echo[1:], {0xFE}, reply[1:]}},
		{"one read", [][]byte{whole}},
		{"a byte at a time", func() (p [][]byte) {
			for _, b := range whole {
				p = append(p, []byte{b})
			}
			return
		}()},
		{"cut after the first FE of the reply", [][]byte{append(slices.Clone(echo), 0xFE), reply[1:]}},
		{"noise before", [][]byte{{0x00, 0x13}, {0xFE}, echo[1:], reply}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codec := NewIcom("Icom IC-7600", 0x7A)
			var buf []byte
			var got [][]byte
			for _, p := range tt.pieces {
				buf = append(buf, p...)
				frames, rest := codec.Split(buf)
				buf = append(buf[:0], rest...)
				got = append(got, frames...)
			}
			if want := [][]byte{echo, reply}; !slices.EqualFunc(got, want, bytes.Equal) {
				t.Fatalf("frames % X, want % X", got, want)
			}
			var s State
			for _, f := range got {
				codec.Decode(f, &s)
			}
			if s.FreqA != 7102950 {
				t.Errorf("FreqA %.0f, want 7102950", s.FreqA)
			}
		})
	}
}

// TestIcomCW checks the keyer speed (0x14 0x0C, 6–48 WPM over 0–255 in
// BCD) and stop (0x17 0xFF) frames.
func TestIcomCW(t *testing.T) {
	c := NewIcom("IC-9700", 0xA2)
	for _, tc := range []struct {
		wpm  int
		want string
	}{
		{6, "fe fe a2 e0 14 0c 00 00 fd"},
		{20, "fe fe a2 e0 14 0c 00 85 fd"},
		{27, "fe fe a2 e0 14 0c 01 28 fd"},
		{48, "fe fe a2 e0 14 0c 02 55 fd"},
		{60, "fe fe a2 e0 14 0c 02 55 fd"}, // clamped
	} {
		if got := fmt.Sprintf("% x", c.SetCWSpeed(tc.wpm)); got != tc.want {
			t.Errorf("%d WPM: %s, want %s", tc.wpm, got, tc.want)
		}
	}
	if got := fmt.Sprintf("% x", c.StopCW()); got != "fe fe a2 e0 17 ff fd" {
		t.Errorf("stop: %s", got)
	}
	if _, ok := Codec(NewYaesuCAT("FTDX101D")).(CWController); ok {
		t.Error("Yaesu speed/stop not checked yet (see CWController TODO)")
	}
}

func TestIcomBCD(t *testing.T) {
	b := BCD(14025300)
	if !bytes.Equal(b, []byte{0x00, 0x53, 0x02, 0x14, 0x00}) || FromBCD(b) != 14025300 {
		t.Errorf("% x", b)
	}
	// The older Yaesu CAT: 10 Hz units, highest digits first.
	if y := bigBCD(14025300); !bytes.Equal(y, []byte{0x01, 0x40, 0x25, 0x30}) || fromBigBCD(y) != 14025300 {
		t.Errorf("big-endian % x", y)
	}
	c := NewIcom("IC-7300", 0x94)
	var s State
	c.Decode(append([]byte{0xFE, 0xFE, 0xE0, 0x94, 0x03}, append(b, 0xFD)...), &s)
	if s.FreqA != 14025300 {
		t.Errorf("%+v", s)
	}
}

// TestIcomProbe checks that optional queries are asked one at a time and
// kept when answered or dropped after probeLimit unanswered polls.
func TestIcomProbe(t *testing.T) {
	c := NewIcom("IC-7300", 0x94)
	cmds := func() (out []string) {
		for _, f := range c.Poll() {
			out = append(out, fmt.Sprintf("% x", f[4:len(f)-1]))
		}
		return out
	}
	if got := cmds(); !slices.Equal(got, []string{"03", "04", "25 01"}) {
		t.Fatalf("first poll %q", got)
	}
	// the radio answers 0x25: kept, and the split query is probed next
	var s State
	c.Decode([]byte{0xFE, 0xFE, 0xE0, 0x94, 0x25, 0x01, 0x00, 0x00, 0x05, 0x07, 0x00, 0xFD}, &s)
	if s.FreqB != 7050000 || !c.supports(optVFO) {
		t.Fatalf("0x25 reply: %+v", s)
	}
	if got := cmds(); !slices.Equal(got, []string{"03", "04", "25 01", "0f"}) {
		t.Fatalf("second poll %q", got)
	}
	// split never answered: dropped after probeLimit polls, then TX is probed
	cmds()
	cmds()
	if got := cmds(); !slices.Equal(got, []string{"03", "04", "25 01", "1c 00"}) {
		t.Fatalf("after split probes %q", got)
	}
	if c.SetFreq(1, 7050000)[4] != 0x25 || NewIcom("IC-735", 0x04).SetFreq(1, 7050000)[4] != 0x05 {
		t.Error("VFO B uses 0x25 only once the radio has answered it")
	}
}

func TestSessionOverPipe(t *testing.T) {
	a, b := transport.Pipe()
	r := New(NewKenwood("sim"), a, 20*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go r.Run(ctx)
	// simulated radio: answer every poll
	go func() {
		buf := make([]byte, 64)
		for ctx.Err() == nil {
			n, _ := b.Read(buf)
			if bytes.Contains(buf[:n], []byte("IF;")) {
				b.Write([]byte("IF00007012000     +000000000020000000;"))
			}
		}
	}()
	ch := r.Subscribe()
	select {
	case st := <-ch:
		if st.FreqA != 7012000 || st.Mode != USB {
			t.Errorf("%+v", st)
		}
	case <-ctx.Done():
		t.Fatal("no state update")
	}
}

func TestKenwoodShortIF(t *testing.T) {
	k := NewKenwood("TS-590S")
	var s State
	k.Decode([]byte("IF"+strings.Repeat("0", 30)), &s) // 30 bytes after IF: too short, must not panic
	if s.FreqA != 0 {
		t.Errorf("short IF decoded: %+v", s)
	}
}

// TestSharedModeCodes checks that codes two modes share always decode to
// the same mode.
func TestSharedModeCodes(t *testing.T) {
	for i := 0; i < 50; i++ {
		var s State
		NewKenwood("TS-590S").Decode([]byte("MD9"), &s)
		if s.Mode != Data {
			t.Fatalf("MD9 = %s", s.Mode)
		}
		(&YaesuLegacy{}).Decode([]byte{0x01, 0x40, 0x25, 0x00, 0x0A}, &s)
		if s.Mode != Data {
			t.Fatalf("legacy 0x0A = %s", s.Mode)
		}
	}
	if c, ok := kenwoodModes.code(RTTYR); !ok || c != "9" {
		t.Errorf("RTTY-R encodes as %q", c)
	}
}

// TestDataMode checks the commands that put a sideband in data mode and
// back: Icom's 06 + 1A 06, Yaesu's DATA-L/DATA-U modes, Kenwood's DA.
func TestDataMode(t *testing.T) {
	icom := NewIcom("IC-7600", 0x7A)
	for _, tc := range []struct {
		codec    DataModer
		sideband Mode
		on       bool
		want     string
	}{
		{icom, USB, true, "fe fe 7a e0 06 01 fd fe fe 7a e0 1a 06 01 01 fd"},
		{icom, LSB, true, "fe fe 7a e0 06 00 fd fe fe 7a e0 1a 06 01 01 fd"},
		{icom, USB, false, "fe fe 7a e0 06 01 fd fe fe 7a e0 1a 06 00 00 fd"},
		{NewYaesuCAT8("FTDX5000"), USB, true, "MD0C;"},
		{NewYaesuCAT8("FTDX5000"), LSB, true, "MD08;"},
		{NewYaesuCAT8("FTDX5000"), USB, false, "MD02;"},
		{NewKenwood("TS-590"), USB, true, "MD2;DA1;"},
		{NewKenwood("TS-590"), LSB, false, "MD1;DA0;"},
	} {
		b := tc.codec.SetDataMode(tc.sideband, tc.on)
		got := string(b)
		if _, ok := tc.codec.(*Icom); ok {
			got = fmt.Sprintf("% x", b)
		}
		if got != tc.want {
			t.Errorf("%T %s data %v: %q, want %q", tc.codec, tc.sideband, tc.on, got, tc.want)
		}
	}
	if icom.SetDataMode(CW, true) != nil || NewYaesuCAT("FT-991").SetDataMode(AM, true) != nil {
		t.Error("data mode for a mode that is not a sideband")
	}
	r := New(&YaesuLegacy{Family: "FT-817"}, nil, 0)
	if err := r.SetDataMode(USB, true); !errors.Is(err, ErrNotSupported) {
		t.Errorf("FT-817 data mode: %v, want ErrNotSupported", err)
	}
}
