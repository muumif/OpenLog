package keyer

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/transport"
)

// Keyer is anything that can send CW text.
type Keyer interface {
	Send(text string) error
	Abort() error
	SetSpeed(wpm int) error
	Speed() int
	Busy() bool
	Close() error
}

// MinWPM and MaxWPM bound the keyer speed.
const (
	MinWPM = 5
	MaxWPM = 99
)

// errSpeedRange is returned for a speed outside MinWPM…MaxWPM.
var errSpeedRange = errors.New("speed out of range")

// checkWPM reports whether wpm is a speed the keyers accept.
func checkWPM(wpm int) error {
	if wpm < MinWPM || wpm > MaxWPM {
		return errSpeedRange
	}
	return nil
}

// Speed changes inside messages: "++" / "--" change by 2 WPM for the rest
// of the message.
const speedStep = 2

// splitSpeed splits a message on ++/-- markers into (delta, text) runs.
func splitSpeed(text string) []struct {
	delta int
	text  string
} {
	var out []struct {
		delta int
		text  string
	}
	delta := 0
	for len(text) > 0 {
		i := strings.Index(text, "++")
		j := strings.Index(text, "--")
		k, d := -1, 0
		switch {
		case i >= 0 && (j < 0 || i < j):
			k, d = i, speedStep
		case j >= 0:
			k, d = j, -speedStep
		}
		if k < 0 {
			out = append(out, struct {
				delta int
				text  string
			}{delta, text})
			break
		}
		if k > 0 {
			out = append(out, struct {
				delta int
				text  string
			}{delta, text[:k]})
		}
		delta += d
		text = text[k+2:]
	}
	return out
}

// LineKeyer keys CW by toggling DTR or RTS on a serial port (software
// timing), with optional PTT on the other line.
type LineKeyer struct {
	port    transport.Port
	useRTS  bool // key on RTS instead of DTR
	ptt     bool // use the other line for PTT
	pttLead time.Duration

	mu     sync.Mutex
	timing Timing
	cancel context.CancelFunc
	busy   bool
}

// NewLineKeyer creates a serial line keyer.
func NewLineKeyer(p transport.Port, keyOnRTS, ptt bool, wpm int) *LineKeyer {
	return &LineKeyer{port: p, useRTS: keyOnRTS, ptt: ptt, pttLead: 30 * time.Millisecond, timing: Timing{WPM: wpm, Weight: 50}}
}

func (k *LineKeyer) key(on bool) error {
	if k.useRTS {
		return k.port.SetRTS(on)
	}
	return k.port.SetDTR(on)
}

func (k *LineKeyer) setPTT(on bool) {
	if !k.ptt {
		return
	}
	if k.useRTS {
		k.port.SetDTR(on)
	} else {
		k.port.SetRTS(on)
	}
}

// Send keys text asynchronously; a new Send queues after the current one.
func (k *LineKeyer) Send(text string) error {
	k.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	k.cancel = cancel
	base := k.timing
	k.busy = true
	k.mu.Unlock()
	go func() {
		defer func() {
			k.key(false)
			k.setPTT(false)
			k.mu.Lock()
			k.busy = false
			k.mu.Unlock()
		}()
		k.setPTT(true)
		sleep(ctx, k.pttLead)
		for _, run := range splitSpeed(text) {
			t := base
			t.WPM = max(5, base.WPM+run.delta)
			for _, e := range Elements(run.text, t) {
				if ctx.Err() != nil {
					return
				}
				k.key(e.Down)
				sleep(ctx, e.Duration)
			}
		}
	}()
	return nil
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (k *LineKeyer) Abort() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cancel != nil {
		k.cancel()
	}
	return k.key(false)
}

func (k *LineKeyer) SetSpeed(wpm int) error {
	if err := checkWPM(wpm); err != nil {
		return err
	}
	k.mu.Lock()
	k.timing.WPM = wpm
	k.mu.Unlock()
	return nil
}

func (k *LineKeyer) Speed() int { k.mu.Lock(); defer k.mu.Unlock(); return k.timing.WPM }
func (k *LineKeyer) Busy() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.busy }
func (k *LineKeyer) Close() error {
	k.Abort()
	return k.port.Close()
}

// CATSender is the subset of radio.Radio used for CAT CW. SetCWSpeed and
// StopCW return radio.ErrNotSupported for radios that cannot (then the
// radio's own speed setting applies and Esc only stops waiting).
type CATSender interface {
	SendCW(text string) error
	SetCWSpeed(wpm int) error
	StopCW() error
}

// CATKeyer sends CW through the transceiver's built-in keyer.
type CATKeyer struct {
	radio CATSender
	wpm   int
	mu    sync.Mutex
	until time.Time
}

// NewCATKeyer wraps a radio.
func NewCATKeyer(r CATSender, wpm int) *CATKeyer { return &CATKeyer{radio: r, wpm: wpm} }

func (c *CATKeyer) Send(text string) error {
	plain := strings.NewReplacer("++", "", "--", "").Replace(text)
	c.mu.Lock()
	c.until = time.Now().Add(Duration(plain, Timing{WPM: c.wpm}))
	c.mu.Unlock()
	return c.radio.SendCW(plain)
}

// Abort stops the message: on the radio too when it can.
func (c *CATKeyer) Abort() error {
	c.mu.Lock()
	c.until = time.Time{}
	c.mu.Unlock()
	return supported(c.radio.StopCW())
}

// supported drops radio.ErrNotSupported: a radio without the command is
// not a failure.
func supported(err error) error {
	if errors.Is(err, radio.ErrNotSupported) {
		return nil
	}
	return err
}

// SetSpeed sets the speed, on the radio's keyer too when it can.
func (c *CATKeyer) SetSpeed(wpm int) error {
	if err := checkWPM(wpm); err != nil {
		return err
	}
	c.mu.Lock()
	c.wpm = wpm
	c.mu.Unlock()
	return supported(c.radio.SetCWSpeed(wpm))
}
func (c *CATKeyer) Speed() int   { c.mu.Lock(); defer c.mu.Unlock(); return c.wpm }
func (c *CATKeyer) Busy() bool   { c.mu.Lock(); defer c.mu.Unlock(); return time.Now().Before(c.until) }
func (c *CATKeyer) Close() error { return nil }
