package config

import (
	"os"
	"path/filepath"
	"testing"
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
