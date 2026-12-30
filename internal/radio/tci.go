package radio

import (
	"fmt"
	"strconv"
	"strings"
)

// TCI implements the Expert Electronics TCI text protocol (also used by
// Thetis and AetherSDR) where commands are "name:arg,arg;". The transport
// is a WebSocket; see TCIPort.
type TCI struct {
	Receiver int // trx index (0 = first radio)
}

func (t *TCI) Name() string { return "TCI" }

// Poll: TCI pushes state changes, so no polling is required after "start;".
func (t *TCI) Poll() [][]byte { return nil }

func (t *TCI) SetFreq(vfo int, hz float64) []byte {
	return []byte(fmt.Sprintf("vfo:%d,%d,%d;", t.Receiver, vfo, int64(hz)))
}

var tciModes = map[Mode]string{CW: "cw", CWR: "cw", LSB: "lsb", USB: "usb", AM: "am", FM: "nfm", RTTY: "digu", Data: "digu", DataR: "digl"}

func (t *TCI) SetMode(m Mode) []byte {
	if s, ok := tciModes[m]; ok {
		return []byte(fmt.Sprintf("modulation:%d,%s;", t.Receiver, s))
	}
	return nil
}

func (t *TCI) SetPTT(on bool) []byte {
	return []byte(fmt.Sprintf("trx:%d,%t;", t.Receiver, on))
}

func (t *TCI) SetSplit(on bool) []byte {
	return []byte(fmt.Sprintf("split_enable:%d,%t;", t.Receiver, on))
}

// SelectVFO transmits on VFO B with split; VFO A is always heard, and
// receiving on B (or both) turns on the receiver's second channel.
func (t *TCI) SelectVFO(rx, tx int, both bool) []byte {
	return []byte(fmt.Sprintf("split_enable:%d,%t;rx_channel_enable:%d,1,%t;", t.Receiver, tx == 1, t.Receiver, rx == 1 || both))
}

func (t *TCI) SendCW(text string) []byte {
	return []byte(fmt.Sprintf("cw_macros:%d,%s;", t.Receiver, strings.ReplaceAll(text, ";", " ")))
}

func (t *TCI) Split(buf []byte) ([][]byte, []byte) { return splitOn(buf, ';') }

func (t *TCI) Decode(f []byte, s *State) {
	name, args, _ := strings.Cut(strings.TrimSpace(string(f)), ":")
	a := strings.Split(args, ",")
	if len(a) == 0 || a[0] != strconv.Itoa(t.Receiver) {
		return
	}
	switch strings.ToLower(name) {
	case "vfo":
		if len(a) == 3 {
			hz, _ := strconv.ParseFloat(a[2], 64)
			if a[1] == "0" {
				s.FreqA = hz
			} else {
				s.FreqB = hz
			}
		}
	case "modulation":
		if len(a) == 2 {
			switch strings.ToLower(a[1]) {
			case "cw":
				s.Mode = CW
			case "lsb":
				s.Mode = LSB
			case "usb":
				s.Mode = USB
			case "am", "sam", "dsb":
				s.Mode = AM
			case "nfm", "wfm":
				s.Mode = FM
			case "digu":
				s.Mode = Data
			case "digl":
				s.Mode = DataR
			}
		}
	case "trx":
		if len(a) >= 2 {
			s.TX = a[1] == "true"
		}
	case "split_enable":
		if len(a) == 2 {
			s.Split = a[1] == "true"
		}
	case "rit_enable":
		if len(a) == 2 {
			s.RIT = a[1] == "true"
		}
	case "rit_offset":
		if len(a) == 2 {
			s.RITOffset, _ = strconv.Atoi(a[1])
		}
	}
}
