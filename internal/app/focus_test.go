package app

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/so2r"
	"github.com/muumif/openlog/internal/transport"
)

// fakeBox records what an SO2R controller is told, as OTRSP commands.
type fakeBox struct {
	mu   sync.Mutex
	cmds []string
}

func (b *fakeBox) add(s string) error {
	b.mu.Lock()
	b.cmds = append(b.cmds, s)
	b.mu.Unlock()
	return nil
}
func (b *fakeBox) SetTX(n int) error { return b.add(map[int]string{1: "TX1", 2: "TX2"}[n]) }
func (b *fakeBox) SetRX(m so2r.RXMode) error {
	return b.add(map[so2r.RXMode]string{so2r.RX1: "RX1", so2r.RX2: "RX2", so2r.Stereo1: "RX1S", so2r.Stereo2: "RX2S"}[m])
}
func (b *fakeBox) SetAux(radio, value int) error { return nil }
func (b *fakeBox) Name() string                  { return "fake" }
func (b *fakeBox) Close() error                  { return nil }

// take returns the commands since the last take.
func (b *fakeBox) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.cmds
	b.cmds = nil
	return out
}

// fakeKeyer is busy until a set time and counts its aborts.
type fakeKeyer struct {
	mu     sync.Mutex
	until  time.Time
	aborts int
}

func (k *fakeKeyer) Send(string) error { return nil }
func (k *fakeKeyer) Abort() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.aborts++
	k.until = time.Time{}
	return nil
}
func (k *fakeKeyer) SetSpeed(int) error { return nil }
func (k *fakeKeyer) Speed() int         { return 25 }
func (k *fakeKeyer) Busy() bool         { k.mu.Lock(); defer k.mu.Unlock(); return time.Now().Before(k.until) }
func (k *fakeKeyer) Close() error       { return nil }
func (k *fakeKeyer) busyFor(d time.Duration) {
	k.mu.Lock()
	k.until = time.Now().Add(d)
	k.mu.Unlock()
}

// so2rStation is a station in setup with an SO2R box and a keyer.
func so2rStation(t *testing.T, setup string) (*Station, *fakeBox, *fakeKeyer) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	box, k := &fakeBox{}, &fakeKeyer{}
	st := &Station{SO2R: so2r.NewState(box), Keyer: k, ctx: ctx}
	st.Settings.SO2R.Setup = setup
	return st, box, k
}

// TestFocus checks the keyboard, transmit and receive focus: the audio
// follows the keyboard, stereo stays, TX moves on its own and stops a
// message going out on the other radio, and with one radio nothing moves.
func TestFocus(t *testing.T) {
	st, box, k := so2rStation(t, config.SetupSO2R)
	if st.Lines() != 2 {
		t.Fatalf("SO2R has %d lines", st.Lines())
	}
	steps := []struct {
		name string
		do   func() error
		cmds []string
		want so2r.Focus
	}{
		{"line 2", func() error { return st.FocusLine(2) }, []string{"RX2"}, so2r.Focus{Line: 2, TX: 1, RX: 2}},
		{"line 2 again", func() error { return st.FocusLine(2) }, nil, so2r.Focus{Line: 2, TX: 1, RX: 2}},
		{"stereo", st.ToggleStereo, []string{"RX2S"}, so2r.Focus{Line: 2, TX: 1, RX: 2, Stereo: true}},
		{"swap line", st.SwapLine, []string{"RX1S"}, so2r.Focus{Line: 1, TX: 1, RX: 1, Stereo: true}},
		{"swap TX", st.SwapTX, []string{"TX2"}, so2r.Focus{Line: 1, TX: 2, RX: 1, Stereo: true}},
		{"TX on 2 again", func() error { return st.transmitOn(2) }, nil, so2r.Focus{Line: 1, TX: 2, RX: 1, Stereo: true}},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if got := box.take(); !slices.Equal(got, s.cmds) {
			t.Errorf("%s: box told %q, want %q", s.name, got, s.cmds)
		}
		if got := st.Focus(); got != s.want {
			t.Errorf("%s: focus %+v, want %+v", s.name, got, s.want)
		}
	}
	if k.aborts != 0 {
		t.Errorf("idle keyer aborted %d times", k.aborts)
	}
	k.busyFor(time.Minute)
	st.transmitOn(1)
	if k.aborts != 1 || st.Focus().TX != 1 {
		t.Errorf("TX moved while sending: %d aborts, TX %d", k.aborts, st.Focus().TX)
	}

	one, box1, _ := so2rStation(t, config.SetupSO1R)
	one.FocusLine(2)
	one.SwapTX()
	one.ToggleStereo()
	one.transmitOn(2)
	if got := box1.take(); len(got) != 0 || one.Focus() != (so2r.Focus{Line: 1, TX: 1, RX: 1}) {
		t.Errorf("SO1R moved: %q, %+v", got, one.Focus())
	}
}

