// Package radio implements CAT control: a protocol-independent session
// that polls the transceiver, plus codecs for the common radio families
// (Kenwood/Elecraft/Flex/Yaesu ASCII, Icom CI-V, legacy Yaesu
// binary and TCI).
package radio

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/transport"
)

// Mode is a radio operating mode.
type Mode string

// Common modes.
const (
	CW    Mode = "CW"
	CWR   Mode = "CW-R"
	LSB   Mode = "LSB"
	USB   Mode = "USB"
	AM    Mode = "AM"
	FM    Mode = "FM"
	RTTY  Mode = "RTTY"
	RTTYR Mode = "RTTY-R"
	Data  Mode = "DATA"
	DataR Mode = "DATA-R"
)

// LogMode maps a radio mode to the logging mode (CW, SSB, RTTY, FM, AM, DIGI).
func (m Mode) LogMode() string {
	switch m {
	case CW, CWR:
		return "CW"
	case LSB, USB:
		return "SSB"
	case RTTY, RTTYR:
		return "RTTY"
	case Data, DataR:
		return "DIGI"
	}
	return string(m)
}

// State is the last known transceiver state.
type State struct {
	FreqA, FreqB float64 // Hz
	Mode         Mode
	Split        bool
	TX           bool
	RIT          bool
	RITOffset    int // Hz
	ActiveVFO    int // 0 = A, 1 = B
	Updated      time.Time
}

// TXFreq returns the transmit frequency.
func (s State) TXFreq() float64 {
	if s.Split {
		return s.FreqB
	}
	return s.FreqA
}

// Codec encodes commands and decodes replies for one radio family.
type Codec interface {
	// Name is a human readable family name.
	Name() string
	// Poll returns the commands that request the current state.
	Poll() [][]byte
	// SetFreq/SetMode/SetPTT/SetSplit encode control commands (nil if unsupported).
	SetFreq(vfo int, hz float64) []byte
	SetMode(m Mode) []byte
	SetPTT(on bool) []byte
	SetSplit(on bool) []byte
	// SendCW encodes text for the radio's internal keyer (nil if unsupported).
	SendCW(text string) []byte
	// Split extracts complete frames from buf, returning the rest.
	Split(buf []byte) (frames [][]byte, rest []byte)
	// Decode applies one reply frame to the state.
	Decode(frame []byte, s *State)
}

// Radio is a running CAT session.
type Radio struct {
	codec    Codec
	port     transport.Port
	interval time.Duration

	mu      sync.Mutex
	state   State
	subs    []chan State
	writeMu sync.Mutex
}

// ErrNotSupported is returned when the codec lacks a command.
var ErrNotSupported = errors.New("not supported by this radio")

// New creates a session; call Run to start polling.
func New(c Codec, p transport.Port, poll time.Duration) *Radio {
	if poll <= 0 {
		poll = 250 * time.Millisecond
	}
	return &Radio{codec: c, port: p, interval: poll}
}

// Codec returns the radio family codec.
func (r *Radio) Codec() Codec { return r.codec }

// State returns the last decoded state.
func (r *Radio) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// Subscribe returns a channel receiving state changes.
func (r *Radio) Subscribe() <-chan State {
	ch := make(chan State, 8)
	r.mu.Lock()
	r.subs = append(r.subs, ch)
	r.mu.Unlock()
	return ch
}

// Run polls the radio and decodes replies until ctx is done.
func (r *Radio) Run(ctx context.Context) error {
	r.port.SetReadTimeout(50 * time.Millisecond)
	errc := make(chan error, 1)
	go func() { errc <- r.readLoop(ctx) }()
	t := time.NewTicker(r.interval)
	defer t.Stop()
	for {
		for _, cmd := range r.codec.Poll() {
			if err := r.write(cmd); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errc:
			return err
		case <-t.C:
		}
	}
}

func (r *Radio) readLoop(ctx context.Context) error {
	buf := make([]byte, 0, 1024)
	tmp := make([]byte, 512)
	for ctx.Err() == nil {
		n, err := r.port.Read(tmp)
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		buf = append(buf, tmp[:n]...)
		frames, rest := r.codec.Split(buf)
		buf = append(buf[:0], rest...)
		for _, f := range frames {
			r.apply(f)
		}
	}
	return ctx.Err()
}

func (r *Radio) apply(frame []byte) {
	r.mu.Lock()
	before := r.state
	r.codec.Decode(frame, &r.state)
	r.state.Updated = time.Now()
	changed := !sameState(before, r.state)
	st, subs := r.state, append([]chan State(nil), r.subs...)
	r.mu.Unlock()
	if changed {
		for _, ch := range subs {
			select {
			case ch <- st:
			default:
			}
		}
	}
}

func sameState(a, b State) bool {
	a.Updated, b.Updated = time.Time{}, time.Time{}
	return a == b
}

func (r *Radio) write(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	_, err := r.port.Write(b)
	return err
}

func (r *Radio) send(b []byte) error {
	if b == nil {
		return ErrNotSupported
	}
	return r.write(b)
}

// SetFreq tunes a VFO (0 = A, 1 = B) to hz.
func (r *Radio) SetFreq(vfo int, hz float64) error { return r.send(r.codec.SetFreq(vfo, hz)) }

// SetMode changes the mode.
func (r *Radio) SetMode(m Mode) error { return r.send(r.codec.SetMode(m)) }

// SetPTT keys or unkeys the transmitter.
func (r *Radio) SetPTT(on bool) error { return r.send(r.codec.SetPTT(on)) }

// SetSplit enables or disables split.
func (r *Radio) SetSplit(on bool) error { return r.send(r.codec.SetSplit(on)) }

// SendCW sends text through the radio's keyer (CAT CW).
func (r *Radio) SendCW(text string) error { return r.send(r.codec.SendCW(text)) }

// splitOn is a helper for ASCII protocols terminated by a delimiter.
func splitOn(buf []byte, delim byte) ([][]byte, []byte) {
	var frames [][]byte
	for {
		i := bytes.IndexByte(buf, delim)
		if i < 0 {
			return frames, buf
		}
		frames = append(frames, append([]byte(nil), buf[:i]...))
		buf = buf[i+1:]
	}
}
