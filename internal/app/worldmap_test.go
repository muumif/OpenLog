package app

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/scoring"
)

func TestOwnSpots(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "c.opl"), "CQWW", scoring.Station{Call: "ES5TV", Grid: "KO29"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cfg := config.Defaults()
	cfg.Cluster.SpotAgeMin = 30
	st := StartStation(s, cfg)
	defer st.Close()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	spots := []struct {
		spot cluster.Spot
		kept bool
	}{
		{cluster.Spot{Spotter: "DK8NE-#", Call: "ES5TV", FreqKHz: 14025, Time: now.Add(-40 * time.Minute)}, true},
		{cluster.Spot{Spotter: "W3LPL-#", Call: "es5tv", FreqKHz: 7025, Time: now.Add(-5 * time.Minute)}, true},
		{cluster.Spot{Spotter: "DK8NE-#", Call: "ES5TV", FreqKHz: 21025, Time: now.Add(-2 * time.Minute)}, true}, // replaces the first
		{cluster.Spot{Spotter: "JA1ABC", Call: "SM7IUN", FreqKHz: 14025, Time: now}, false},                      // not us
		{cluster.Spot{Spotter: "JA1ABC", Call: "ES5TV", FreqKHz: 8060, Time: now}, false},                        // not a ham band
	}
	for _, sp := range spots {
		if got := st.addOwnSpot(sp.spot); got != sp.kept {
			t.Errorf("addOwnSpot(%+v) = %v", sp.spot, got)
		}
	}
	got := st.OwnSpots(now)
	if len(got) != 2 || got[0].Spotter != "W3LPL-#" || got[0].Band != "40" || got[1].Band != "15" {
		t.Fatalf("own spots %+v", got)
	}
	if got[0].Pos.Lon > -60 || got[1].Pos.Lon < 5 { // USA west, Germany east
		t.Errorf("spotter positions %+v %+v", got[0].Pos, got[1].Pos)
	}
	if late := st.OwnSpots(now.Add(26 * time.Minute)); len(late) != 1 || late[0].Band != "15" {
		t.Errorf("after 26 minutes %+v, want the 15 m spot", late)
	}

	if img := st.WorldMap(context.Background(), image.Pt(640, 320), now, cfg.WorldMap, [2]string{"15", "40"}, nil); img.Image.Bounds().Dx() != 640 {
		t.Fatalf("world map %v", img.Image.Bounds())
	}
}

// fakeLookup answers like QRZ.com for a few calls and counts queries.
type fakeLookup struct{ queries int }

func (f *fakeLookup) Lookup(_ context.Context, call string) (lookup.Result, error) {
	f.queries++
	switch call {
	case "K1ABC":
		return lookup.Result{Call: call, Grid: "FN42li", Source: "QRZ.com"}, nil
	case "ES5TV":
		return lookup.Result{Call: call, Grid: "KO38", Source: "QRZ.com"}, nil
	}
	return lookup.Result{}, errors.New("not found")
}

func TestLocate(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "c.opl"), "CQWW", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	ctx := context.Background()

	// Without a lookup service: the country file.
	if l := st.Locate(ctx, "K1ABC", ""); !l.OK || l.Source != "country" || l.Country != "United States" || l.Grid != "" {
		t.Errorf("country fallback %+v", l)
	}
	if h := st.Home(ctx); !h.OK || h.Source != "country" || h.Country != "Estonia" {
		t.Errorf("home %+v", h)
	}

	fake := &fakeLookup{}
	st.Lookup = &lookup.Cache{Service: fake}
	tests := []struct {
		call, grid, source, wantGrid string
	}{
		{"K1ABC", "", "QRZ.com", "FN42li"},
		{"K1ABC", "fn31", "exchange", "FN31"}, // the exchange wins
		{"W1XYZ", "", "country", ""},          // not on QRZ.com
		{"W1XYZ", "", "country", ""},          // not asked again
	}
	for _, tt := range tests {
		l := st.Locate(ctx, tt.call, tt.grid)
		if !l.OK || l.Source != tt.source || l.Grid != tt.wantGrid {
			t.Errorf("Locate(%s, %q) = %+v", tt.call, tt.grid, l)
		}
	}
	// Home KO38 (QRZ.com) to FN42li: about 6 800 km at 300°.
	l := st.Locate(ctx, "K1ABC", "")
	if l.Km < 6500 || l.Km > 7100 || l.Bearing < 290 || l.Bearing > 310 {
		t.Errorf("K1ABC from KO38: %.0f km %.0f°", l.Km, l.Bearing)
	}
	if fake.queries != 3 { // K1ABC, W1XYZ, ES5TV once each
		t.Errorf("%d lookups, want 3", fake.queries)
	}
	if g := ExchangeGrid(Entry{Rcvd: "59 001", RecInfo: "KO29hk"}); g != "KO29hk" {
		t.Errorf("ExchangeGrid = %q", g)
	}
	if g := ExchangeGrid(Entry{Rcvd: "14", RecInfo: "DL"}); g != "" {
		t.Errorf("ExchangeGrid without a locator = %q", g)
	}
}
