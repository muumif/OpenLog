package cluster

import (
	"slices"
	"testing"
	"time"
)

func TestSpotMode(t *testing.T) {
	for _, tt := range []struct {
		khz     float64
		comment string
		want    string
	}{
		{14025, "CW 25 dB 29 WPM CQ", ModeCW},
		{14074, "FT8 -12 dB 1234 Hz", ModeDigital},
		{14080, "RTTY 15 dB 45 BPS CQ", ModeRTTY},
		{14250, "", ModePhone},              // band plan
		{14025, "", ModeCW},                 // band plan
		{14085, "", ModeRTTY},               // band plan's digital segment
		{14200, "up 5, cw!", ModeCW},        // the comment wins
		{7155, "LSB pileup", ModePhone},     // the comment
		{29600, "", ModePhone},              // FM segment
		{14100, "", ""},                     // between segments: unknown
		{50313, "ft8 tnx qso", ModeDigital}, // case does not matter
		{3790, "loud in EU", ModePhone},     // no mode word
		{21074, "FT4/FT8", ModeDigital},     // first word
		{1840, "CQCW", ModeRTTY},            // not a word of its own
		{144300, "JO65 > KO29 Q65", ModeDigital},
	} {
		if got := SpotMode(Spot{FreqKHz: tt.khz, Comment: tt.comment}); got != tt.want {
			t.Errorf("%.1f %q: %q, want %q", tt.khz, tt.comment, got, tt.want)
		}
	}
}

func TestModeFilter(t *testing.T) {
	if got := CleanModes([]string{"dg", "XX", "CW", "CW"}); !slices.Equal(got, ModeFilter{ModeCW, ModeDigital}) {
		t.Errorf("CleanModes: %v", got)
	}
	f := ModeFilter{ModeDigital}
	if !f.Pass(ModeCW) || f.Pass(ModeDigital) || !f.Pass("") {
		t.Error("Pass")
	}
	if !(ModeFilter{}).Pass(ModeDigital) {
		t.Error("an empty filter lets everything through")
	}
}

func TestBandMapFilter(t *testing.T) {
	m := NewBandMap(time.Hour, nil)
	now := time.Now().UTC()
	m.Add(Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW 20 dB", Time: now})
	m.Add(Spot{Call: "JA1ZZZ", FreqKHz: 14074, Comment: "FT8 -10 dB", Time: now})
	m.Add(Spot{Call: "W1AW", FreqKHz: 14250, Time: now})
	calls := func(es []Entry) (out []string) {
		for _, e := range es {
			out = append(out, e.Call)
		}
		return out
	}
	m.SetFilter(ModeFilter{ModeDigital, ModePhone})
	if got := calls(m.Band("20", ByFrequency)); !slices.Equal(got, []string{"K1XM"}) {
		t.Errorf("Band: %v", got)
	}
	if got := calls(m.All()); !slices.Equal(got, []string{"K1XM"}) {
		t.Errorf("All: %v", got)
	}
	if e, ok := m.Next(14030, true, false); ok {
		t.Errorf("Next found hidden %s", e.Call)
	}
	m.SetFilter(nil)
	if got := calls(m.All()); !slices.Equal(got, []string{"K1XM", "JA1ZZZ", "W1AW"}) {
		t.Errorf("unfiltered: %v", got)
	}
}

func TestBandMapSort(t *testing.T) {
	status := map[string]Status{"K1XM": StatusDupe, "W1AW": StatusMult, "JA1ZZZ": StatusNew, "ZZ9X": StatusInvalid}
	m := NewBandMap(time.Hour, func(call string, _ float64) Status { return status[call] })
	now := time.Now().UTC()
	m.Add(Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW", Time: now.Add(-5 * time.Minute)})
	m.Add(Spot{Call: "W1AW", FreqKHz: 14250, Time: now.Add(-10 * time.Minute)})
	m.Add(Spot{Call: "JA1ZZZ", FreqKHz: 14074, Comment: "FT8", Time: now})
	m.Add(Spot{Call: "JA1ZZZ", FreqKHz: 14074, Comment: "FT8", Time: now})
	m.Add(Spot{Call: "ZZ9X", FreqKHz: 14080, Comment: "RTTY", Time: now.Add(-time.Minute)})
	for _, tt := range []struct {
		order SortBy
		want  []string
	}{
		{ByFrequency, []string{"K1XM", "JA1ZZZ", "ZZ9X", "W1AW"}},
		{ByAge, []string{"JA1ZZZ", "ZZ9X", "K1XM", "W1AW"}},
		{ByValue, []string{"W1AW", "JA1ZZZ", "K1XM", "ZZ9X"}},
		{ByCall, []string{"JA1ZZZ", "K1XM", "W1AW", "ZZ9X"}},
		{ByMode, []string{"K1XM", "W1AW", "ZZ9X", "JA1ZZZ"}},
		{BySpots, []string{"JA1ZZZ", "K1XM", "ZZ9X", "W1AW"}},
	} {
		var got []string
		for _, e := range m.Band("20", tt.order) {
			got = append(got, e.Call)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.order, got, tt.want)
		}
		if ParseSort(tt.order.String()) != tt.order {
			t.Errorf("ParseSort(%q)", tt.order)
		}
	}
	if ParseSort("nonsense") != ByFrequency {
		t.Error("unknown order")
	}
}
