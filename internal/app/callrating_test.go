package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/scoring"
)

// ratingLookup knows ES5TV and K1ABC, cannot be reached for W1XYZ and
// has no record of anything else.
type ratingLookup struct{ queries map[string]int }

func (f *ratingLookup) Lookup(_ context.Context, call string) (lookup.Result, error) {
	f.queries[call]++
	switch call {
	case "ES5TV", "K1ABC":
		return lookup.Result{Call: call, Name: "Op", Source: "QRZ.com"}, nil
	case "W1XYZ":
		return lookup.Result{}, errors.New("connection refused")
	}
	return lookup.Result{}, lookup.ErrNotFound
}

// TestRateCall checks the ratings against master.scp (which holds ES5TV
// and OH2BH, not K1ABC, ZZ9ZZZ or W1XYZ) with and without a lookup service.
func TestRateCall(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "c.opl"), "CQWW", scoring.Station{Call: "ES5TV"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	ctx := context.Background()

	// Without a lookup service the list alone decides.
	for call, want := range map[string]CallRating{
		"OH2BH": RatingKnown, "oh2bh/p": RatingKnown, "ZZ9ZZZ": RatingUnknown, "OH": RatingNone, "599": RatingNone,
	} {
		if got := st.RateCall(ctx, call); got != want {
			t.Errorf("no lookup: RateCall(%s) = %q, want %q", call, got, want)
		}
	}

	fake := &ratingLookup{queries: map[string]int{}}
	st.Lookup = &lookup.Cache{Service: fake}
	for _, tt := range []struct {
		call string
		want CallRating
	}{
		{"ES5TV", RatingKnown},      // both
		{"OH/ES5TV/P", RatingKnown}, // portable: base call
		{"OH2BH", RatingPartly},     // list only
		{"K1ABC", RatingPartly},     // lookup only
		{"ZZ9ZZZ", RatingUnknown},   // neither
		{"ZZ9ZZZ", RatingUnknown},   // not asked again
		{"W1XYZ", RatingUnknown},    // lookup unreachable: the list decides
	} {
		if got := st.RateCall(ctx, tt.call); got != tt.want {
			t.Errorf("RateCall(%s) = %q, want %q", tt.call, got, tt.want)
		}
	}
	if fake.queries["ZZ9ZZZ"] != 1 || fake.queries["ES5TV"] != 1 {
		t.Errorf("lookup queries %v: not-found and found answers should be cached", fake.queries)
	}
}

// TestLookupAnswersSharedByLogs checks that the manager keeps lookup
// answers in one file for all logs, and that saved answers rate a call
// without asking the service.
func TestLookupAnswersSharedByLogs(t *testing.T) {
	data := loadData(t)
	dir := t.TempDir()
	m, err := NewManager(filepath.Join(dir, "settings.json"), data.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	cfg := m.Settings()
	cfg.LogDir = dir
	cfg.Lookup.Service, cfg.Lookup.User, cfg.Lookup.Password = "hamqth", "user", "secret"
	if err := m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}

	if err := m.Create("", "CQWW", scoring.Station{Call: "ES5TV"}); err != nil {
		t.Fatal(err)
	}
	_, st := m.Current()
	saved := lookup.Entry{Result: lookup.Result{Call: "K1ABC", Source: "HamQTH"}, Fetched: time.Now()}
	if err := st.Lookup.Store.Put("K1ABC", saved); err != nil {
		t.Fatal(err)
	}

	if err := m.Create("", "CQWPX", scoring.Station{Call: "ES5TV"}); err != nil {
		t.Fatal(err)
	}
	_, st2 := m.Current()
	if st2.Lookup.Store != st.Lookup.Store {
		t.Error("the second log has its own lookup store")
	}
	if e, ok := st2.Lookup.Cached("K1ABC"); !ok || e.Result.Source != "HamQTH" {
		t.Errorf("second log: saved K1ABC %+v %v", e, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, LookupCacheName)); err != nil {
		t.Errorf("lookup cache file: %v", err)
	}
	// K1ABC: saved on HamQTH, not in master.scp; ZZ9ZZZ: no saved answer.
	if r, ok := st2.RateCallCached("K1ABC"); !ok || r != RatingPartly {
		t.Errorf("RateCallCached(K1ABC) = %q, %v", r, ok)
	}
	if r, ok := st2.RateCallCached("ZZ9ZZZ"); ok {
		t.Errorf("RateCallCached(ZZ9ZZZ) = %q without a saved answer", r)
	}
}
