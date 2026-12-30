package radio

import (
	"fmt"
	"strconv"
	"strings"
)

// Kenwood implements the ';'-terminated ASCII CAT protocol used by Kenwood,
// Elecraft (K3/K4/KX2/KX3), FlexRadio SmartSDR CAT, Expert/SunSDR, ELAD,
// QRP Labs, Xiegu and modern Yaesu radios. Dialect differences are flags.
type Kenwood struct {
	Family     string
	FreqDigits int    // FA/FB digit count: 11 (Kenwood), 9 or 8 (Yaesu)
	Yaesu      bool   // Yaesu mode codes and "MD0x" form
	CWText     string // command prefix for CAT CW: "KY " (Kenwood/Elecraft), "KY" (Yaesu), "" none
	TXCmd      string // "TX;" or "TX1;"
	RXCmd      string // "RX;" or "TX0;"
	// SubRX turns the sub receiver on and off ("SB" on Elecraft K3 and
	// K4: SB1; and SB0;), "" when there is none to switch.
	SubRX string
}

// NewElecraft returns the Kenwood dialect with the K3/K4 sub receiver.
func NewElecraft(family string) *Kenwood {
	k := NewKenwood(family)
	k.SubRX = "SB"
	return k
}

// NewKenwood returns the classic Kenwood dialect.
func NewKenwood(family string) *Kenwood {
	return &Kenwood{Family: family, FreqDigits: 11, CWText: "KY ", TXCmd: "TX;", RXCmd: "RX;"}
}

// NewYaesuCAT returns the modern Yaesu (FTDX101/FT991/FT710/FTDX10) dialect.
func NewYaesuCAT(family string) *Kenwood {
	return &Kenwood{Family: family, FreqDigits: 9, Yaesu: true, CWText: "KM", TXCmd: "TX1;", RXCmd: "TX0;"}
}

// NewYaesuCAT8 returns the same dialect for the radios whose FA/FB take 8
// digits (FTDX5000, FTDX3000, FTDX1200, FTDX9000, FT-2000, FT-950, FT-450D).
func NewYaesuCAT8(family string) *Kenwood {
	k := NewYaesuCAT(family)
	k.FreqDigits = 8
	return k
}

func (k *Kenwood) Name() string { return k.Family }

func (k *Kenwood) Poll() [][]byte {
	if k.Yaesu {
		return [][]byte{[]byte("FA;"), []byte("FB;"), []byte("MD0;"), []byte("TX;"), []byte("VS;"), []byte("FT;")}
	}
	// IF gives the receiving VFO's frequency; FA and FB both VFOs'.
	return [][]byte{[]byte("IF;"), []byte("FA;"), []byte("FB;")}
}

func (k *Kenwood) SetFreq(vfo int, hz float64) []byte {
	cmd := "FA"
	if vfo == 1 {
		cmd = "FB"
	}
	return []byte(fmt.Sprintf("%s%0*d;", cmd, k.FreqDigits, int64(hz)))
}

// kenwoodModes are the MD codes; "9" reads as DATA (FSK-R shares it).
var kenwoodModes = newModeTable([]modeCode[string]{
	{LSB, "1"}, {USB, "2"}, {CW, "3"}, {FM, "4"}, {AM, "5"}, {RTTY, "6"}, {CWR, "7"}, {Data, "9"}, {RTTYR, "9"},
}...)

var yaesuModes = newModeTable([]modeCode[string]{
	{LSB, "1"}, {USB, "2"}, {CW, "3"}, {FM, "4"}, {AM, "5"}, {RTTY, "6"}, {CWR, "7"}, {Data, "C"}, {DataR, "8"}, {RTTYR, "9"},
}...)

func (k *Kenwood) SetMode(m Mode) []byte {
	if k.Yaesu {
		if c, ok := yaesuModes.code(m); ok {
			return []byte("MD0" + c + ";")
		}
		return nil
	}
	if c, ok := kenwoodModes.code(m); ok {
		return []byte("MD" + c + ";")
	}
	return nil
}

// SetDataMode uses Yaesu's DATA-L/DATA-U modes (MD08/MD0C) and the
// plain sideband back; Kenwood's DA command turns data mode on and off
// on the sideband selected.
func (k *Kenwood) SetDataMode(sideband Mode, on bool) []byte {
	if sideband != LSB && sideband != USB {
		return nil
	}
	if k.Yaesu {
		m := sideband
		if on {
			m = map[Mode]Mode{LSB: DataR, USB: Data}[sideband]
		}
		return k.SetMode(m)
	}
	md := k.SetMode(sideband)
	if on {
		return append(md, "DA1;"...)
	}
	return append(md, "DA0;"...)
}

