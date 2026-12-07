package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
)

// TestCalendarEndpoint lists the coming contests from a calendar feed,
// and nothing when the setting is off.
func TestCalendarEndpoint(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	day := time.Now().UTC().AddDate(0, 0, 2)
	feed := fmt.Sprintf(`<rss version="2.0"><channel><lastBuildDate>%s</lastBuildDate>
<item><title>9A DX Contest</title><link>https://example.org/9a</link><description>1400Z, %s to 1359Z, %s</description></item>
<item><title>Weekly Sprint</title><link>https://example.org/ws</link><description>0100Z-0200Z, %s</description></item>
</channel></rss>`, time.Now().UTC().Format(time.RFC1123Z), day.Format("Jan 2"), day.AddDate(0, 0, 1).Format("Jan 2"), day.Format("Jan 2"))
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, feed) }))
	defer feedSrv.Close()

	m, err := app.NewManager(filepath.Join(t.TempDir(), "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Calendar().URL = feedSrv.URL
	sh := NewShell(m)
	get := func() calendarAnswer {
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/app/calendar", nil))
		var a calendarAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d %s: %v", w.Code, w.Body, err)
		}
		return a
	}
	a := get()
	if !a.Enabled || len(a.Entries) != 1 || a.Entries[0].Contest != "9adx" || a.Entries[0].Hours != 24 || a.Error != "" {
		t.Errorf("calendar: %+v", a)
	}
	m.UpdateSettings(func(s *config.Settings) { s.ContestCalendar = false })
	if a := get(); a.Enabled || len(a.Entries) != 0 {
		t.Errorf("setting off: %+v", a)
	}
}
