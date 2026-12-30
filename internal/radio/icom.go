package radio

import (
	"bytes"
	"sync"
)

// Icom implements the CI-V binary protocol: FE FE <to> <from> <cmd> [sub] [data] FD.
// Frequencies are 5 bytes of BCD, least significant byte first.
//
// Older radios lack some of the read commands, so the codec finds out at
// run time which of the optional queries the radio answers: each one is
// asked on its own until a reply arrives (supported) or probeLimit polls
// go by without one (unsupported). Only one optional query is unsettled
// at a time, so an unanswered request cannot be blamed on another.
type Icom struct {
	Family     string
	Address    byte // radio CI-V address, e.g. 0x94 for IC-7300
	Controller byte // our address, normally 0xE0

	mu     sync.Mutex
	probes [len(icomOptional)]int // polls each optional query went unanswered; <0 = supported
	// sel is the VFO selected (0 A, 1 B), as last set by SelectVFO: the
	// radio reads the selected and the unselected VFO, not A and B.
	sel int
	// vfoSet is what SelectVFO and SetSplit last sent, nil before the
	// first SelectVFO: only what changes is sent again, as every CI-V
	// frame waits for its echo and answer.
	vfoSet *icomVFOSet
}

// icomVFOSet is the VFO selection last sent to the radio.
type icomVFOSet struct {
	rx          int
	split, dual bool
}

// icomOptional are the queries not every CI-V radio implements: the
// unselected VFO frequency (0x25 01), split (0x0F) and TX state (0x1C 00).
var icomOptional = [...][]byte{{0x25, 0x01}, {0x0F}, {0x1C, 0x00}}

const (
	optVFO = iota // index of 0x25 in icomOptional
	optSplit
	optTX
)

// probeLimit is how many polls an optional query may go unanswered
// before the codec stops asking.
const probeLimit = 3

// NewIcom returns a CI-V codec for a radio at addr.
func NewIcom(family string, addr byte) *Icom {
	return &Icom{Family: family, Address: addr, Controller: 0xE0}
}

func (c *Icom) Name() string { return c.Family }

func (c *Icom) frame(payload ...byte) []byte {
	b := []byte{0xFE, 0xFE, c.Address, c.Controller}
	b = append(b, payload...)
	return append(b, 0xFD)
}

// Poll asks for frequency and mode, every optional query known to work
// and the first one still being probed.
func (c *Icom) Poll() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := [][]byte{c.frame(0x03), c.frame(0x04)}
	probing := false
	for i, q := range icomOptional {
		switch n := c.probes[i]; {
		case n < 0:
			p = append(p, c.frame(q...))
		case n < probeLimit && !probing:
			probing = true
			c.probes[i]++
			p = append(p, c.frame(q...))
		}
	}
	return p
}

// supports reports whether the radio has answered optional query i.
func (c *Icom) supports(i int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.probes[i] < 0
}

// answered marks optional query i as supported.
func (c *Icom) answered(i int) {
	c.mu.Lock()
	c.probes[i] = -1
	c.mu.Unlock()
}

func (c *Icom) SetFreq(vfo int, hz float64) []byte {
	c.mu.Lock()
	other := vfo != c.sel
	c.mu.Unlock()
	if other && c.supports(optVFO) {
		return c.frame(append([]byte{0x25, 0x01}, BCD(hz)...)...)
	}
	return c.frame(append([]byte{0x05}, BCD(hz)...)...)
}

var icomModes = newModeTable([]modeCode[byte]{
	{LSB, 0x00}, {USB, 0x01}, {AM, 0x02}, {CW, 0x03}, {RTTY, 0x04}, {FM, 0x05}, {CWR, 0x07}, {RTTYR, 0x08},
}...)

func (c *Icom) SetMode(m Mode) []byte {
	if m == Data || m == DataR {
		// USB-D: mode USB then data mode on
		return append(c.frame(0x06, 0x01), c.frame(0x1A, 0x06, 0x01, 0x01)...)
	}
	code, ok := icomModes.code(m)
	if !ok {
		return nil
	}
	return c.frame(0x06, code)
}

// SetDataMode selects the sideband (06) and turns its data mode on or
// off (1A 06: data mode 1 with filter 1, or off).
func (c *Icom) SetDataMode(sideband Mode, on bool) []byte {
	if sideband != LSB && sideband != USB {
		return nil
	}
	code, _ := icomModes.code(sideband)
	data := []byte{0x1A, 0x06, 0x00, 0x00}
	if on {
		data[2], data[3] = 0x01, 0x01
	}
	return append(c.frame(0x06, code), c.frame(data...)...)
}

func (c *Icom) SetPTT(on bool) []byte {
	v := byte(0)
	if on {
		v = 1
	}
	return c.frame(0x1C, 0x00, v)
}