func (k *Kenwood) SetPTT(on bool) []byte {
	if on {
		return []byte(k.TXCmd)
	}
	return []byte(k.RXCmd)
}

func (k *Kenwood) SetSplit(on bool) []byte {
	if k.Yaesu {
		if on {
			return []byte("FT3;")
		}
		return []byte("FT2;")
	}
	if on {
		return []byte("FR0;FT1;")
	}
	return []byte("FR0;FT0;")
}

// SelectVFO sets the receiving and the transmitting VFO: FR and FT on
// Kenwood (FR first: it sets both), VS and FT2/FT3 on Yaesu; the sub
// receiver (SubRX) is on with both.
func (k *Kenwood) SelectVFO(rx, tx int, both bool) []byte {
	rx, tx = min(max(rx, 0), 1), min(max(tx, 0), 1)
	var out string
	if k.Yaesu {
		out = fmt.Sprintf("VS%d;FT%d;", rx, 2+tx)
	} else {
		out = fmt.Sprintf("FR%d;FT%d;", rx, tx)
	}
	if k.SubRX != "" {
		on := "0;"
		if both {
			on = "1;"
		}
		out += k.SubRX + on
	}
	return []byte(out)
}

// SendCW sends up to 24 characters per KY command.
func (k *Kenwood) SendCW(text string) []byte {
	if k.CWText == "" {
		return nil
	}
	text = strings.ToUpper(text)
	var b strings.Builder
	for len(text) > 0 {
		n := min(24, len(text))
		chunk := text[:n]
		text = text[n:]
		if k.Yaesu {
			b.WriteString("KM1" + chunk + ";KY1;")
			continue
		}
		b.WriteString(k.CWText + fmt.Sprintf("%-24s", chunk) + ";")
	}
	return []byte(b.String())
}

func (k *Kenwood) Split(buf []byte) ([][]byte, []byte) { return splitOn(buf, ';') }

func (k *Kenwood) Decode(f []byte, s *State) {
	str := string(f)
	if len(str) < 2 {
		return
	}
	cmd, arg := str[:2], str[2:]
	switch cmd {
	case "FA":
		if hz, err := strconv.ParseFloat(arg, 64); err == nil {
			s.FreqA = hz
		}
	case "FB":
		if hz, err := strconv.ParseFloat(arg, 64); err == nil {
			s.FreqB = hz
		}
	case "MD":
		if k.Yaesu && len(arg) == 2 {
			arg = arg[1:]
		}
		modes := kenwoodModes
		if k.Yaesu {
			modes = yaesuModes
		}
		if m, ok := modes.mode(arg); ok {
			s.Mode = m
		}
	case "TX":
		if k.Yaesu {
			s.TX = arg != "0"
		}
	case "VS":
		if k.Yaesu && arg != "" {
			s.ActiveVFO = vfoDigit(arg[0])
		}
	case "FT":
		// The transmitting VFO (0 A, 1 B): split when it is not the
		// receiving one.
		if arg != "" {
			s.Split = vfoDigit(arg[0]) != s.ActiveVFO
		}
	case "IF":
		decodeKenwoodIF(arg, s)
	}
}

// decodeKenwoodIF parses IF[f(11)][step(5)][rit(+/-5)][rit][xit][bank(1)][mem(2)][tx(1)][mode(1)][vfo(1)][scan(1)][split(1)]...
func decodeKenwoodIF(a string, s *State) {
	if len(a) < 31 {
		return
	}
	s.ActiveVFO = vfoDigit(a[28])
	if hz, err := strconv.ParseFloat(a[0:11], 64); err == nil {
		if s.ActiveVFO == 1 {
			s.FreqB = hz
		} else {
			s.FreqA = hz
		}
	}
	if off, err := strconv.Atoi(strings.TrimLeft(a[16:21], "+")); err == nil {
		s.RITOffset = off
	}
	s.RIT = a[21] == '1'
	s.TX = a[26] == '1'
	if m, ok := kenwoodModes.mode(string(a[27])); ok {
		s.Mode = m
	}
	s.Split = a[30] == '1'
}

// vfoDigit is a VFO digit as 0 (A, also memory and anything else) or 1 (B).
func vfoDigit(c byte) int {
	if c == '1' {
		return 1
	}
	return 0
}
