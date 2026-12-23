package keyer

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/transport"
)

// WinKeyer commands (K1EL WinKeyer v2/v3 protocol).
const (
	wkAdmin       = 0x00
	wkHostOpen    = 0x02 // admin sub-command
	wkHostClose   = 0x03
	wkSidetone    = 0x01
	wkSpeed       = 0x02
	wkWeight      = 0x03
	wkPTTLeadTail = 0x04
	wkSpeedPot    = 0x05
	wkPause       = 0x06
	wkClearBuffer = 0x0A
	wkPinConfig   = 0x09
	wkKeyerMode   = 0x0E
	wkBufferSpeed = 0x1C
	wkCancelSpeed = 0x1E
)

// WinKeyerMode bits for the keyer mode register.
type WinKeyerMode struct {
	Paddle       string // "Iambic B", "Iambic A", "Ultimatic", "Bug"
	PaddleSwap   bool
	AutoSpace    bool
	ContestSpace bool
}

func (m WinKeyerMode) byte() byte {
	var b byte
	switch m.Paddle {
	case "Iambic A":
		b |= 0x10
	case "Ultimatic":
		b |= 0x20
	case "Bug":
		b |= 0x30
	}
	if m.PaddleSwap {
		b |= 0x08
	}
	if m.AutoSpace {
		b |= 0x02
	}
	if m.ContestSpace {
		b |= 0x01
	}
	return b
}

// WinKeyer drives a K1EL WinKeyer on a serial port (1200 baud, 8N2).
type WinKeyer struct {
	port    transport.Port
	mu      sync.Mutex
	wpm     int
	busy    bool
	version byte
	status  func(busy bool, breakin bool)
	done    chan struct{}
	// pending has a flag for each character of Plain of the texts sent
	// and not yet echoed: true when it went to the keyer, false when it
	// was left out (the keyer echoes only what it keys).
	pending []bool
	onSent  func(n int) // OnSent
}

// OpenWinKeyer opens host mode and configures speed and mode.
func OpenWinKeyer(p transport.Port, wpm int, mode WinKeyerMode, pttLead, pttTail time.Duration) (*WinKeyer, error) {
	w := &WinKeyer{port: p, wpm: wpm, done: make(chan struct{})}
	p.SetReadTimeout(500 * time.Millisecond)
	if _, err := p.Write([]byte{wkAdmin, wkHostOpen}); err != nil {
		return nil, err
	}
	buf := make([]byte, 1)
	if n, _ := p.Read(buf); n == 1 {
		w.version = buf[0]
	} else {
		return nil, errors.New("WinKeyer did not answer host open")
	}
	cmds := [][]byte{
		{wkKeyerMode, mode.byte() | 0x04}, // 0x04: serial echo back
		{wkSpeed, byte(wpm)},
		{wkPTTLeadTail, byte(pttLead / (10 * time.Millisecond)), byte(pttTail / (10 * time.Millisecond))},
	}
	for _, c := range cmds {
		if _, err := p.Write(c); err != nil {
			return nil, err
		}
	}
	go w.readStatus()
	return w, nil
}

// Version returns the firmware revision reported at host open.
func (w *WinKeyer) Version() byte { return w.version }

// OnStatus registers a callback for busy/break-in status bytes.
func (w *WinKeyer) OnStatus(fn func(busy, breakin bool)) { w.mu.Lock(); w.status = fn; w.mu.Unlock() }

func (w *WinKeyer) readStatus() {
	buf := make([]byte, 32)
	for {
		select {
		case <-w.done:
			return
		default:
		}
		n, err := w.port.Read(buf)
		if err != nil {
			return
		}
		for _, b := range buf[:n] {
			switch {
			case b&0xC0 == 0xC0: // status byte
				busy, brk := b&0x04 != 0, b&0x02 != 0
				w.mu.Lock()
				w.busy = busy
				fn := w.status
				done := 0
				if !busy { // all keyed: anything not echoed is done too
					done, w.pending = len(w.pending), nil
				}
				sent := w.onSent
				w.mu.Unlock()
				if fn != nil {
					fn(busy, brk)
				}
				if done > 0 && sent != nil {
					sent(done)
				}
			case b&0xC0 == 0x80: // speed pot
			default: // serial echo back: a character was keyed
				w.echoed()
			}
		}
	}
}

// OnSent registers the progress callback (Tracker), fed by the
// keyer's serial echo back.
func (w *WinKeyer) OnSent(fn func(n int)) { w.mu.Lock(); w.onSent = fn; w.mu.Unlock() }

// echoed takes the next keyed character off pending, with the left-out
// characters before it, and reports them.
func (w *WinKeyer) echoed() {
	w.mu.Lock()
	n := 0
	for n < len(w.pending) && !w.pending[n] {
		n++
	}
	if n < len(w.pending) {
		n++
	}
	w.pending = w.pending[n:]
	sent := w.onSent
	w.mu.Unlock()
	if n > 0 && sent != nil {
		sent(n)
	}
}

// Send queues text; "++"/"--" become buffered speed changes.
func (w *WinKeyer) Send(text string) error {
	var out []byte
	var pending []bool
	w.mu.Lock()
	base := w.wpm
	w.busy = true
	w.mu.Unlock()
	for _, run := range splitSpeed(strings.ToUpper(text)) {
		if run.delta != 0 {
			out = append(out, wkBufferSpeed, byte(max(5, base+run.delta)))
		} else if len(out) > 0 {
			out = append(out, wkCancelSpeed)
		}
		for _, r := range run.text {
			keyed := r >= 0x20 && r <= 0x7E && r != '~' && r != '|'
			pending = append(pending, keyed)
			if keyed {
				out = append(out, byte(r))
			}
		}
	}
	w.mu.Lock()
	w.pending = append(w.pending, pending...)
	w.mu.Unlock()
	_, err := w.port.Write(out)
	return err
}

func (w *WinKeyer) Abort() error {
	w.mu.Lock()
	w.pending = nil
	w.mu.Unlock()
	_, err := w.port.Write([]byte{wkClearBuffer})
	return err
}

func (w *WinKeyer) SetSpeed(wpm int) error {
	if err := checkWPM(wpm); err != nil {
		return err
	}
	w.mu.Lock()
	w.wpm = wpm
	w.mu.Unlock()
	_, err := w.port.Write([]byte{wkSpeed, byte(wpm)})
	return err
}

// SetPTT controls PTT through the WinKeyer (pin config register).
func (w *WinKeyer) SetPTT(on bool) error {
	v := byte(0x00)
	if on {
		v = 0x01
	}
	_, err := w.port.Write([]byte{0x18, v})
	return err
}

func (w *WinKeyer) Speed() int { w.mu.Lock(); defer w.mu.Unlock(); return w.wpm }
func (w *WinKeyer) Busy() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.busy }

func (w *WinKeyer) Close() error {
	close(w.done)
	w.port.Write([]byte{wkAdmin, wkHostClose})
	return w.port.Close()
}
