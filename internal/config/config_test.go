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
