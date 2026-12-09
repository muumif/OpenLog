package contest

import (
	"testing"

	"github.com/muumif/openlog/contests"
)

// TestMatchTitle checks contest calendar titles against the built-in
// definitions.
func TestMatchTitle(t *testing.T) {
	lib, err := LoadLibraries(contests.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ title, want string }{
		{"9A DX Contest", "9adx"},
		{"SP DX Contest", "spdx"},
		{"CQ World Wide DX Contest, SSB", "cqww"},
		{"CQ Worldwide DX Contest, CW", "cqww"},
		{"CQ WW WPX Contest, SSB", "cqwpx"},
		{"CQ WW WPX Contest, RTTY", "cqwpx-rtty"}, // the mode decides
		{"ARRL International DX Contest, CW", "arrldx"},
		{"Scandinavian Activity Contest, SSB", "sac"},
		{"OK/OM DX Contest, CW", "okom"},
		{"IARU HF World Championship", "iaru-hf"},
		{"ARRL 10-Meter Contest", "arrl-10"},
		{"ARRL 160-Meter Contest", "arrl-160"},
		{"ARRL RTTY Roundup", "arrl-rtty-ru"},
		{"ARRL Field Day", "arrl-fd"},
		{"All Asian DX Contest, CW", "aadx"},
		{"JIDX CW Contest", "jidx"},
		{"UBA DX Contest, SSB", "ubadx"},
		{"PACC Contest", "pacc"},
		{"HA DX Contest", "hadx"},
		{"ARI International DX Contest", "aridx"},
		{"His Maj. King of Spain Contest, CW", "ea-majestad"},
		{"Helvetia Contest", "helvetia"},
		{"YO DX HF Contest", "yodx"},
		{"Baltic Contest", "baltic"},
		{"NRAU-Baltic Contest, CW", "nrau-baltic-cw"},
		{"NRAU-Baltic Contest, SSB", "nrau-baltic-ssb"},
		{"ES Open HF Championship", "es-open"},
		{"Russian DX Contest", ""},
		{"North American QSO Party, CW", ""},
		{"International Naval Contest", ""},
		{"TRC Digi Contest", ""},
		{"General Contest", ""}, // never the general log
	} {
		got := ""
		if d := lib.MatchTitle(tt.title); d != nil {
			got = d.ID
		}
		if got != tt.want {
			t.Errorf("MatchTitle(%q) = %q, want %q", tt.title, got, tt.want)
		}
	}
}

// TestLegacyContests opens logs of a contest that was split: the former
// definition (contests/legacy) is found by its id, name and aliases, but
// never offered, searched or matched to a calendar title.
func TestLegacyContests(t *testing.T) {
	lib, err := LoadLibraries(contests.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nrau-baltic", "NRAU-Baltic Contest", "NRAU - Baltic Contest", "NRAU"} {
		if d := lib.Find(name); d == nil || d.ID != "nrau-baltic" || d.Path != "builtin/legacy/nrau-baltic.yaml" {
			t.Errorf("Find(%q) = %v, want the legacy nrau-baltic", name, d)
		}
	}
	for _, d := range append(lib.Search("nrau"), lib.MatchTitle("NRAU-Baltic Contest")) {
		if d != nil && d.ID == "nrau-baltic" {
			t.Errorf("legacy nrau-baltic offered: %s", d.Path)
		}
	}
	for _, d := range lib.Definitions {
		if d.ID == "nrau-baltic" {
			t.Error("legacy nrau-baltic in Definitions")
		}
	}
	found := false
	for _, d := range lib.All {
		found = found || d.ID == "nrau-baltic"
	}
	if !found {
		t.Error("legacy nrau-baltic not in All (validate)")
	}
}
