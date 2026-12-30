package app

import (
	"fmt"

	"github.com/muumif/openlog/internal/radio"
)

// rig is what an entry line works: a radio and the VFO it listens on.
// Entry line n (1 or 2) works radio n's VFO A.
type rig struct {
	r   *radio.Radio // nil when the radio is not connected
	i   int          // the radio's index in Station.Radios and Settings.Radios
	vfo int          // 0 = A, 1 = B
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
	return rig{r: st.Radios[i], i: i}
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
	hz := s.FreqA
	if rg.vfo == 1 {
		hz = s.FreqB
	}
	if hz == 0 {
		return 0, "", false
	}
	return hz/1000 + st.offsetKHz(rg.i), s.Mode.LogMode(), true
}

// QSY tunes radio n (1 or 2) to khz on the air (the radio to khz less its
// transverter offset) and, when mode is set, switches to that mode (a
// radio that cannot is left in its mode).
func (st *Station) QSY(n int, khz float64, mode string) error {
	rg := st.rig(n)
	if rg.r == nil {
		return fmt.Errorf("radio %d: %w", rg.i+1, ErrNoRadio)
	}
	if err := rg.r.SetFreq(rg.vfo, (khz-st.offsetKHz(rg.i))*1000); err != nil {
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

// txIndex is the index in Radios of the radio the station transmits on:
// that of the entry whose message went out last (SendMessage).
func (st *Station) txIndex() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.tx
}

// setTX makes radio n (1 or 2) the one the station transmits on.
func (st *Station) setTX(n int) {
	st.mu.Lock()
	st.tx = radioIndex(n)
	st.mu.Unlock()
}

// catTX is the CAT keyer's radio: whichever radio transmits. A speed
// goes to every radio connected, so the next message on either is keyed
// at it, and Esc stops both.
type catTX struct{ st *Station }

func (c catTX) SendCW(text string) error {
	r := c.st.Radios[c.st.txIndex()]
	if r == nil {
		return fmt.Errorf("radio %d: %w", c.st.txIndex()+1, ErrNoRadio)
	}
	return r.SendCW(text)
}

func (c catTX) SetCWSpeed(wpm int) error { return c.each((*radio.Radio).SetCWSpeed, wpm) }
func (c catTX) StopCW() error {
	return c.each(func(r *radio.Radio, _ int) error { return r.StopCW() }, 0)
}

// each runs fn on every radio connected and returns the transmitting
// radio's error.
func (c catTX) each(fn func(*radio.Radio, int) error, arg int) error {
	tx := c.st.txIndex()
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
