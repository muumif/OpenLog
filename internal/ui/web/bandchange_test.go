package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// TestBandChangeEndpoints checks the next spot to work (Ctrl+Up/Down) and
// the YOTA 10-minute rule as the browser UI asks for them.
func TestBandChangeEndpoints(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "yota.opl"), "yota", scoring.Station{Call: "ES5TV", Exchange: "17"}); err != nil {
		t.Fatal(err)
	}
	sh := NewShell(m)
	do := func(method, path, body string, v any) int {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, r)
		if v != nil && w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, w.Body)
			}
		}
		return w.Code
	}
	_, st := m.Current()

	// A message tells the page its serial number; the QSO is logged with it.
	var msg struct {
		Sent app.SentSerial `json:"sent"`
	}
	do("POST", "/api/message", `{"key":"2","entry":{"call":"K1XM","freq":14025,"mode":"CW"}}`, &msg)
	if msg.Sent.Nr != 1 {
		t.Errorf("message sent number %d", msg.Sent.Nr)
	}
	if got := st.SerialFor(app.Entry{FreqKHz: 14025, Mode: "CW", Sent: &app.SentSerial{Nr: 9, Key: msg.Sent.Key}}); got.Nr != 9 {
		t.Errorf("sent 9, logs %d", got.Nr)
	}

	// An edit opened before the QSO changed is refused, with the QSO now.
	if code := do("POST", "/api/log", `{"call":"N5KO","freq":14025,"mode":"CW","rcvd":"30"}`, nil); code != 200 {
		t.Fatalf("log: %d", code)
	}
	base := st.Session.QSOs()[0]
	other := *base
	other.Rcvd = "31"
	if err := st.Session.Update(&other); err != nil {
		t.Fatal(err)
	}
	put := func(b *qso.QSO) int {
		body, _ := json.Marshal(struct {
			*qso.QSO
			Base *qso.QSO
		}{base, b})
		return do("PUT", "/api/qso/"+strconv.Itoa(base.ID), string(body), nil)
	}
	if code := put(base); code != 409 || st.Session.QSOs()[0].Rcvd != "31" {
		t.Errorf("stale edit: %d, %+v", code, st.Session.QSOs()[0])
	}
	if code := put(&other); code != 200 || st.Session.QSOs()[0].Rcvd != "30" {
		t.Errorf("saved again: %d, %+v", code, st.Session.QSOs()[0])
	}

	now := time.Now().UTC()
	st.BandMap.Add(cluster.Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW", Time: now})
	st.BandMap.Add(cluster.Spot{Call: "OH2BH", FreqKHz: 14030, Comment: "CW", Time: now})
	var e cluster.Entry
	if code := do("GET", "/api/bandmap/next?freq=14020&up=1", "", &e); code != 200 || e.Call != "K1XM" {
		t.Errorf("up from 14020: %d %+v", code, e)
	}
	if code := do("GET", "/api/bandmap/next?freq=14035&up=0", "", &e); code != 200 || e.Call != "OH2BH" {
		t.Errorf("down from 14035: %d %+v", code, e)
	}
	if code := do("GET", "/api/bandmap/next?freq=14035&up=1", "", nil); code != 404 {
		t.Errorf("nothing above 14035: %d", code)
	}

	type state struct {
		app.BandChangeState
		Applies   bool   `json:"applies"`
		EntryBand string `json:"entry_band"`
	}
	var b state
	st.SetRunning(false)
	if do("GET", "/api/bandchange?freq=7025", "", &b); b.Applies || b.EntryBand != "40" {
		t.Errorf("S&P: %+v", b)
	}
	st.SetRunning(true)
	var q struct {
		Call    string `json:"Call"`
		Warning string `json:"warning"`
	}
	if code := do("POST", "/api/log", `{"call":"DL1ABC","rcvd":"17","mode":"CW","freq":14025}`, &q); code != 200 || q.Warning != "" {
		t.Fatalf("first QSO: %d %+v", code, q)
	}
	if do("GET", "/api/bandchange?freq=7025", "", &b); !b.Applies || b.Band != "20" || b.Until.Sub(b.Since) != 10*time.Minute {
		t.Errorf("running on 20 m: %+v", b)
	}
	if do("POST", "/api/log", `{"call":"SP9XYZ","rcvd":"17","mode":"CW","freq":7025}`, &q); !strings.Contains(q.Warning, "10-minute rule") {
		t.Errorf("logged on 40 m too soon: %+v", q)
	}

	// The contest clock: the YOTA round the first QSO falls in, 10-22 UTC.
	var c struct {
		app.ContestClock
		Applies bool `json:"applies"`
	}
	if do("GET", "/api/clock", "", &c); !c.Applies || c.Start.Hour() != 10 || c.End.Sub(c.Start) != 12*time.Hour {
		t.Errorf("contest clock: %+v", c)
	}
}
