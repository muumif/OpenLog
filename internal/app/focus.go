package app

import (
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/so2r"
)

// Lines is how many entry lines the station works: 2 in SO2V and SO2R,
// else 1.
func (st *Station) Lines() int {
	switch st.Settings.SO2R.Setup {
	case config.SetupSO2V, config.SetupSO2R:
		return 2
	}
	return 1
}

// SO2V reports whether the two entry lines are radio 1's VFOs A and B.
func (st *Station) SO2V() bool { return st.Settings.SO2R.Setup == config.SetupSO2V }

// Focus is the entry line with the keyboard, the radio that transmits and
// the radio heard. In SO2V the radios are radio 1's VFOs.
func (st *Station) Focus() so2r.Focus { return st.SO2R.Focus() }

// publishFocus tells the front ends where the focus is now.
func (st *Station) publishFocus() {
	if st.Session != nil {
		st.Session.Events.Publish(EventFocus, st.Focus())
	}
}

// FocusLine gives the keyboard to entry line n (1 or 2) and the receive
// audio to its radio; stereo stays as it was. While the operator listens
// to the other radio during a message, the audio follows when it ends.
func (st *Station) FocusLine(n int) error {
	if st.Lines() < 2 {
		n = 1
	}
	if !st.SO2R.SetLine(n) {
		return nil
	}
	defer st.publishFocus()
	st.mu.Lock()
	listening := st.listening
	st.mu.Unlock()
	if listening {
		return nil
	}
	return st.SO2R.SetRX(n, st.Focus().Stereo)
}

// SwapLine gives the keyboard to the other entry line.
func (st *Station) SwapLine() error { return st.FocusLine(so2r.Other(st.Focus().Line)) }

// SwapTX makes the other radio the one that transmits, leaving the
// keyboard where it is.
func (st *Station) SwapTX() error {
	if st.Lines() < 2 {
		return nil
	}
	return st.transmitOn(so2r.Other(st.Focus().TX))
}

// ToggleStereo hears both radios, or the focused line's alone again.
func (st *Station) ToggleStereo() error {
	if st.Lines() < 2 {
		return nil
	}
	st.mu.Lock()
	if st.listening { // set when the message ends
		st.listenStereo = !st.listenStereo
		st.mu.Unlock()
		return nil
	}
	st.mu.Unlock()
	f := st.Focus()
	defer st.publishFocus()
	return st.SO2R.SetRX(f.Line, !f.Stereo)
}

// sending reports whether a message is going out: the keyer is keying or
// the voice keyer playing.
func (st *Station) sending() bool {
	return st.Keyer != nil && st.Keyer.Busy() || st.DVK != nil && st.DVK.Playing()
}

// transmitOn makes radio n the one that transmits. A message going out on
// the other radio stops first: the usual SO2R way, the newest message
// wins.
func (st *Station) transmitOn(n int) error {
	if st.Lines() < 2 {
		n = 1
	}
	if st.Focus().TX == so2r.Num(n) {
		return nil
	}
	if st.sending() {
		st.Abort()
	}
	defer st.publishFocus()
	return st.SO2R.SetTX(n)
}

// listenPoll is how often the station checks whether a message is still
// going out, to give the audio back to the focused line; listenStart is
// how long a keyer may take to start keying.
var (
	listenPoll  = 50 * time.Millisecond
	listenStart = 150 * time.Millisecond
)

// listenOther routes the audio to the radio that does not transmit while
// a message goes out on radio tx, when the setting asks for it, and gives
// it back to the focused line when no message is going out any more.
func (st *Station) listenOther(tx int) {
	if !st.Settings.SO2R.ListenOther || st.Settings.SO2R.Setup != config.SetupSO2R {
		return
	}
	st.mu.Lock()
	if !st.listening {
		st.listening, st.listenStereo = true, st.Focus().Stereo
	}
	st.listenGen++
	gen := st.listenGen
	st.mu.Unlock()
	st.SO2R.SetRX(so2r.Other(tx), false)
	st.publishFocus()
	go st.listenBack(gen)
}

// listenBack gives the audio back to the focused line once no message is
// going out, unless a newer message took over (gen).
func (st *Station) listenBack(gen int) {
	done := st.ctx.Done()
	select {
	case <-done:
		return
	case <-time.After(listenStart):
	}
	for st.sending() {
		select {
		case <-done:
			return
		case <-time.After(listenPoll):
		}
	}
	st.mu.Lock()
	if gen != st.listenGen {
		st.mu.Unlock()
		return
	}
	st.listening = false
	stereo := st.listenStereo
	st.mu.Unlock()
	st.SO2R.SetRX(st.Focus().Line, stereo)
	st.publishFocus()
}

// vfoSwitch is the SO2V "controller": radio 1 transmits on VFO A, or on
// VFO B through split. The receive audio is the radio's own (dual
// watch), so SetRX does nothing.
type vfoSwitch struct{ r *radio.Radio }

func (v vfoSwitch) SetTX(n int) error             { return v.r.SetSplit(n == 2) }
func (v vfoSwitch) SetRX(so2r.RXMode) error       { return nil }
func (v vfoSwitch) SetAux(radio, value int) error { return nil }
func (v vfoSwitch) Name() string                  { return "VFO A/B" }
func (v vfoSwitch) Close() error                  { return nil } // the radio closes itself
