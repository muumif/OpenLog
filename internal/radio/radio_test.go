package radio

import (
	"bytes"
	"context"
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

func TestIcomBCD(t *testing.T) {
	b := BCD(14025300)
	if !bytes.Equal(b, []byte{0x00, 0x53, 0x02, 0x14, 0x00}) || FromBCD(b) != 14025300 {
		t.Errorf("% x", b)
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
