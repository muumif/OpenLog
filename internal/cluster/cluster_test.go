package cluster

import (
	"testing"
	"time"
)

func TestParseSpot(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 40, 0, 0, time.UTC)
	s, ok := ParseSpot("DX de SM7IUN-#:   14025.0  K1XM         CW 25 dB 29 WPM CQ             1234Z", now)
	if !ok || s.Call != "K1XM" || s.FreqKHz != 14025 || !s.Skimmer || s.SNR != 25 || s.WPM != 29 || s.Time.Hour() != 12 {
		t.Errorf("%+v %v", s, ok)
	}
	s, ok = ParseSpot("DX de N2WQ:      7012.5  JA1ZZZ       loud                       2359Z", now)
	if !ok || s.Time.Day() != 27 {
		t.Errorf("yesterday spot: %+v", s)
	}
}

func TestBandMap(t *testing.T) {
	m := NewBandMap(30*time.Minute, func(call string, f float64) Status {
		if call == "W1AW" {
			return StatusDupe
		}
		return StatusNew
	})
	now := time.Now().UTC()
	m.Add(Spot{Call: "K1XM", FreqKHz: 14025, Time: now})
	m.Add(Spot{Call: "W1AW", FreqKHz: 14030, Time: now})
	m.Add(Spot{Call: "OLD", FreqKHz: 14040, Time: now.Add(-time.Hour)})
	m.Refresh(now)
	if n := len(m.Band("20", ByFrequency)); n != 2 {
		t.Errorf("entries %d", n)
	}
	if e, ok := m.Next(14000, true, true); !ok || e.Call != "K1XM" {
		t.Errorf("next %+v", e)
	}
	if _, ok := m.Next(14026, true, true); ok {
		t.Error("dupe should be skipped")
	}
}
