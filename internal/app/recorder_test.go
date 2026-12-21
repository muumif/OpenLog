package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
	"time"
)

func TestRecordingDir(t *testing.T) {
	log := filepath.Join("logs", "cqww 2026.opl")
	for _, c := range []struct{ dir, want string }{
		{"", filepath.Join("logs", "recordings", "cqww 2026")},
		{filepath.Join("audio"), filepath.Join("audio", "cqww 2026")},
	} {
		if got := RecordingDir(log, c.dir); got != c.want {
			t.Errorf("RecordingDir(%q, %q) = %q, want %q", log, c.dir, got, c.want)
		}
	}
	if RecordingDir("", "audio") != "" {
		t.Error("a log without a file has no recordings folder")
	}
}

// TestRecordingTagSurvivesServer: the server does not carry a QSO's
// place in the recording, so its echo of a QSO keeps the station's tag,
// and an edit made elsewhere does too.
func TestRecordingTagSurvivesServer(t *testing.T) {
	s := bigLog(t, 1)
	q, err := s.Log(Entry{Call: "K1ABC", FreqKHz: 14025, Mode: "CW", Rcvd: "5", RecFile: 3, RecPos: 125})
	if err != nil {
		t.Fatal(err)
	}
	if q.RecFile != 3 || q.RecPos != 125 {
		t.Fatalf("logged with tag %d/%d", q.RecFile, q.RecPos)
	}
	echo := *q
	echo.RecFile, echo.RecPos, echo.Rcvd = 0, 0, "4"
	echo.Time = q.Time.Add(-time.Hour) // not an append: merged
	if err := s.ApplyRemote([]*qso.QSO{&echo}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.QSOByGUID(q.GUID)
	if got.Rcvd != "4" || got.RecFile != 3 || got.RecPos != 125 {
		t.Errorf("after the server's edit: rcvd %q, tag %d/%d", got.Rcvd, got.RecFile, got.RecPos)
	}
}

// TestRecordingGoesOnAfterSettings: saving the settings restarts the
// station; a recording goes on, in a new file.
func TestRecordingGoesOnAfterSettings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for ffmpeg")
	}
	if _, err := os.Stat("../../data/cty_wt_mod.dat"); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := NewManager(filepath.Join(dir, "settings.json"), "../../data")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	cfg := m.Settings()
	cfg.Recorder.MicDevice = "mic"
	m.SetSettings(cfg)
	if err := m.Create(filepath.Join(dir, "cqww.opl"), "CQWW", scoring.Station{Call: "SM7IUN", Exchange: "14"}); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(fake, []byte("#!/bin/bash\nfor a; do out=\"$a\"; done; : > \"$out\"; read -n 1 c\n"), 0o755)
	_, st := m.Current()
	st.Recorder.Program = fake
	if err := st.Recorder.Start(); err != nil {
		t.Fatal(err)
	}
	// The new station's recorder finds ffmpeg through PATH.
	t.Setenv("PATH", filepath.Dir(fake)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg.Recorder.BitrateKbps = 128
	if err := m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	_, st2 := m.Current()
	if s := st2.RecorderState(); st2 == st || !s.Recording || s.File != "rec00002.mp3" {
		t.Errorf("after saving the settings: %+v", s)
	}
	if s := st.RecorderState(); s.Recording {
		t.Error("the old station still records")
	}
}
