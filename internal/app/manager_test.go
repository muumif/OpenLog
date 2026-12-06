package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/scoring"
)

func TestManagerLifecycle(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	m, err := NewManager(settings, data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	cfg := m.Settings()
	cfg.LogDir = filepath.Join(dir, "logs")
	if err := m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}

	path := m.DefaultLogPath("CQWW")
	if filepath.Dir(path) != cfg.LogDir || !strings.HasPrefix(filepath.Base(path), "CQWW-") {
		t.Fatalf("default path %s", path)
	}
	if err := m.Create("", "CQWW", scoring.Station{Call: "SM7IUN", Exchange: "14"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Current(); s == nil || s.Store.Path() != path {
		t.Fatalf("created log not open at %s", path)
	}
	if next := m.DefaultLogPath("CQWW"); next == path {
		t.Error("default path proposes the existing log")
	}
	if err := m.Create(path, "CQWW", scoring.Station{Call: "SM7IUN"}); err == nil {
		t.Error("Create overwrote an existing log")
	}

	if err := m.CloseLog(); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Current(); s != nil {
		t.Fatal("log still open after CloseLog")
	}
	if got := m.Recent(); len(got) != 1 || got[0] != path {
		t.Fatalf("recent = %v", got)
	}

	// A new manager reads the recent list from the saved settings.
	m2, err := NewManager(settings, data)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	if err := m2.Open(m2.Recent()[0]); err != nil {
		t.Fatal(err)
	}
	if s, _ := m2.Current(); !strings.EqualFold(s.Def.ID, "CQWW") || s.Station().Call != "SM7IUN" {
		t.Fatalf("reopened %s for %s", s.Def.ID, s.Station().Call)
	}
}

// TestOpenDXL opens a .dxl log: OpenLog works on an .opl copy
// next to it and leaves the .dxl as it was.
func TestOpenDXL(t *testing.T) {
	data, _ := filepath.Abs("../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	d, err := LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	dxl := filepath.Join(dir, "cqww.dxl")
	s, err := NewLog(d, dxl, "CQWW", scoring.Station{Call: "SM7IUN"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Log(Entry{Call: "DL1ABC", Rcvd: "14", Mode: "CW", FreqKHz: 14025}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	before, _ := os.ReadFile(dxl)

	m, err := NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Open(dxl); err != nil {
		t.Fatal(err)
	}
	opl := filepath.Join(dir, "cqww.opl")
	cur, _ := m.Current()
	if cur.Store.Path() != opl || len(cur.QSOs()) != 1 {
		t.Fatalf("opened %s with %d QSOs, want %s with 1", cur.Store.Path(), len(cur.QSOs()), opl)
	}
	if _, err := cur.Log(Entry{Call: "K1ABC", Rcvd: "5", Mode: "CW", FreqKHz: 14030}); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(dxl); string(after) != string(before) {
		t.Error("the .dxl changed")
	}
	if r := m.Recent(); len(r) != 1 || r[0] != opl {
		t.Errorf("recent %v", r)
	}
	// Opening the .dxl again reuses the .opl, keeping what was logged since.
	if err := m.Open(dxl); err != nil {
		t.Fatal(err)
	}
	if cur, _ := m.Current(); len(cur.QSOs()) != 2 {
		t.Errorf("reopened .dxl: %d QSOs, want 2 (the existing .opl)", len(cur.QSOs()))
	}
	for in, want := range map[string]string{"x/contest.dxl": "x/contest.opl", "x/contest.DXN": "x/contest.opl",
		"x/contest": "x/contest.opl", "x/contest.opl": "x/contest.opl"} {
		if got := LogPath(in); got != want {
			t.Errorf("LogPath(%s) = %s, want %s", in, got, want)
		}
	}
}

// TestManagerWithoutDownloads starts as on a first run offline: no
// reference files yet. Contests are still offered, logs open with
// countries unknown, and the operator's own YAML contests are read from
// contests/ beside the settings.
func TestManagerWithoutDownloads(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if got, want := ResolveDataDir("", settings), filepath.Join(dir, "data"); got != want {
		t.Errorf("default data folder %s, want %s", got, want)
	}
	if err := os.MkdirAll(ContestDir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	own := "format: 1\nid: club\nname: Club Sprint\nbands: [80]\nmodes: [CW]\nsent: [rst]\nexchange: []\npoints: [{points: 1}]\n"
	if err := os.WriteFile(filepath.Join(ContestDir(settings), "club.yaml"), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	d, err := m.Data()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.Missing, " ") != "cty_wt_mod.dat cty.dat master.scp" || !strings.Contains(d.MissingNote(), "country-files.com") {
		t.Errorf("missing %v: %s", d.Missing, d.MissingNote())
	}
	if d.Contests.Find("cqww") == nil || d.Contests.Find("club") == nil {
		t.Fatalf("contests: %v", d.Contests.Errors)
	}
	if err := m.Create(filepath.Join(dir, "cq.opl"), "cqww", scoring.Station{Call: "ES5TV", Exchange: "15"}); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Current()
	if _, ok := s.CTY.Lookup("K1ABC"); ok {
		t.Error("a country without a country file")
	}
	if f := s.DefaultFreqKHz(); f != 1825 {
		t.Errorf("default frequency %v, want 1825 (160 m CW)", f)
	}
}
