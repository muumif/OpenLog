// Package keyer sends CW: Morse encoding and timing, a WinKeyer driver,
// a serial-line (DTR/RTS) software keyer and CAT CW through the radio.
package keyer

import (
	"strings"
	"time"
)

// Morse code table (ITU plus common prosigns).
var morse = map[rune]string{
	'A': ".-", 'B': "-...", 'C': "-.-.", 'D': "-..", 'E': ".", 'F': "..-.", 'G': "--.", 'H': "....",
	'I': "..", 'J': ".---", 'K': "-.-", 'L': ".-..", 'M': "--", 'N': "-.", 'O': "---", 'P': ".--.",
	'Q': "--.-", 'R': ".-.", 'S': "...", 'T': "-", 'U': "..-", 'V': "...-", 'W': ".--", 'X': "-..-",
	'Y': "-.--", 'Z': "--..",
	'0': "-----", '1': ".----", '2': "..---", '3': "...--", '4': "....-", '5': ".....",
	'6': "-....", '7': "--...", '8': "---..", '9': "----.",
	'/': "-..-.", '?': "..--..", '.': ".-.-.-", ',': "--..--", '=': "-...-", '+': ".-.-.",
	'-': "-....-", '(': "-.--.", ')': "-.--.-", '\'': ".----.", ':': "---...", '@': ".--.-.",
	'<': ".-.-.",  // AR
	'>': "...-.-", // SK
	'!': "...-.",  // SN / understood
	'&': ".-...",  // AS
}

// Element is one key-down or key-up period.
type Element struct {
	Down     bool
	Duration time.Duration
}

// Timing parameters for software keying.
type Timing struct {
	WPM        int
	Weight     int // 50 = standard; dit length scaled by weight/50
	Farnsworth int // character speed when > WPM (0 = off)
}

// DitLength returns the PARIS dit duration.
func (t Timing) DitLength() time.Duration {
	wpm := t.WPM
	if wpm <= 0 {
		wpm = 25
	}
	return time.Duration(1200/wpm) * time.Millisecond
}

// Elements converts text to key timing. '~' inserts one dit of space and
// '|' half a dit. Weight lengthens key-down
// time and shortens the following gap so the overall speed is unchanged.
func Elements(text string, t Timing) []Element {
	dit := t.DitLength()
	weight := t.Weight
	if weight <= 0 {
		weight = 50
	}
	extra := dit*time.Duration(weight)/50 - dit // weight adjustment per element
	var out []Element
	for _, r := range strings.ToUpper(text) {
		switch r {
		case ' ':
			out = append(out, Element{false, 4 * dit}) // plus the 3-dit letter gap = 7
			continue
		case '~':
			out = append(out, Element{false, dit})
			continue
		case '|':
			out = append(out, Element{false, dit / 2})
			continue
		}
		code, ok := morse[r]
		if !ok {
			continue
		}
		for j, e := range code {
			length := dit
			if e == '-' {
				length = 3 * dit
			}
			gap := dit
			if j == len(code)-1 {
				gap = 3 * dit
			}
			out = append(out, Element{true, length + extra}, Element{false, gap - extra})
		}
	}
	return out
}

// Duration returns the total sending time of text.
func Duration(text string, t Timing) time.Duration {
	var d time.Duration
	for _, e := range Elements(text, t) {
		d += e.Duration
	}
	return d
}

// Encodable reports whether every character of text can be sent.
func Encodable(text string) bool {
	for _, r := range strings.ToUpper(text) {
		if _, ok := morse[r]; !ok && !strings.ContainsRune(" ~|", r) {
			return false
		}
	}
	return true
}
