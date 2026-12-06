package band

import "strings"

// ModeFamily returns the Cabrillo mode family of a logged or radio mode:
// CW, PH (phone, including FM, AM and DV), RY (RTTY) or DG (other digital
// modes).
func ModeFamily(mode string) string {
	switch strings.ToUpper(strings.TrimSpace(mode)) {
	case "CW":
		return "CW"
	case "SSB", "USB", "LSB", "AM", "FM", "PH", "PHONE", "DV":
		return "PH"
	case "RTTY", "RY", "RTTY45", "RTTY50", "RTTY75":
		return "RY"
	}
	return "DG"
}
