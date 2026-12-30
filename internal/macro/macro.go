// Package macro expands {name} placeholders in function-key messages
// (CW, RTTY, voice), ADIF templates and other texts. docs/COMMANDS.md
// lists the names.
package macro

import (
	"sort"
	"strings"
)

// Resolver returns the value of a placeholder name, given without the
// braces and in lower case (e.g. "mycall"). ok is false for unknown
// names, which are left as typed.
type Resolver func(name string) (value string, ok bool)

// Map is a simple Resolver backed by a map with lower-case keys.
func Map(m map[string]string) Resolver {
	return func(name string) (string, bool) {
		v, ok := m[strings.ToLower(name)]
		return v, ok
	}
}

// Chain tries resolvers in order.
func Chain(rs ...Resolver) Resolver {
	return func(name string) (string, bool) {
		for _, r := range rs {
			if r == nil {
				continue
			}
			if v, ok := r(name); ok {
				return v, true
			}
		}
		return "", false
	}
}

// Expand replaces every {name} in text whose name r knows. Names are
// matched case-insensitively; unknown names and unclosed braces stay as
// they are.
func Expand(text string, r Resolver) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(text, '{')
		if i < 0 {
			b.WriteString(text)
			return b.String()
		}
		j := strings.IndexByte(text[i+1:], '}')
		if j < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:i])
		name := text[i+1 : i+1+j]
		if v, ok := r(strings.ToLower(name)); ok && IsName(name) {
			b.WriteString(v)
		} else {
			b.WriteString(text[i : i+2+j])
		}
		text = text[i+2+j:]
	}
}

// IsName reports whether s can be a placeholder name: letters, digits
// and '_', starting with a letter.
func IsName(s string) bool {
	for i, c := range s {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || !(c >= '0' && c <= '9' || c == '_')) {
			return false
		}
	}
	return s != ""
}

// Names returns the placeholder names in text that r resolves.
func Names(text string, r Resolver) []string {
	seen := map[string]bool{}
	Expand(text, func(n string) (string, bool) {
		v, ok := r(n)
		if ok {
			seen[n] = true
		}
		return v, ok
	})
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Placeholder is a {name} a message or template may use.
type Placeholder struct {
	Name string // without braces, lower case
	Help string // what it becomes
}

// Placeholders are the names every contest knows, in the order help and
// docs list them. A contest adds its exchange field ids ({zone}, {dok}…),
// which become what was received in that field.
var Placeholders = []Placeholder{
	{"mycall", "my callsign"},
	{"call", "the worked station's callsign as entered"},
	{"corrected", "the callsign as entered now (to send a corrected call)"},
	{"rst", "report sent (599 / 59 when empty)"},
	{"rst_cut", "report sent in cut numbers, 9 as N and 0 as T (5NN)"},
	{"rst_rcvd", "report received"},
	{"serial", "serial number sent, three digits (001)"},
	{"serial_nopad", "serial number sent, no leading zeros"},
	{"serial2", "serial number sent, two digits (01)"},
	{"exchange_or_serial", "my exchange, or the serial number when I have none"},
	{"exchange_or_itu_zone", "my exchange, or my ITU zone when I have none"},
	{"exchange", "my exchange (contest configuration)"},
	{"state", "my state or province"},
	{"grid", "my locator"},
	{"grid4", "my locator, four characters"},
	{"cq_zone", "my CQ zone"},
	{"itu_zone", "my ITU zone"},
	{"country", "my country prefix"},
	{"name", "my name"},
	{"power", "my power category"},
	{"class", "my class"},
	{"operator", "the operator's callsign"},
	{"freq", "frequency in kHz"},
	{"band", "band"},
	{"mode", "mode"},
	{"time", "QSO time, HHMM UTC"},
	{"radio", "the entry line's radio, 1 or 2 (in SO2V 1 for VFO A, 2 for VFO B)"},
	{"otherfreq", "the other entry line's frequency in kHz, to send a station there (empty with one line)"},
	{"log", "log the QSO (as Enter)"},
	{"f1", "send another function key message: {f1} … {f12}"},
}

// IsPlaceholder reports whether name is one of Placeholders, f1 … f12
// included.
func IsPlaceholder(name string) bool {
	if IsFKey(name) {
		return true
	}
	for _, p := range Placeholders {
		if p.Name == name {
			return true
		}
	}
	return false
}

// MarkLog is the marker {log} expands to: log the QSO, as Enter would.
// Senders (CW keyer, voice keyer) act on markers instead of sending them.
const MarkLog = "\x00log\x00"

// ControlResolver resolves the control placeholders: {log} and {f1} to
// {f12} (send that function key's message) become markers.
func ControlResolver(name string) (string, bool) {
	switch {
	case name == "log":
		return MarkLog, true
	case IsFKey(name):
		return "\x00" + name + "\x00", true
	}
	return "", false
}

// IsFKey reports whether name is f1 … f12.
func IsFKey(name string) bool {
	if len(name) < 2 || name[0] != 'f' {
		return false
	}
	n := 0
	for _, c := range name[1:] {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n >= 1 && n <= 12 && name[1] != '0'
}

// Display shows expanded text with its markers written as placeholders
// again ("TU {log}"), for status lines.
func Display(s string) string {
	var b strings.Builder
	for _, part := range SplitControls(s) {
		if strings.HasPrefix(part, "\x00") {
			part = "{" + strings.Trim(part, "\x00") + "}"
		}
		b.WriteString(part)
	}
	return b.String()
}

// SplitControls splits expanded text into plain text runs and control
// markers, returning e.g. ["TU ", "\x00log\x00", " K1XM"].
func SplitControls(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, 0)
		if i < 0 {
			out = append(out, s)
			break
		}
		if i > 0 {
			out = append(out, s[:i])
		}
		j := strings.IndexByte(s[i+1:], 0)
		if j < 0 {
			out = append(out, s[i:])
			break
		}
		out = append(out, s[i:i+j+2])
		s = s[i+j+2:]
	}
	return out
}