// SetSplit turns split off (0F 00) or on (0F 01); 0F 10 and up are the
// repeater shift, not split.
func (c *Icom) SetSplit(on bool) []byte {
	c.mu.Lock()
	if c.vfoSet != nil {
		c.vfoSet.split = on
	}
	c.mu.Unlock()
	v := byte(0x00)
	if on {
		v = 0x01
	}
	return c.frame(0x0F, v)
}

// SelectVFO selects VFO A or B to receive on (07 00 / 07 01), transmits
// on the other with split (0F 01) and turns dual watch on or off (07 C1
// / 07 C0; a radio without it answers NG). The first call sends all
// three, later ones only what changed.
func (c *Icom) SelectVFO(rx, tx int, both bool) []byte {
	rx, tx = min(max(rx, 0), 1), min(max(tx, 0), 1)
	want := icomVFOSet{rx: rx, split: tx != rx, dual: both}
	c.mu.Lock()
	last := c.vfoSet
	c.sel, c.vfoSet = rx, &want
	c.mu.Unlock()
	var out []byte
	if last == nil || last.rx != want.rx {
		out = append(out, c.frame(0x07, byte(rx))...)
	}
	if last == nil || last.split != want.split {
		out = append(out, c.SetSplit(want.split)...)
	}
	if last == nil || last.dual != want.dual {
		dw := byte(0xC0)
		if both {
			dw = 0xC1
		}
		out = append(out, c.frame(0x07, dw)...)
	}
	return out
}

// SendCW uses command 0x17 (up to 30 characters per frame).
func (c *Icom) SendCW(text string) []byte {
	var out []byte
	for len(text) > 0 {
		n := min(30, len(text))
		out = append(out, c.frame(append([]byte{0x17}, []byte(text[:n])...)...)...)
		text = text[n:]
	}
	return out
}

// SetCWSpeed sets the keyer speed (0x14 0x0C): level 0000–0255 in BCD
// spans 6–48 WPM.
func (c *Icom) SetCWSpeed(wpm int) []byte {
	wpm = max(6, min(48, wpm))
	lvl := ((wpm-6)*255 + 21) / 42 // rounded
	return c.frame(0x14, 0x0C, byte(lvl/100), byte(lvl/10%10<<4|lvl%10))
}

// StopCW stops a message sent with 0x17 (0x17 0xFF).
func (c *Icom) StopCW() []byte { return c.frame(0x17, 0xFF) }

func (c *Icom) Split(buf []byte) ([][]byte, []byte) {
	var frames [][]byte
	for {
		start := bytes.Index(buf, []byte{0xFE, 0xFE})
		if start < 0 {
			// A read can end between the two preamble bytes (an IC-7600
			// on Windows sends the first FE alone): keep it for the next.
			if n := len(buf); n > 0 && buf[n-1] == 0xFE {
				return frames, []byte{0xFE}
			}
			return frames, nil
		}
		end := bytes.IndexByte(buf[start:], 0xFD)
		if end < 0 {
			return frames, buf[start:]
		}
		frames = append(frames, append([]byte(nil), buf[start:start+end+1]...))
		buf = buf[start+end+1:]
	}
}

// IsReply reports whether f is addressed to us (or to all), not the echo
// of a command we sent: it makes Icom a HalfDuplex codec.
func (c *Icom) IsReply(f []byte) bool {
	return len(f) >= 6 && (f[2] == c.Controller || f[2] == 0x00) && f[3] == c.Address
}

func (c *Icom) Decode(f []byte, s *State) {
	// FE FE to from cmd data... FD; ignore our own echoed commands.
	if len(f) < 6 || f[2] != c.Controller && f[2] != 0x00 {
		return
	}
	cmd, data := f[4], f[5:len(f)-1]
	c.mu.Lock()
	sel := c.sel
	c.mu.Unlock()
	s.ActiveVFO = sel
	// The selected VFO's frequency and the unselected one's.
	selected, other := &s.FreqA, &s.FreqB
	if sel == 1 {
		selected, other = other, selected
	}
	switch cmd {
	case 0x00, 0x03:
		if len(data) >= 5 {
			*selected = FromBCD(data[:5])
		}
	case 0x01, 0x04:
		if len(data) >= 1 {
			if m, ok := icomModes.mode(data[0]); ok {
				s.Mode = m
			}
		}
	case 0x25:
		if len(data) >= 6 && data[0] == 0x01 {
			c.answered(optVFO)
			*other = FromBCD(data[1:6])
		}
	case 0x0F:
		if len(data) >= 1 {
			c.answered(optSplit)
			s.Split = data[0] == 0x01
		}
	case 0x1C:
		if len(data) >= 2 && data[0] == 0x00 {
			c.answered(optTX)
			s.TX = data[1] == 0x01
		}
	}
}
