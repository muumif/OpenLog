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
	FreqA, FreqB float64 // Hz: VFO A and VFO B, whichever is in use
	Mode         Mode    // of the receiving VFO
	// Split is transmitting on the other VFO than the receiving one.
	Split     bool
	TX        bool
	RIT       bool
	RITOffset int // Hz
	// ActiveVFO is the receiving VFO: 0 = A, 1 = B. An Icom radio does
	// not tell: it is the VFO last selected from OpenLog (A until then).
	ActiveVFO int
	Updated   time.Time
}

// Freq is VFO vfo's frequency (0 = A, 1 = B); a VFO B not known yet is A.
func (s State) Freq(vfo int) float64 {
	if vfo == 1 && s.FreqB > 0 {
		return s.FreqB
	}
	return s.FreqA
}

// TXVFO is the transmitting VFO: 0 = A, 1 = B.
func (s State) TXVFO() int {
	if s.Split {
		return 1 - s.ActiveVFO
	}
	return s.ActiveVFO
}

// TXFreq returns the transmit frequency.
func (s State) TXFreq() float64 { return s.Freq(s.TXVFO()) }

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

// CWController is implemented by codecs that can set the speed of the
// radio's own keyer and stop a CAT CW message it is sending. Only Icom
// does so far.
//
// TODO: check on Yaesu radios whether KS (key speed) and stopping a KM/KY
// message work as on the FTDX101 manual, then implement CWController for
// the Yaesu dialect (and check Kenwood KS / KY likewise).
type CWController interface {
	SetCWSpeed(wpm int) []byte
	StopCW() []byte
}

// DataModer is implemented by codecs that can switch a sideband (LSB or
// USB) to its data mode and back: LSB-D/USB-D on Icom, DATA-L/DATA-U on
// Yaesu. Radios such as the IC-7600 take their transmit audio from the
// computer's USB sound card only in data mode, so the voice keyer switches
// to it while a message plays.
type DataModer interface {
	SetDataMode(sideband Mode, on bool) []byte
}

// VFOSelector is implemented by codecs that can choose the VFO a radio
// receives on and the one it transmits on, for SO2V (0 = A, 1 = B). With
// both, the radio also listens to the other VFO where it can (dual
// watch, the sub receiver).
type VFOSelector interface {
	SelectVFO(rx, tx int, both bool) []byte
}

// HalfDuplex is implemented by codecs whose link carries one exchange at a
// time (Icom CI-V): the radio echoes each command, then answers it, and a
// command sent meanwhile collides and is dropped. Radio sends such a codec
// one frame at a time and waits for the answer (IsReply) or replyWait
// before the next.
type HalfDuplex interface {
	// IsReply reports whether a frame is the radio's answer to us, not
	// the echo of our own command.
	IsReply(frame []byte) bool
}

// replyWait is how long a half-duplex radio has to answer one command:
// CI-V answers in a few ms at 19200 baud and above, well under this at
// 1200.
var replyWait = 150 * time.Millisecond

// Radio is a running CAT session.
type Radio struct {
	codec    Codec
	port     transport.Port
	interval time.Duration

	mu        sync.Mutex
	state     State
	subs      []chan State
	writeMu   sync.Mutex
	closeOnce sync.Once
	replied   chan struct{} // a HalfDuplex reply arrived (buffered 1)
}

// ErrNotSupported is returned when the codec lacks a command.
var ErrNotSupported = errors.New("not supported by this radio")

// New creates a session; call Run to start polling.
func New(c Codec, p transport.Port, poll time.Duration) *Radio {
	if poll <= 0 {
		poll = 250 * time.Millisecond
	}
	return &Radio{codec: c, port: p, interval: poll, replied: make(chan struct{}, 1)}
}

// Close closes the port, which also ends Run. A serial port stays busy
// until it is closed, so a station must close its radios before it opens
// the same port again. Close may be called more than once.
func (r *Radio) Close() error {
	var err error
	r.closeOnce.Do(func() { err = r.port.Close() })
	return err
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
		hd, paced := r.codec.(HalfDuplex)
		for _, f := range frames {
			r.apply(f)
			if paced && hd.IsReply(f) {
				select {
				case r.replied <- struct{}{}:
				default:
				}
			}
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

// write sends b. For a HalfDuplex codec each frame in b goes on its own,
// after the radio has answered the one before (or replyWait passed).
func (r *Radio) write(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if _, ok := r.codec.(HalfDuplex); !ok {
		_, err := r.port.Write(b)
		return err
	}
	frames, rest := r.codec.Split(b)
	if len(rest) > 0 {
		frames = append(frames, rest)
	}
	for _, f := range frames {
		select { // forget an answer that came after its wait ran out
		case <-r.replied:
		default:
		}
		if _, err := r.port.Write(f); err != nil {
			return err
		}
		t := time.NewTimer(replyWait)
		select {
		case <-r.replied:
		case <-t.C:
		}
		t.Stop()
	}
	return nil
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

// SetDataMode switches sideband (LSB or USB) to its data mode, or back
// to the plain sideband; ErrNotSupported when the codec is not a
// DataModer or sideband is not LSB or USB.
func (r *Radio) SetDataMode(sideband Mode, on bool) error {
	if c, ok := r.codec.(DataModer); ok {
		return r.send(c.SetDataMode(sideband, on))
	}
	return ErrNotSupported
}

// SetSplit enables or disables split.
func (r *Radio) SetSplit(on bool) error { return r.send(r.codec.SetSplit(on)) }

// SelectVFO makes VFO rx the receiving one and tx the transmitting one
// (0 = A, 1 = B), and with both listens to both where the radio can. A
// codec that is not a VFOSelector stays on VFO A and transmits on B
// through split; it returns ErrNotSupported for receiving on B.
func (r *Radio) SelectVFO(rx, tx int, both bool) error {
	if c, ok := r.codec.(VFOSelector); ok {
		return r.send(c.SelectVFO(rx, tx, both))
	}
	if err := r.SetSplit(tx == 1); err != nil {
		return err
	}
	if rx != 0 {
		return ErrNotSupported
	}
	return nil
}

// SendCW sends text through the radio's keyer (CAT CW); empty text sends
// nothing.
func (r *Radio) SendCW(text string) error {
	if text == "" {
		return nil
	}
	return r.send(r.codec.SendCW(text))
}

// SetCWSpeed sets the speed of the radio's keyer; ErrNotSupported when
// the codec is not a CWController.
func (r *Radio) SetCWSpeed(wpm int) error {
	if c, ok := r.codec.(CWController); ok {
		return r.send(c.SetCWSpeed(wpm))
	}
	return ErrNotSupported
}

// StopCW stops a CAT CW message the radio is sending; ErrNotSupported
// when the codec is not a CWController.
func (r *Radio) StopCW() error {
	if c, ok := r.codec.(CWController); ok {
		return r.send(c.StopCW())
	}
	return ErrNotSupported
}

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
