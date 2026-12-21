package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/scoring"
)

// TestSettingsLayoutEndpoint checks that the page gets the same settings
// pages and station sections as the desktop app.
func TestSettingsLayoutEndpoint(t *testing.T) {
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	w := httptest.NewRecorder()
	NewShell(m).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/app/layout", nil))
	var got struct {
		Settings []app.SettingsPage   `json:"settings"`
		Station  []app.StationSection `json:"station"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(got.Settings) != len(app.SettingsLayout()) || got.Settings[0].Title != "General" || len(got.Station) != len(app.StationLayout) {
		t.Errorf("layout %d pages, %d station sections", len(got.Settings), len(got.Station))
	}
	keyer := got.Settings[3].Sections[0].Fields[0]
	if keyer.Path != "keyer.type" || keyer.Kind != app.SettingChoose || len(keyer.Choices) == 0 {
		t.Errorf("keyer type %+v", keyer)
	}
}

// TestMenuEndpoints checks the endpoints behind the page's right-click
// menus: Clear band map, cluster Disconnect, and the network link of a
// log on no server.
func TestMenuEndpoints(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES5TV"}); err != nil {
		t.Fatal(err)
	}
	sh := NewShell(m)
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	_, st := m.Current()
	st.BandMap.Add(cluster.Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW", Time: time.Now().UTC()})
	if code, _ := do("DELETE", "/api/bandmap", ""); code != 200 || len(st.BandMap.All()) != 0 {
		t.Errorf("clear band map: %d, %d spots left", code, len(st.BandMap.All()))
	}
	if code, _ := do("POST", "/api/cluster/disconnect", ""); code != 200 {
		t.Errorf("cluster disconnect: %d", code)
	}
	if code, body := do("GET", "/api/network/link", ""); code != 200 || body != `{"joined":false}` {
		t.Errorf("network link: %d %s", code, body)
	}
	if code, _ := do("POST", "/api/network/online", `{"online":true}`); code != 409 {
		t.Errorf("going online on no server: %d, want 409", code)
	}
}
