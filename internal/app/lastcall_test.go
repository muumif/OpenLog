package app

import (
	"path/filepath"
	"testing"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestLastCall checks that a new log is offered the last log's callsign,
// also with settings from before it was kept (read from the log).
func TestLastCall(t *testing.T) {
	data := loadData(t)
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	m, err := NewManager(settings, data.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := m.LastCall(); c != "" {
		t.Errorf("no log yet: %q", c)
	}
	if err := m.Create(filepath.Join(dir, "a.opl"), "cqww", scoring.Station{Call: "ES5TV"}); err != nil {
		t.Fatal(err)
	}
	if c := m.LastCall(); c != "ES5TV" {
		t.Errorf("after a log: %q", c)
	}
	if err := m.SetSettings(m.Settings()); err != nil || m.LastCall() != "ES5TV" {
		t.Errorf("saving settings lost it: %v %q", err, m.LastCall())
	}
	m.Close()

	// Older settings: no last_call, the log's header gives it.
	cfg, err := config.Load(settings)
	if err != nil {
		t.Fatal(err)
	}
	cfg.LastCall, cfg.LastLog = "", "" // not reopened at start either
	if err := config.Save(settings, cfg); err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(settings, data.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if c := m.LastCall(); c != "ES5TV" {
		t.Errorf("from the log header: %q", c)
	}
}
