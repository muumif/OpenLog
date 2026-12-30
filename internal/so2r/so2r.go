// Package so2r controls two-radio switching boxes. OTRSP (Open Two Radio
// Switching Protocol) is the common protocol; microHAM, EZMaster and LPT
// boxes can be driven through the same Controller interface.
package so2r

import (
	"bufio"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/transport"
)

// RXMode is the receive audio routing.
type RXMode int

// Receive audio modes.
const (
	RX1 RXMode = iota
	RX2
	Stereo1 // both radios, focus radio 1
	Stereo2
)

// Controller switches transmit focus, receive audio and band outputs.
type Controller interface {
	SetTX(radio int) error
	SetRX(m RXMode) error
	SetAux(radio, value int) error
	Name() string
	Close() error
}

// OTRSP drives an OTRSP device (SO2RDuino, YCCC SO2R+, RigSelect...).
type OTRSP struct {
	port transport.Port
	mu   sync.Mutex
	name string
}

// OpenOTRSP opens the device and queries its name.
func OpenOTRSP(p transport.Port) (*OTRSP, error) {
	o := &OTRSP{port: p}
	p.SetReadTimeout(300 * time.Millisecond)
	if err := o.cmd("?NAME"); err != nil {
		return nil, err
	}
	line, _ := bufio.NewReader(p).ReadString('\r')
	o.name = strings.TrimSpace(strings.TrimPrefix(line, "NAME"))
	return o, nil
}

func (o *OTRSP) cmd(s string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, err := o.port.Write([]byte(s + "\r"))
	return err
}

// Name is the device name reported by ?NAME.
func (o *OTRSP) Name() string { return o.name }

// SetTX selects the transmitting radio (1 or 2).
func (o *OTRSP) SetTX(radio int) error {
	if radio != 1 && radio != 2 {
		return fmt.Errorf("invalid radio %d", radio)
	}
	return o.cmd(fmt.Sprintf("TX%d", radio))
}

// SetRX routes receive audio.
func (o *OTRSP) SetRX(m RXMode) error {
	return o.cmd(map[RXMode]string{RX1: "RX1", RX2: "RX2", Stereo1: "RX1S", Stereo2: "RX2S"}[m])
}

// SetAux sets the band-decoder output for a radio (AUXrn).
func (o *OTRSP) SetAux(radio, value int) error {
	return o.cmd(fmt.Sprintf("AUX%d%d", radio, value))
}

// Close closes the port.
func (o *OTRSP) Close() error { return o.port.Close() }

// Focus is where the operator is: the entry line typed in, the radio
// that transmits and the radio heard. Lines and radios are 1 or 2.
type Focus struct {
	Line   int  `json:"line"`   // the entry line with the keyboard
	TX     int  `json:"tx"`     // the radio that transmits
	RX     int  `json:"rx"`     // the radio heard; in stereo the one in front
	Stereo bool `json:"stereo"` // both radios heard
}

// State tracks the focus and drives the controller with it.
type State struct {
	mu   sync.Mutex
	ctrl Controller
	f    Focus
	aux  [2]int // the band output last set for each radio, 0 none
}

// bandCodes are the band-decoder values of the bands, in the BCD band
// data most decoders and antenna switches read: 160 m is 1 up to 6 m
// at 10.
var bandCodes = map[string]int{"160": 1, "80": 2, "40": 3, "30": 4, "20": 5, "17": 6, "15": 7, "12": 8, "10": 9, "6": 10}

// BandCode is the band output for a band (band.Band names such as "20"),
// 0 for a band without one.
func BandCode(bandName string) int { return bandCodes[bandName] }

// SetBand sets radio n's band output (AUX) to the code of bandName when
// it changed.
func (s *State) SetBand(n int, bandName string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	n, code := Num(n), BandCode(bandName)
	moved := s.aux[n-1] != code
	s.aux[n-1] = code
	c := s.ctrl
	s.mu.Unlock()
	if moved && c != nil {
		return c.SetAux(n, code)
	}
	return nil
}

// NewState wraps a controller (which may be nil for SO1R and SO2V
// without one). The focus starts on line and radio 1.
func NewState(c Controller) *State { return &State{ctrl: c, f: Focus{Line: 1, TX: 1, RX: 1}} }

// SetController gives the state its controller (nil for none), for one
// opened after the state is in use: the radios read the state from the
// moment they start.
func (s *State) SetController(c Controller) {
	s.mu.Lock()
	s.ctrl = c
	s.mu.Unlock()
}

// controller is the controller, nil for none.
func (s *State) controller() Controller {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctrl
}

// Close closes the controller's port, if there is a controller.
func (s *State) Close() error {
	c := s.controller()
	if c == nil {
		return nil
	}
	return c.Close()
}

// Focus returns the focus; a nil State is all on line and radio 1.
func (s *State) Focus() Focus {
	if s == nil {
		return Focus{Line: 1, TX: 1, RX: 1}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f
}

// Num is n as a line or radio number: 2, or else 1.
func Num(n int) int {
	if n == 2 {
		return 2
	}
	return 1
}

// Other is the other line or radio than n: 1 for 2, else 2.
func Other(n int) int { return 3 - Num(n) }

// SetLine gives the keyboard to entry line n and reports whether it moved.
func (s *State) SetLine(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	n = Num(n)
	if s.f.Line == n {
		return false
	}
	s.f.Line = n
	return true
}

// SetTX makes radio n the one that transmits, switching the controller
// when it moves.
func (s *State) SetTX(n int) error {
	s.mu.Lock()
	n = Num(n)
	moved := s.f.TX != n
	s.f.TX = n
	c := s.ctrl
	s.mu.Unlock()
	if moved && c != nil {
		return c.SetTX(n)
	}
	return nil
}

// SetRX routes the receive audio: radio n alone, or both with n in front.
func (s *State) SetRX(n int, stereo bool) error {
	s.mu.Lock()
	n = Num(n)
	moved := s.f.RX != n || s.f.Stereo != stereo
	s.f.RX, s.f.Stereo = n, stereo
	c := s.ctrl
	s.mu.Unlock()
	if moved && c != nil {
		return c.SetRX(rxMode(n, stereo))
	}
	return nil
}

func rxMode(n int, stereo bool) RXMode {
	m := RXMode(n - 1)
	if stereo {
		m += 2
	}
	return m
}

// Sync sends the whole focus to the controller, for a controller just
// opened, whose state is unknown.
func (s *State) Sync() error {
	c := s.controller()
	if c == nil {
		return nil
	}
	f := s.Focus()
	if err := c.SetTX(f.TX); err != nil {
		return err
	}
	if err := c.SetRX(rxMode(f.RX, f.Stereo)); err != nil {
		return err
	}
	s.mu.Lock()
	aux := s.aux
	s.mu.Unlock()
	for i, code := range aux {
		if code > 0 {
			if err := c.SetAux(i+1, code); err != nil {
				return err
			}
		}
	}
	return nil
}
