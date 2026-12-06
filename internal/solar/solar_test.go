package solar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// sample is a feed answer in the service's format.
const sample = `<?xml version="1.0" encoding="UTF-8" ?>
<solar>
	<solardata>
		<source url="http://www.hamqsl.com/solar.html">N0NBH</source>
		<updated> 05 Nov 2026 1307 GMT</updated>
		<solarflux>111</solarflux>
		<aindex> 22</aindex>
		<kindex> 5</kindex>
		<kindexnt>No Report</kindexnt>
		<xray>C1.2</xray>
		<sunspots>64</sunspots>
		<heliumline>116.2</heliumline>
		<protonflux>12</protonflux>
		<electonflux>2200</electonflux>
		<aurora> 2</aurora>
		<normalization>1.99</normalization>
		<latdegree>66.5</latdegree>
		<solarwind>346.9</solarwind>
		<magneticfield>  -2.1</magneticfield>
		<calculatedconditions>
			<band name="80m-40m" time="day">Fair</band>
			<band name="30m-20m" time="day">Good</band>
			<band name="80m-40m" time="night">Good</band>
			<band name="30m-20m" time="night">Poor</band>
		</calculatedconditions>
		<calculatedvhfconditions>
			<phenomenon name="vhf-aurora" location="northern_hemi">Band Closed</phenomenon>
			<phenomenon name="E-Skip" location="europe_6m">50MHz ES</phenomenon>
		</calculatedvhfconditions>
		<geomagfield>UNSETTLD</geomagfield>
		<signalnoise>S0-S1</signalnoise>
		<fof2></fof2>
		<muf>NoRpt</muf>
	</solardata>
</solar>`

func TestParseAndView(t *testing.T) {
	r, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 11, 5, 13, 7, 0, 0, time.UTC); !r.Updated.Equal(want) || r.Updated.Location() != time.UTC {
		t.Errorf("updated %v, want %v", r.Updated, want)
	}
	if r.ElectronFlux != "2200" || r.Bz != "-2.1" || r.KIndex != "5" {
		t.Errorf("report %+v", r)
	}
	v := r.View()
	lines := map[string]Line{}
	for _, l := range v.Lines {
		lines[l.Label] = l
	}
	for _, want := range []Line{
		{"Solar flux", "111", None},
		{"A index", "22", Fair},
		{"K index", "5", Poor},
		{"X-ray", "C1.2", Fair},
		{"Aurora latitude", "66.5°", None},
		{"Solar wind", "346.9 km/s", None},
		{"Bz", "-2.1 nT", None},
		{"Geomagnetic field", "UNSETTLD", Fair},
	} {
		if got := lines[want.Label]; got != want {
			t.Errorf("%s: %+v, want %+v", want.Label, got, want)
		}
	}
	for _, gone := range []string{"MUF", "foF2"} {
		if _, ok := lines[gone]; ok {
			t.Errorf("%s shown though not reported", gone)
		}
	}
	wantBands := []BandLine{
		{Bands: "80-40m", Day: "Fair", DayLevel: Fair, Night: "Good", NightLevel: Good},
		{Bands: "30-20m", Day: "Good", DayLevel: Good, Night: "Poor", NightLevel: Poor},
	}
	if len(v.Bands) != 2 || v.Bands[0] != wantBands[0] || v.Bands[1] != wantBands[1] {
		t.Errorf("bands %+v", v.Bands)
	}
	wantVHF := []Line{{"Aurora, northern hemisphere", "Band Closed", None}, {"Sporadic E, Europe 6 m", "50MHz ES", Good}}
	if len(v.VHF) != 2 || v.VHF[0] != wantVHF[0] || v.VHF[1] != wantVHF[1] {
		t.Errorf("VHF %+v", v.VHF)
	}
	if v.Source != "Data: N0NBH, hamqsl.com" {
		t.Errorf("source %q", v.Source)
	}

	if _, err := Parse(strings.NewReader("<html>busy</html>")); err == nil {
		t.Error("an HTML page parsed as a report")
	}
}

func TestLevels(t *testing.T) {
	for _, tt := range []struct {
		got, want Level
	}{
		{byNumber("3", 3, 4), Good}, {byNumber("4", 3, 4), Fair}, {byNumber("7", 3, 4), Poor}, {byNumber("x", 3, 4), None},
		{xrayLevel("A0.0"), Good}, {xrayLevel("B6.7"), Good}, {xrayLevel("M1.0"), Poor}, {xrayLevel("X2"), Poor}, {xrayLevel(""), None},
		{geomagLevel("VR QUIET"), Good}, {geomagLevel("ACTIVE"), Fair}, {geomagLevel("MIN STORM"), Poor},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}

func TestFeed(t *testing.T) {
	var hits atomic.Int32
	fail := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != "OpenLog test" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		if fail.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(sample))
	}))
	defer srv.Close()

	now := time.Date(2026, 11, 5, 14, 0, 0, 0, time.UTC)
	cache := filepath.Join(t.TempDir(), "solar.xml")
	f := &Feed{URL: srv.URL, UserAgent: "OpenLog test", CachePath: cache, now: func() time.Time { return now }}
	ctx := context.Background()

	if s := f.Get(ctx); !s.OK || s.Err != nil || s.Report.SolarFlux != "111" || hits.Load() != 1 {
		t.Fatalf("first get: %+v, %d hits", s, hits.Load())
	}
	now = now.Add(MaxAge - time.Minute)
	if f.Get(ctx); hits.Load() != 1 {
		t.Error("asked again within MaxAge")
	}

	// Stale and the service down: the old reading with the error, and no
	// new attempt until RetryAfter.
	fail.Store(true)
	now = now.Add(2 * time.Minute)
	if s := f.Get(ctx); !s.OK || s.Err == nil || s.Report.SolarFlux != "111" || hits.Load() != 2 {
		t.Errorf("get while down: %+v, %d hits", s, hits.Load())
	}
	now = now.Add(RetryAfter / 2)
	if f.Get(ctx); hits.Load() != 2 {
		t.Error("asked again before RetryAfter")
	}
	fail.Store(false)
	now = now.Add(RetryAfter)
	if s := f.Get(ctx); s.Err != nil || hits.Load() != 3 || !s.Fetched.Equal(now) {
		t.Errorf("get after recovery: %+v, %d hits", s, hits.Load())
	}

	// A new feed starts from the saved answer, dated when it was fetched.
	g := &Feed{URL: srv.URL, CachePath: cache, now: func() time.Time { return now.Add(time.Minute) }}
	if s := g.Get(ctx); !s.OK || s.Report.SolarFlux != "111" || hits.Load() != 3 || !s.Fetched.Equal(now) {
		t.Errorf("from cache: %+v (fetched %v), %d hits", s, s.Fetched, hits.Load())
	}
	if _, err := os.Stat(cache); err != nil {
		t.Error(err)
	}
}
