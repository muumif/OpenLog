package cluster

import (
	"slices"
	"strings"

	"github.com/muumif/openlog/internal/band"
)

// Spot mode groups, as the spot filters offer them. They are the
// Cabrillo mode families of band.ModeFamily.
const (
	ModeCW      = "CW"
	ModePhone   = "PH" // SSB, AM, FM, digital voice
	ModeRTTY    = "RY"
	ModeDigital = "DG" // FT8, FT4, PSK and the other data modes
)

// Modes are the spot mode groups in the order the filters list them.
var Modes = []string{ModeCW, ModePhone, ModeRTTY, ModeDigital}

// ModeLabel is the name a filter shows for a mode group.
func ModeLabel(mode string) string {
	switch mode {
	case ModeCW:
		return "CW"
	case ModePhone:
		return "Phone"
	case ModeRTTY:
		return "RTTY"
	case ModeDigital:
		return "Digital (FT8, FT4, PSK …)"
	}
	return mode
}

// commentModes are the words of a spot comment that name its mode.
var commentModes = map[string]string{
	"CW":  ModeCW,
	"SSB": ModePhone, "USB": ModePhone, "LSB": ModePhone, "AM": ModePhone, "FM": ModePhone,
	"PHONE": ModePhone, "DV": ModePhone,
	"RTTY": ModeRTTY, "RY": ModeRTTY,
	"FT8": ModeDigital, "FT4": ModeDigital, "PSK": ModeDigital, "PSK31": ModeDigital, "PSK63": ModeDigital,
	"BPSK": ModeDigital, "BPSK31": ModeDigital, "JT65": ModeDigital, "JT9": ModeDigital, "JS8": ModeDigital,
	"MSK144": ModeDigital, "Q65": ModeDigital, "FSK441": ModeDigital, "OLIVIA": ModeDigital,
	"MFSK": ModeDigital, "WSPR": ModeDigital, "SSTV": ModeDigital, "DIGI": ModeDigital, "DATA": ModeDigital,
}

// SpotMode is the mode group of a spot: the first mode word of its
// comment ("CW 25 dB 29 WPM", "FT8 -12 dB"), else the band plan's mode
// at its frequency, else "" (unknown, which the filters let through).
func SpotMode(s Spot) string {
	for _, w := range strings.FieldsFunc(strings.ToUpper(s.Comment), func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) {
		if m, ok := commentModes[w]; ok {
			return m
		}
	}
	m, ok := band.DefaultPlan.ModeAt(s.FreqKHz)
	if !ok {
		return ""
	}
	switch m {
	case "CW":
		return ModeCW
	case "RTTY": // the plan's digital segment
		return ModeRTTY
	}
	return ModePhone
}

// ModeFilter lists the mode groups whose spots are left out; empty
// lets every spot through.
type ModeFilter []string

// Pass reports whether a spot of the mode group gets through. A spot of
// unknown mode always does.
func (f ModeFilter) Pass(mode string) bool { return mode == "" || !slices.Contains(f, mode) }

// CleanModes is a filter with only known mode groups, each once, in the
// order of Modes.
func CleanModes(modes []string) ModeFilter {
	out := ModeFilter{}
	for _, m := range Modes {
		if slices.ContainsFunc(modes, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), m) }) {
			out = append(out, m)
		}
	}
	return out
}
