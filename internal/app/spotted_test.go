package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestSpotted tells the operator of spots of our call: a person's each
// time, a skimmer's at most once per band in skimmerNoteGap, none for a
// self-spot, an old spot or another call. Our call is StatusOwn in the
// band map, which Ctrl+Up / Ctrl+Down skip.
func TestSpotted(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "c.opl"), "CQWW", scoring.Station{Call: "ES5TV", Grid: "KO29"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	events := s.Events.Subscribe()
	defer s.Events.Unsubscribe(events)

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	skim := func(spotter string, khz float64, snr int) cluster.Spot {
		return cluster.Spot{Spotter: spotter, Call: "ES5TV", FreqKHz: khz, Time: now, Skimmer: true, SNR: snr}
	}
	cases := []struct {
		name  string
		spot  cluster.Spot
		at    time.Time
		note  string // "" for no note
		event bool   // EventOwnSpot published
	}{
		{"person", cluster.Spot{Spotter: "OH6BG-1", Call: "es5tv", FreqKHz: 14025, Comment: " up 2 ", Time: now}, now,
			"Spotted by OH6BG-1 on 14025.0 at 12:00Z: up 2", true},
		{"skimmer", skim("DK8NE-#", 14025.1, 25), now, "Spotted by skimmer DK8NE-# on 14025.1, 25 dB", true},
		{"skimmer again on the band", skim("W3LPL-#", 14025, 18), now.Add(9 * time.Minute), "", true},
		{"skimmer on another band", skim("W3LPL-#", 7025, 0), now.Add(9 * time.Minute), "Spotted by skimmer W3LPL-# on 7025.0", true},
		{"skimmer after the gap", skim("W3LPL-#", 14025, 18), now.Add(11 * time.Minute), "Spotted by skimmer W3LPL-# on 14025.0, 18 dB", true},
		{"self-spot", cluster.Spot{Spotter: "ES5TV", Call: "ES5TV", FreqKHz: 21025, Time: now}, now, "", true},
		{"old", cluster.Spot{Spotter: "OH6BG", Call: "ES5TV", FreqKHz: 21025, Time: now}, now.Add(20 * time.Minute), "", true},
		{"another call", cluster.Spot{Spotter: "OH6BG", Call: "SM7IUN", FreqKHz: 21025, Time: now}, now, "", false},
	}
	for _, c := range cases {
		st.ownSpot(c.spot, c.at)
		select {
		case ev := <-events:
			got, ok := ev.Data.(Spotted)
			if !c.event || ev.Type != EventOwnSpot || !ok {
				t.Errorf("%s: event %s %T", c.name, ev.Type, ev.Data)
				continue
			}
			if got.Note != c.note {
				t.Errorf("%s: note %q, want %q", c.name, got.Note, c.note)
			}
		default:
			if c.event {
				t.Errorf("%s: no event", c.name)
			}
		}
	}

	if got := s.SpotStatus("es5tv", 14025); got != cluster.StatusOwn {
		t.Errorf("own call in the band map: status %v", got)
	}
	st.BandMap.Add(cluster.Spot{Call: "ES5TV", FreqKHz: 14030, Spotter: "OH6BG", Time: time.Now()})
	st.BandMap.Add(cluster.Spot{Call: "K1XM", FreqKHz: 14040, Spotter: "OH6BG", Time: time.Now()})
	if e, ok := st.BandMap.Next(14020, true, true); !ok || e.Call != "K1XM" {
		t.Errorf("next spot to work above 14020: %+v %v, want K1XM past our own", e, ok)
	}
}
