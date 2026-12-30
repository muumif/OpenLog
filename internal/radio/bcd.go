package radio

import "slices"

// Binary-coded decimal: two decimal digits a byte, the higher one in the
// upper four bits. Icom CI-V sends frequencies with the lowest digits
// first, the older Yaesu CAT with the highest first.

// BCD encodes hz as 5 little-endian BCD bytes (Icom CI-V).
func BCD(hz float64) []byte { return toBCD(int64(hz), 5) }

// FromBCD decodes little-endian BCD bytes.
func FromBCD(b []byte) float64 { return float64(fromBCD(b)) }

// bigBCD encodes 10 Hz units as 4 big-endian BCD bytes (older Yaesu CAT).
func bigBCD(hz float64) []byte {
	b := toBCD(int64(hz/10), 4)
	slices.Reverse(b)
	return b
}

// fromBigBCD decodes big-endian BCD bytes of 10 Hz units into Hz.
func fromBigBCD(b []byte) float64 {
	r := slices.Clone(b)
	slices.Reverse(r)
	return float64(fromBCD(r) * 10)
}

// toBCD writes n as size little-endian BCD bytes.
func toBCD(n int64, size int) []byte {
	out := make([]byte, size)
	for i := range out {
		lo := n % 10
		n /= 10
		hi := n % 10
		n /= 10
		out[i] = byte(hi<<4 | lo)
	}
	return out
}

// fromBCD reads little-endian BCD bytes.
func fromBCD(b []byte) int64 {
	var n, mul int64 = 0, 1
	for _, x := range b {
		n += int64(x&0x0F) * mul
		mul *= 10
		n += int64(x>>4) * mul
		mul *= 10
	}
	return n
}
