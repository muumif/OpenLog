package band

import "testing"

func TestModeAt(t *testing.T) {
	for _, tt := range []struct {
		khz  float64
		want string
	}{
		{1825, "CW"}, {1840, "RTTY"}, {3700, "SSB"}, {7045, "RTTY"}, {7150, "SSB"}, {14025, "CW"},
		{14080, "RTTY"}, {14200, "SSB"}, {28400, "SSB"}, {144300, "SSB"}, {145500, "FM"}, {10140, "RTTY"},
	} {
		if got, ok := DefaultPlan.ModeAt(tt.khz); !ok || got != tt.want {
			t.Errorf("%g kHz: %q, want %s", tt.khz, got, tt.want)
		}
	}
	if m, ok := DefaultPlan.ModeAt(14100); ok {
		t.Errorf("14100 kHz (beacons) is %s", m)
	}
}

func TestDefaultKHz(t *testing.T) {
	for _, tt := range []struct {
		band, mode string
		want       float64
	}{
		{"20", "CW", 14025}, {"20", "SSB", 14200}, {"20M", "USB", 14200}, {"20", "RTTY", 14080}, {"20", "FT8", 14080},
		{"30", "SSB", 10115}, {"2", "FM", 145500}, {"80", "", 3525}, {"24G", "CW", 24048050},
	} {
		if got, ok := DefaultPlan.DefaultKHz(tt.band, tt.mode); !ok || got != tt.want {
			t.Errorf("%s m %s: %g, want %g", tt.band, tt.mode, got, tt.want)
		}
	}
	if _, ok := DefaultPlan.DefaultKHz("99", "CW"); ok {
		t.Error("unknown band has a default")
	}
	// Every default lies in its band and in the segment of its mode.
	for _, pb := range DefaultPlan.Bands {
		b, ok := ByName(pb.Name)
		if !ok {
			t.Errorf("plan band %s unknown", pb.Name)
			continue
		}
		for mode, f := range pb.Default {
			if f < b.LowerKHz || f > b.UpperKHz {
				t.Errorf("%s %s default %g outside the band", pb.Name, mode, f)
			}
			if m, _ := DefaultPlan.ModeAt(f); m != mode {
				t.Errorf("%s %s default %g is in a %q segment", pb.Name, mode, f, m)
			}
		}
	}
}
