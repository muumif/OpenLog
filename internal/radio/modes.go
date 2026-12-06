package radio

// modeTable maps modes to one radio family's mode codes and back. Some
// modes share a code (e.g. DATA and RTTY-R); decoding such a code gives
// the mode listed first for it, so the result never depends on map order.
type modeTable[C comparable] struct {
	enc map[Mode]C
	dec map[C]Mode
}

// modeCode is one entry of a modeTable.
type modeCode[C comparable] struct {
	mode Mode
	code C
}

func newModeTable[C comparable](codes ...modeCode[C]) modeTable[C] {
	t := modeTable[C]{enc: map[Mode]C{}, dec: map[C]Mode{}}
	for _, c := range codes {
		t.enc[c.mode] = c.code
		if _, seen := t.dec[c.code]; !seen {
			t.dec[c.code] = c.mode
		}
	}
	return t
}

// code is the radio's code for mode m.
func (t modeTable[C]) code(m Mode) (C, bool) {
	c, ok := t.enc[m]
	return c, ok
}

// mode is the mode a radio code stands for.
func (t modeTable[C]) mode(c C) (Mode, bool) {
	m, ok := t.dec[c]
	return m, ok
}
