package web

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/muumif/openlog/internal/app"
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
