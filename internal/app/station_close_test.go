package app

import (
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestClosedStationIsGone: saving the settings replaces the station; the
// old ones no longer follow the log, so a QSO is broadcast once.
func TestClosedStationIsGone(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	dir := t.TempDir()
	m, err := NewManagerData(filepath.Join(dir, "settings.json"), loadData(t))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.UpdateSettings(func(c *config.Settings) { c.Broadcast.QSOs = pc.LocalAddr().String() })
	if err := m.Create(filepath.Join(dir, "a.opl"), "CQWW", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Current()
	followers := func() int {
		s.Events.mu.Lock()
		defer s.Events.mu.Unlock()
		return len(s.Events.subs)
	}
	waitOne := func() {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); followers() != 1; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d stations follow the log", followers())
			}
		}
	}
	waitOne()
	for range 3 {
		if err := m.SetSettings(m.Settings()); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(50 * time.Millisecond) // the new one subscribes
	waitOne()
	_, st := m.Current()
	if _, err := st.LogEntry(Entry{Call: "DL1ABC", FreqKHz: 14025, Mode: "CW", Rcvd: "14"}); err != nil {
		t.Fatal(err)
	}
	n, buf := 0, make([]byte, 9000)
	for {
		pc.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		k, _, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		if strings.Contains(string(buf[:k]), "contactinfo") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("one QSO was broadcast %d times", n)
	}
}
