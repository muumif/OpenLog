package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestOldDataDir checks that the old default data folder ("data", a
// folder beside the program) becomes the new default, and that other
// folders are kept.
func TestOldDataDir(t *testing.T) {
	for _, tt := range []struct{ saved, want string }{{"data", ""}, {"/srv/openlog-data", "/srv/openlog-data"}, {"", ""}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(`{"data_dir":"`+tt.saved+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.DataDir != tt.want {
			t.Errorf("saved %q: loaded %q (%v), want %q", tt.saved, s.DataDir, err, tt.want)
		}
	}
	if Defaults().DataDir != "" {
		t.Error("default data folder is not empty")
	}
}

// TestNetworkSettingsMigrate: settings from before the separate network
// server keep the server address of client mode; server mode is dropped.
func TestNetworkSettingsMigrate(t *testing.T) {
	for _, tc := range []struct{ file, want string }{
		{`{"network":{"mode":"client","station_id":"RUN","addr":"192.168.1.5:9888"}}`, "192.168.1.5:9888"},
		{`{"network":{"mode":"server","station_id":"RUN","addr":":9888"}}`, ""},
		{`{"network":{"station_id":"RUN","last_server":"10.0.0.2:9888"}}`, "10.0.0.2:9888"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if s.Network.LastServer != tc.want || s.Network.StationID != "RUN" {
			t.Errorf("%s: last server %q station %q", tc.file, s.Network.LastServer, s.Network.StationID)
		}
	}
}

// TestDue checks when an auto backup and a live score post are due.
func TestDue(t *testing.T) {
	last := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	b := AutoBackup{Enabled: true, IntervalMin: 10}
	if b.Due(last.Add(9*time.Minute), last) || !b.Due(last.Add(10*time.Minute), last) {
		t.Error("backup not due exactly after its interval")
	}
	if (AutoBackup{IntervalMin: 10}).Due(last.Add(time.Hour), last) {
		t.Error("a backup that is off is due")
	}
	l := LiveScore{Enabled: true, IntervalMin: 5}
	if !l.Due(last, time.Time{}) || l.Due(last.Add(4*time.Minute), last) {
		t.Error("live score: the first post not due at once, or a later one early")
	}
}
