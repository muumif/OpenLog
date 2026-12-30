package radio

// YaesuLegacy implements the 5-byte binary CAT of older Yaesu radios
// (FT-817/818/857/897 "v11/v12" style): [p1 p2 p3 p4 opcode].
type YaesuLegacy struct {
	Family string
}

func (y *YaesuLegacy) Name() string { return y.Family }

// Poll reads frequency and mode (opcode 0x03 returns 5 bytes: 4 BCD freq + mode).
func (y *YaesuLegacy) Poll() [][]byte { return [][]byte{{0, 0, 0, 0, 0x03}} }

func (y *YaesuLegacy) SetFreq(vfo int, hz float64) []byte {
	if vfo != 0 {
		return nil
	}
	return append(bigBCD(hz), 0x01)
}

// yaesuLegacyModes are the mode bytes; 0x0A (DIG) reads as DATA.
var yaesuLegacyModes = newModeTable([]modeCode[byte]{
	{LSB, 0x00}, {USB, 0x01}, {CW, 0x02}, {CWR, 0x03}, {AM, 0x04}, {FM, 0x08}, {Data, 0x0A}, {RTTY, 0x0A},
}...)

func (y *YaesuLegacy) SetMode(m Mode) []byte {
	c, ok := yaesuLegacyModes.code(m)
	if !ok {
		return nil
	}
	return []byte{c, 0, 0, 0, 0x07}
}

func (y *YaesuLegacy) SetPTT(on bool) []byte {
	if on {
		return []byte{0, 0, 0, 0, 0x08}
	}
	return []byte{0, 0, 0, 0, 0x88}
}

func (y *YaesuLegacy) SetSplit(on bool) []byte {
	if on {
		return []byte{0, 0, 0, 0, 0x02}
	}
	return []byte{0, 0, 0, 0, 0x82}
}

func (y *YaesuLegacy) SendCW(string) []byte { return nil }

func (y *YaesuLegacy) Split(buf []byte) ([][]byte, []byte) {
	var frames [][]byte
	for len(buf) >= 5 {
		frames = append(frames, append([]byte(nil), buf[:5]...))
		buf = buf[5:]
	}
	return frames, buf
}

func (y *YaesuLegacy) Decode(f []byte, s *State) {
	if len(f) != 5 {
		return
	}
	s.FreqA = fromBigBCD(f[:4])
	if m, ok := yaesuLegacyModes.mode(f[4]); ok {
		s.Mode = m
	}
}
