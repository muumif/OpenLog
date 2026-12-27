package network

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// TestSendContact checks the band and report fields against N1MM's
// description of its contactinfo packet.
func TestSendContact(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	c, err := DialBroadcast(pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := &Broadcaster{QSOs: c}
	defer b.Close()
	for khz, band := range map[float64]string{1825: "1.8", 3799: "3.5", 7025: "7", 14025: "14", 29000: "28", 52000: "50"} {
		if err := b.SendContact("CQWW", "K1ABC", &qso.QSO{Call: "DL1ABC", FreqKHz: khz, Mode: "CW", RST: "599", RSTRcvd: "339"}); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 9000)
		pc.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"<band>" + band + "</band>", "<snt>599</snt>", "<rcv>339</rcv>"} {
			if !strings.Contains(string(buf[:n]), want) {
				t.Errorf("%.0f kHz: no %s in %s", khz, want, buf[:n])
			}
		}
	}
}
