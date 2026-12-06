package web

import (
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
)

func TestWorldMapEndpoints(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	sh := NewShell(m)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/api/app/worldmap.png", ""); w.Code != http.StatusConflict {
		t.Errorf("map without a log: %d", w.Code)
	}
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES5TV", Grid: "KO38"}); err != nil {
		t.Fatal(err)
	}
	w := do("PUT", "/api/app/worldmap", `{"gray_line":true,"twilight":"civil","spotters":"all","projection":"azimuthal","zoom":9}`)
	if w.Code != http.StatusOK || m.Settings().WorldMap.Projection != "azimuthal" || m.Settings().WorldMap.Zoom != 3 {
		t.Fatalf("PUT options: %d %s, saved %+v", w.Code, w.Body, m.Settings().WorldMap)
	}
	w = do("GET", "/api/app/worldmap.png?w=400&h=300&freq=14025", "")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("map: %d %s", w.Code, w.Body)
	}
	if f := w.Header().Get("X-Map-Frame"); !strings.Contains(f, `"lon_span":`) || !strings.Contains(f, `"center":`) {
		t.Errorf("map frame header %q", f)
	}
	w = do("GET", "/api/app/worldmap/locate?call=K1ABC&grid=FN42", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"grid":"FN42","source":"exchange","country":"United States"`) ||
		!strings.Contains(w.Body.String(), `"home":{"call":"ES5TV","ok":true`) {
		t.Errorf("locate: %d %s", w.Code, w.Body)
	}
	w = do("GET", "/api/app/worldmap.png?w=400&h=300&freq=14025&call=K1ABC", "")
	img, err := png.Decode(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 300 || b.Dy() != 300 {
		t.Errorf("azimuthal map %v, want 300×300", b)
	}
	if f := w.Header().Get("X-Map-Frame"); !strings.Contains(f, `"max_dist":`) || strings.Contains(f, `"max_dist":0}`) {
		t.Errorf("azimuthal frame header %q", f)
	}

	// plain=1 is the same picture without country prefixes.
	if w = do("PUT", "/api/app/worldmap", `{"gray_line":true,"projection":"mercator","zoom":1,"prefixes":true}`); w.Code != http.StatusOK || !m.Settings().WorldMap.Prefixes {
		t.Fatalf("PUT prefixes: %d %s", w.Code, w.Body)
	}
	full := do("GET", "/api/app/worldmap.png?w=600&h=300", "")
	plain := do("GET", "/api/app/worldmap.png?w=600&h=300&plain=1", "")
	if full.Header().Get("X-Map-Frame") != plain.Header().Get("X-Map-Frame") || full.Body.String() == plain.Body.String() {
		t.Errorf("plain map: same frame %v, same picture %v", full.Header().Get("X-Map-Frame") == plain.Header().Get("X-Map-Frame"), full.Body.String() == plain.Body.String())
	}

	// The Solar data panel, from a stand-in for the feed.
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<solar><solardata><updated> 05 Nov 2026 1307 GMT</updated><solarflux>111</solarflux><kindex> 5</kindex>` +
			`<calculatedconditions><band name="80m-40m" time="day">Fair</band></calculatedconditions></solardata></solar>`))
	}))
	defer feed.Close()
	m.Solar().URL = feed.URL
	if w = do("GET", "/api/app/solar", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) ||
		!strings.Contains(w.Body.String(), `{"label":"K index","value":"5","level":"poor"}`) ||
		!strings.Contains(w.Body.String(), `{"bands":"80-40m","day":"Fair","day_level":"fair","night":""}`) {
		t.Errorf("solar: %d %s", w.Code, w.Body)
	}

	// The Rate window's lines, as the desktop draws them.
	w = do("GET", "/api/rate", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `{"label":"Over 10 QSOs","value":"--"}`) ||
		!strings.Contains(w.Body.String(), `{"label":"Running","value":"0","group":true}`) {
		t.Errorf("rate: %d %s", w.Code, w.Body)
	}

	// The entry line's call rating (no lookup service: master.scp decides).
	for call, want := range map[string]string{"OH2BH": `"rating":"known"`, "ZZ9ZZZ": `"rating":"unknown"`} {
		for _, cached := range []string{"false", "true"} {
			if w = do("POST", "/api/rate-call", `{"call":"`+call+`","cached":`+cached+`}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
				t.Errorf("rate-call %s cached %s: %d %s", call, cached, w.Code, w.Body)
			}
		}
	}
}
