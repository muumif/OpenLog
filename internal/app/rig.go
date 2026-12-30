package app

import (
	"fmt"

	"github.com/muumif/openlog/internal/radio"
)

// rig is what an entry line works: a radio and the VFO it listens on.
// Entry line n (1 or 2) works radio n, on whichever VFO it receives on; in
// SO2V line 1 works radio 1's VFO A and line 2 its VFO B.
type rig struct {
	r   *radio.Radio // nil when the radio is not connected
	i   int          // the radio's index in Station.Radios and Settings.Radios
	vfo int          // 0 = A, 1 = B, rxVFO the receiving one
}

// rxVFO is a rig's vfo for the VFO the radio receives on.
const rxVFO = -1

// vfoIn is the VFO (0 or 1) rg.vfo is in state s.
func (rg rig) vfoIn(s radio.State) int {
	if rg.vfo == rxVFO {
		return s.ActiveVFO
	}
	return rg.vfo
}

// radioIndex is the index in Station.Radios of radio n (1 or 2); 0 and
// anything out of range is radio 1.
func radioIndex(n int) int {
	if n == 2 {
		return 1
	}
	return 0
}

// rig is the rig of entry line n (1 or 2; 0 is 1).
func (st *Station) rig(n int) rig {
	i := radioIndex(n)
	if st.SO2V() {
		return rig{r: st.Radios[0], i: 0, vfo: i}
	}
	return rig{r: st.Radios[i], i: i, vfo: rxVFO}
}

// offsetKHz is radio i's transverter offset: what is added to the radio's
// frequency for the frequency on the air.
func (st *Station) offsetKHz(i int) float64 { return st.Settings.Radios[i].TransverterOffsetKHz }

// rigNow is the frequency on the air (the transverter offset added) and
// the mode the log takes from entry line n's rig; ok is false without a
// radio or before it has said its frequency.
func (st *Station) rigNow(n int) (khz float64, mode string, ok bool) {
	rg := st.rig(n)
	if rg.r == nil {
		return 0, "", false
	}
	s := st.shownState(rg.i, rg.r.State())
	vfo := rg.vfoIn(s)
	hz := s.Freq(vfo)
	if hz == 0 {
		return 0, "", false
	}
	return hz/1000 + st.offsetKHz(rg.i), st.vfoMode(rg.i, vfo, s).LogMode(), true
}

// QSY tunes radio n (1 or 2) to khz on the air (the radio to khz less its
// transverter offset) and, when mode is set, switches to that mode (a
// radio that cannot is left in its mode).
func (st *Station) QSY(n int, khz float64, mode string) error {
	rg := st.rig(n)
	if rg.r == nil {
		return fmt.Errorf("radio %d: %w", rg.i+1, ErrNoRadio)
	}
	if err := rg.r.SetFreq(rg.vfoIn(rg.r.State()), (khz-st.offsetKHz(rg.i))*1000); err != nil {
		return err
	}
	if mode != "" {
		rg.r.SetMode(radio.Mode(mode))
	}
	return nil
}

// SetRadioMode switches radio n (1 or 2) to mode m.
func (st *Station) SetRadioMode(n int, m radio.Mode) error {
	rg := st.rig(n)
	if rg.r == nil {
		return fmt.Errorf("radio %d: %w", rg.i+1, ErrNoRadio)
	}
	return rg.r.SetMode(m)
}

// catTX is the CAT keyer's radio: whichever radio transmits. A speed
// goes to every radio connected, so the next message on either is keyed
// at it, and Esc stops both.
type catTX struct{ st *Station }

func (c catTX) SendCW(text string) error {
	rg := c.st.rig(c.st.Focus().TX)
	if rg.r == nil {
		return fmt.Errorf("radio %d: %w", rg.i+1, ErrNoRadio)
	}
	return rg.r.SendCW(text)
}

func (c catTX) SetCWSpeed(wpm int) error { return c.each((*radio.Radio).SetCWSpeed, wpm) }
func (c catTX) StopCW() error {
	return c.each(func(r *radio.Radio, _ int) error { return r.StopCW() }, 0)
}

// each runs fn on every radio connected and returns the transmitting
// radio's error.
func (c catTX) each(fn func(*radio.Radio, int) error, arg int) error {
	tx := c.st.rig(c.st.Focus().TX).i
	var txErr error
	for i, r := range c.st.Radios {
		if r == nil {
			continue
		}
		if err := fn(r, arg); i == tx {
			txErr = err
		}
	}
	return txErr
}
