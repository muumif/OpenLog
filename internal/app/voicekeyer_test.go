package app

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/transport"
)

// fakeYaesu plays a modern Yaesu on p: it answers FA; and MD0; with its
// frequency (14200000 Hz when freq is "") and mode, takes MD0x; as a mode
// change, and records every command other than the polls.
type fakeYaesu struct {
	mu    sync.Mutex
	freq  string // Hz, 8 digits
	freqB string // VFO B, Hz, 8 digits; "" does not answer FB;
	mode  string
	cmds  []string
}

func (f *fakeYaesu) run(p transport.Port) {
	buf := make([]byte, 256)
	var pending []byte
	for {
		n, err := p.Read(buf)
		if err != nil {
			return
		}
		pending = append(pending, buf[:n]...)
		for {
			i := bytes.IndexByte(pending, ';')
			if i < 0 {
				break
			}
			cmd := string(pending[:i+1])
			pending = pending[i+1:]
			f.mu.Lock()
			switch {
			case cmd == "FA;":
				freq := f.freq
				if freq == "" {
					freq = "14200000"
				}
				p.Write([]byte("FA" + freq + ";"))
			case cmd == "MD0;":
				p.Write([]byte("MD0" + f.mode + ";"))
			case cmd == "FB;":
				if f.freqB != "" {
					p.Write([]byte("FB" + f.freqB + ";"))
				}
			case cmd == "TX;" || cmd == "FT;" || cmd == "VS;":
			default:
				if len(cmd) == 5 && cmd[:3] == "MD0" {
					f.mode = cmd[3:4]
				}
				f.cmds = append(f.cmds, cmd)
			}
			f.mu.Unlock()
		}
	}
}

func (f *fakeYaesu) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cmds)
}

// TestVoiceDataMode checks the voice keyer's data mode: radio 1 goes from
// USB to DATA-U before PTT and back after it, a second message meanwhile
// does not switch again, and while in data mode the log still takes the
// radio's mode as USB. Without the setting only PTT is keyed.
func TestVoiceDataMode(t *testing.T) {
	a, b := transport.Pipe()
	defer b.Close()
	fake := &fakeYaesu{mode: "2"} // USB
	go fake.run(b)
	r := radio.New(radio.NewYaesuCAT8("FTDX5000"), a, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	waitMode := func(want radio.Mode) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); r.State().Mode != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("radio mode %q, want %q", r.State().Mode, want)
			}
		}
	}
	waitMode(radio.USB)

	st := &Station{}
	st.Radios[0] = r
	if err := st.voicePTT(true, true); err != nil {
		t.Fatal(err)
	}
	waitMode(radio.Data)
	if got := st.shownState(0, r.State()).Mode; got != radio.USB {
		t.Errorf("mode shown in data mode %q, want USB", got)
	}
	st.voicePTT(true, true) // the next message, started while one plays
	if err := st.voicePTT(false, true); err != nil {
		t.Fatal(err)
	}
	waitMode(radio.USB)
	if got, want := fake.sent(), []string{"MD0C;", "TX1;", "TX1;", "TX0;", "MD02;"}; !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}

	// The setting off: PTT only.
	before := len(fake.sent())
	st.voicePTT(true, false)
	st.voicePTT(false, false)
	if got := fake.sent()[before:]; !slices.Equal(got, []string{"TX1;", "TX0;"}) {
		t.Errorf("without data mode: %q", got)
	}
}
