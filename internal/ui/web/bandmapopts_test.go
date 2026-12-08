package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/scoring"
)

func TestBandMapOptsEndpoints(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES5TV", Grid: "KO38"}); err != nil {
		t.Fatal(err)
	}
	sh := NewShell(m)
	do := func(method, path, body string) bandMapOpts {
		r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, r)
		var v bandMapOpts
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return v
	}
	if v := do("GET", "/api/app/bandmap", ""); len(v.Modes) != len(cluster.Modes) || len(v.Hide) != 0 || v.Networked {
		t.Errorf("unfiltered %+v", v)
	}
	_, st := m.Current()
	now := time.Now().UTC()
	st.BandMap.Add(cluster.Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW 20 dB", Time: now})
	st.BandMap.Add(cluster.Spot{Call: "JA1ZZZ", FreqKHz: 14074, Comment: "FT8", Time: now})
	if v := do("PUT", "/api/app/bandmap", `{"hide":["DG","XX"]}`); !slices.Equal(v.Hide, []string{cluster.ModeDigital}) {
		t.Errorf("saved %+v", v)
	}
	if es := st.BandMap.All(); len(es) != 1 || es[0].Call != "K1XM" {
		t.Errorf("band map %+v", es)
	}
	if got := m.Settings().Cluster.HideModes; !slices.Equal(got, []string{cluster.ModeDigital}) {
		t.Errorf("settings %v", got)
	}
	// The order is saved on its own, leaving the filter as it is.
	if v := do("PUT", "/api/app/bandmap", `{"sort":"mult"}`); v.Sort != "mult" || len(v.Hide) != 1 || len(v.Sorts) != len(cluster.SortOrders) {
		t.Errorf("sort saved %+v", v)
	}
	if got := m.BandMapSort(); got != cluster.ByValue {
		t.Errorf("settings sort %v", got)
	}
}
