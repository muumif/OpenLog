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

// State tracks SO2R focus for the UI and message routing.
type State struct {
	mu     sync.Mutex
	ctrl   Controller
	tx, rx int
	stereo bool
}

// NewState wraps a controller (which may be nil for SO1R).
func NewState(c Controller) *State { return &State{ctrl: c, tx: 1, rx: 1} }

// Close closes the controller's port, if there is a controller.
func (s *State) Close() error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	return s.ctrl.Close()
}

// Focus returns the radio with keyboard/TX focus.
func (s *State) Focus() (tx, rx int, stereo bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tx, s.rx, s.stereo
}

// SwapTX moves transmit focus to the other radio.
func (s *State) SwapTX() error {
	s.mu.Lock()
	s.tx = 3 - s.tx
	tx := s.tx
	s.mu.Unlock()
	if s.ctrl != nil {
		return s.ctrl.SetTX(tx)
	}
	return nil
}

// SetRXFocus selects RX radio and stereo mode.
func (s *State) SetRXFocus(radio int, stereo bool) error {
	s.mu.Lock()
	s.rx, s.stereo = radio, stereo
	s.mu.Unlock()
	if s.ctrl == nil {
		return nil
	}
	m := RXMode(radio - 1)
	if stereo {
		m += 2
	}
	return s.ctrl.SetRX(m)
}

// ToggleStereo flips stereo on the current RX radio.
func (s *State) ToggleStereo() error {
	_, rx, st := s.Focus()
	return s.SetRXFocus(rx, !st)
}
