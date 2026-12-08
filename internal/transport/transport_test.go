package transport

import (
	"slices"
	"testing"
)

func TestParseConfig(t *testing.T) {
	for _, tc := range []struct {
		spec      string
		kind, dev string
		baud      int
		addr      string
	}{
		{"serial:/dev/cu.usbserial-1130", "serial", "/dev/cu.usbserial-1130", 0, ""},
		{"serial:/dev/ttyUSB0:38400", "serial", "/dev/ttyUSB0", 38400, ""},
		{"serial:COM3:4800", "serial", "COM3", 4800, ""},
		{"tcp:127.0.0.1:4532", "tcp", "", 0, "127.0.0.1:4532"},
		{"", "none", "", 0, ""},
	} {
		c, err := ParseConfig(tc.spec)
		if err != nil {
			t.Fatalf("%q: %v", tc.spec, err)
		}
		if c.Kind != tc.kind || c.Device != tc.dev || c.Baud != tc.baud || c.Address != tc.addr {
			t.Errorf("%q: %+v", tc.spec, c)
		}
	}
}

func TestCallOutOnly(t *testing.T) {
	got := callOutOnly([]string{"/dev/tty.usbserial-11320", "/dev/cu.usbserial-11320", "/dev/ttyUSB0", "/dev/tty.only", "COM3"})
	want := []string{"/dev/cu.usbserial-11320", "/dev/ttyUSB0", "/dev/tty.only", "COM3"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
