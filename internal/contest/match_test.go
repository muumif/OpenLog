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
		{"NRAU-Baltic Contest, CW", "nrau-baltic"},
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