// TestListenOther checks that with the setting on, the audio goes to the
// other radio while a message goes out and comes back to the focused
// line after it, and that without the setting it stays.
func TestListenOther(t *testing.T) {
	st, box, k := so2rStation(t, config.SetupSO2R)
	st.Settings.SO2R.ListenOther = true
	k.busyFor(200 * time.Millisecond)
	st.listenOther(1)
	if got := box.take(); !slices.Equal(got, []string{"RX2"}) {
		t.Fatalf("while sending: %q", got)
	}
	for deadline := time.Now().Add(2 * time.Second); st.Focus().RX != 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the audio did not come back")
		}
	}
	if got := box.take(); !slices.Equal(got, []string{"RX1"}) {
		t.Errorf("after the message: %q", got)
	}

	st.Settings.SO2R.ListenOther = false
	k.busyFor(100 * time.Millisecond)
	st.listenOther(1)
	if got := box.take(); len(got) != 0 {
		t.Errorf("setting off: %q", got)
	}
}

// TestSerialHeld checks that a serial number one entry line has sent is
// not given to the other line before it is logged, in whichever order the
// two QSOs are logged.
func TestSerialHeld(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "s.opl"), "CQWPX", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st, _, _ := so2rStation(t, config.SetupSO2R)
	st.Session = s
	st.Keyer = nil // SendMessage holds the number, then finds no keyer

	e1 := Entry{Call: "OH2BH", RST: "599", RSTRcvd: "599", Rcvd: "12", FreqKHz: 14025, Mode: "CW", Radio: 1}
	e1.Sent = st.SerialFor(e1)
	st.SendMessage("2", e1)
	e2 := Entry{Call: "DL1ABC", RST: "599", RSTRcvd: "599", Rcvd: "7", FreqKHz: 7025, Mode: "CW", Radio: 2}
	e2.Sent = st.SerialFor(e2)
	if e1.Sent.Nr != 1 || e2.Sent.Nr != 2 {
		t.Fatalf("line 1 sent %d, line 2 %d; want 1 and 2", e1.Sent.Nr, e2.Sent.Nr)
	}
	st.SendMessage("2", e2)
	if got := st.SerialFor(e1); got != e1.Sent {
		t.Errorf("line 1's own number changed to %d", got.Nr)
	}
	for _, e := range []Entry{e2, e1} {
		q, err := st.LogEntry(e)
		if err != nil {
			t.Fatal(err)
		}
		if q.Nr != e.Sent.Nr {
			t.Errorf("%s logged with %d, sent %d", e.Call, q.Nr, e.Sent.Nr)
		}
	}
	if n := st.SerialFor(Entry{Call: "K1AR", FreqKHz: 14025, Mode: "CW", Radio: 1}).Nr; n != 3 {
		t.Errorf("next number %d, want 3", n)
	}
}

