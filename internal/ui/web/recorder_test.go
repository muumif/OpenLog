package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
)

// TestRecorderEndpoints starts and stops the recorder as the browser UI's
// Recorder panel does (with a stand-in for ffmpeg), and checks that a QSO
// logged while recording can be played and one logged after cannot.
func TestRecorderEndpoints(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for ffmpeg")
	}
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
	cfg := m.Settings()
	cfg.Recorder.RadioDevice, cfg.Recorder.BitrateKbps = "radio", 128
	if err := m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if err := m.Create(filepath.Join(dir, "cqww.opl"), "CQWW", scoring.Station{Call: "SM7IUN", Exchange: "14"}); err != nil {
		t.Fatal(err)
	}
	sh := NewShell(m)
	do := func(method, path, body string, v any) (int, string) {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		sh.ServeHTTP(w, r)
		if v != nil && w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, w.Body)
			}
		}
		return w.Code, w.Body.String()
	}
	_, st := m.Current()
	fake := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(fake, []byte("#!/bin/bash\nfor a; do out=\"$a\"; done; : > \"$out\"; read -n 1 c\n"), 0o755)
	st.Recorder.Program = fake

	var rv recorderView
	if code, _ := do("GET", "/api/recorder", "", &rv); code != 200 || rv.Recording || !rv.Configured || rv.BitrateKbps != 128 {
		t.Errorf("stopped: %d %+v", code, rv)
	}
	if code, body := do("POST", "/api/recorder/start", "", &rv); code != 200 || !rv.Recording || rv.File != "rec00001.mp3" {
		t.Fatalf("start: %d %s", code, body)
	}
	var q struct{ ID, RecFile int }
	if code, body := do("POST", "/api/log", `{"call":"K1ABC","rcvd":"5","mode":"CW","freq":14025}`, &q); code != 200 || q.RecFile != 1 {
		t.Fatalf("log while recording: %d %s", code, body)
	}
	if code, _ := do("POST", "/api/recorder/stop", "", &rv); code != 200 || rv.Recording || rv.File != "rec00001.mp3" {
		t.Errorf("stop: %d %+v", code, rv)
	}
	var q2 struct{ ID, RecFile int }
	do("POST", "/api/log", `{"call":"K2ABC","rcvd":"5","mode":"CW","freq":14025}`, &q2)
	if code, body := do("POST", "/api/qso/"+strconv.Itoa(q2.ID)+"/play", "", nil); code != 422 || !strings.Contains(body, "no recording") {
		t.Errorf("play an unrecorded QSO: %d %s", code, body)
	}
	if code, _ := do("POST", "/api/qso/999/play", "", nil); code != 404 {
		t.Errorf("play a QSO that does not exist: %d", code)
	}
	if code, _ := do("GET", "/api/app/audio-devices", "", &[]string{}); code != 200 {
		t.Errorf("audio devices: %d", code)
	}
}
