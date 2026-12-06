package cty

import (
	"strings"
	"unicode"
)

// ignoredSuffixes never change the country of a callsign.
var ignoredSuffixes = map[string]bool{
	"P": true, "M": true, "MM": true, "AM": true, "QRP": true, "QRPP": true,
	"A": true, "B": true, "LH": true, "J": true, "R": true, "N": true, "T": true,
}

// EffectivePrefixSource returns the part of a callsign that determines its
// country: "DL/K1ABC" -> "DL", "K1ABC/4" -> "K4", "K1ABC/P" -> "K1ABC".
func EffectivePrefixSource(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	parts := strings.Split(call, "/")
	switch len(parts) {
	case 1:
		return call
	case 2:
		a, b := parts[0], parts[1]
		if ignoredSuffixes[b] {
			return a
		}
		if len(b) == 1 && unicode.IsDigit(rune(b[0])) {
			return replaceAreaDigit(a, b[0])
		}
		// The shorter part is normally the prefix (DL/K1ABC, K1ABC/VE3).
		if len(a) <= len(b) {
			return a
		}
		return b
	default:
		// e.g. DL/K1ABC/P: drop ignorable suffixes and retry.
		trimmed := parts[:0:0]
		for i, p := range parts {
			if i > 0 && ignoredSuffixes[p] {
				continue
			}
			trimmed = append(trimmed, p)
		}
		if len(trimmed) == len(parts) {
			return parts[0]
		}
		return EffectivePrefixSource(strings.Join(trimmed, "/"))
	}
}

// replaceAreaDigit swaps the call-area digit: K1ABC + '4' -> K4.
func replaceAreaDigit(call string, d byte) string {
	for i := len(call) - 1; i >= 0; i-- {
		if call[i] >= '0' && call[i] <= '9' {
			j := i
			for j > 0 && call[j-1] >= '0' && call[j-1] <= '9' {
				j--
			}
			return call[:j] + string(d)
		}
	}
	return call + string(d)
}

// BaseCall strips portable prefixes and suffixes: "DL/K1ABC/P" -> "K1ABC".
func BaseCall(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	parts := strings.Split(call, "/")
	best := ""
	for _, p := range parts {
		if len(p) > len(best) && !ignoredSuffixes[p] {
			best = p
		}
	}
	if best == "" {
		return call
	}
	return best
}

// IsValidCallsign reports whether s looks like an amateur callsign
// (contains at least one letter and one digit, only A-Z, 0-9 and '/').
func IsValidCallsign(s string) bool {
	if len(s) < 3 {
		return false
	}
	hasDigit, hasLetter := false, false
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			hasDigit = true
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c == '/':
		default:
			return false
		}
	}
	return hasDigit && hasLetter && !strings.HasPrefix(s, "/") && !strings.HasSuffix(s, "/")
}

// WPXPrefix computes the CQ WPX prefix of a callsign:
// "K1ABC" -> "K1", "N8BJQ/KH9" -> "KH9", "PA/OK1XYZ" -> "PA0",
// "W8AB/6" -> "W6", "RAEM" (no digit) -> "RA0".
func WPXPrefix(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	parts := strings.Split(call, "/")
	var kept []string
	for i, p := range parts {
		if i > 0 && ignoredSuffixes[p] {
			continue
		}
		kept = append(kept, p)
	}
	switch len(kept) {
	case 0:
		return ""
	case 1:
		return prefixOf(kept[0])
	}
	a, b := kept[0], kept[1]
	if len(b) == 1 && b[0] >= '0' && b[0] <= '9' {
		return replaceAreaDigit(prefixOf(a), b[0])
	}
	p := a
	if len(b) < len(a) {
		p = b
	}
	if !strings.ContainsAny(p, "0123456789") {
		return p + "0"
	}
	return p
}

// prefixOf returns letters/digits up to and including the last digit group
// before the suffix; calls without digits get a "0" appended to the first two letters.
func prefixOf(call string) string {
	last := -1
	for i := 0; i < len(call); i++ {
		if call[i] >= '0' && call[i] <= '9' {
			last = i
		}
	}
	if last < 0 {
		if len(call) >= 2 {
			return call[:2] + "0"
		}
		return call + "0"
	}
	return call[:last+1]
}