// TestSerialReleased checks that the number a wiped entry line held is
// given again, and that a number is held as soon as it is picked.
func TestSerialReleased(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "s.opl"), "CQWPX", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st, _, _ := so2rStation(t, config.SetupSO2R)
	st.Session = s

	e1 := Entry{Call: "OH2BH", FreqKHz: 14025, Mode: "CW", Radio: 1}
	e1.Sent = st.SerialFor(e1)
	st.HoldSerial(e1) // picked, not sent yet
	e2 := Entry{Call: "DL1ABC", FreqKHz: 7025, Mode: "CW", Radio: 2}
	if n := st.SerialFor(e2).Nr; n != e1.Sent.Nr+1 {
		t.Fatalf("line 2 got %d while line 1 holds %d", n, e1.Sent.Nr)
	}
	st.ReleaseSerial(1) // line 1 wiped
	if n := st.SerialFor(e2).Nr; n != e1.Sent.Nr {
		t.Errorf("line 2 got %d after line 1 let %d go", n, e1.Sent.Nr)
	}
}

// TestSO2V checks that in SO2V the second entry line is radio 1's VFO B:
// its frequency, its tuning and its status, that transmitting on it
// selects VFO B to transmit, and that the focus selects the VFO heard.
func TestSO2V(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, b := transport.Pipe()
	defer b.Close()
	fake := &fakeYaesu{freq: "14025000", freqB: "14030000", mode: "3"}
	go fake.run(b)
	r := radio.New(radio.NewYaesuCAT8("FTDX101"), a, 10*time.Millisecond)
	go r.Run(ctx)
	for deadline := time.Now().Add(2 * time.Second); r.State().FreqB == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the fake radio does not say its VFO B")
		}
	}
	st := &Station{ctx: ctx}
	st.Radios[0] = r
	st.SO2R = so2r.NewState(&vfoSwitch{r: r})
	st.Settings.SO2R.Setup = config.SetupSO2V
	if e := st.entryFreq(Entry{Radio: 2}); e.FreqKHz != 14030 {
		t.Errorf("line 2 on %.1f kHz, want VFO B's 14030", e.FreqKHz)
	}
	if e := st.entryFreq(Entry{Radio: 1}); e.FreqKHz != 14025 {
		t.Errorf("line 1 on %.1f kHz, want VFO A's 14025", e.FreqKHz)
	}
	st.QSY(2, 14035, "")
	st.transmitOn(2)
	st.transmitOn(1)
	st.FocusLine(2)
	want := []string{"FB14035000;", "VS0;", "FT3;", "VS0;", "FT2;", "VS1;", "FT2;"}
	if got := waitSent(t, fake, len(want)); !slices.Equal(got, want) {
		t.Errorf("radio got %q, want %q", got, want)
	}

	rs := st.lineStatuses(0, radio.State{FreqA: 14025000, FreqB: 14030000, Split: true, TX: true, Mode: radio.CW}, 0)
	if len(rs) != 2 || rs[0].Radio != 1 || rs[0].State.TX || rs[1].Radio != 2 || !rs[1].State.TX ||
		rs[1].State.FreqA != 14030000 || rs[1].Band != "20" || rs[0].State.Split {
		t.Errorf("statuses %+v", rs)
	}
	// Receiving on B and transmitting on it; VFO A keeps the mode it had.
	rs = st.lineStatuses(0, radio.State{FreqA: 14025000, FreqB: 14030000, ActiveVFO: 1, TX: true, Mode: radio.USB}, 0)
	if rs[0].Mode != "CW" || rs[1].Mode != "SSB" || rs[0].State.TX || !rs[1].State.TX {
		t.Errorf("receiving on B: %+v", rs)
	}
}

// TestReceivingVFO: with one radio per entry line, the line follows the
// VFO the radio receives on.
func TestReceivingVFO(t *testing.T) {
	st := &Station{}
	rs := st.lineStatuses(0, radio.State{FreqA: 14025000, FreqB: 14030000, ActiveVFO: 1, Split: true, Mode: radio.CW}, 0)
	if s := rs[0].State; len(rs) != 1 || s.FreqA != 14030000 || s.FreqB != 14025000 || s.TXFreq() != 14025000 {
		t.Errorf("statuses %+v", rs)
	}
}
