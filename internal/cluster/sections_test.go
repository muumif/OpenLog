package cluster

import (
	"strings"
	"testing"
)

// TestGroupByMode checks the band map's sections: modes in order, unknown
// last, and the chosen sort kept within each.
func TestGroupByMode(t *testing.T) {
	es := []Entry{
		{Spot: Spot{Call: "A"}, Mode: ModePhone},
		{Spot: Spot{Call: "B"}, Mode: ""},
		{Spot: Spot{Call: "C"}, Mode: ModeCW},
		{Spot: Spot{Call: "D"}, Mode: ModeDigital},
		{Spot: Spot{Call: "E"}, Mode: ModePhone},
		{Spot: Spot{Call: "F"}, Mode: ModeRTTY},
		{Spot: Spot{Call: "G"}, Mode: ModeCW},
	}
	GroupByMode(es)
	var got []string
	for _, e := range es {
		got = append(got, SectionTitle(e.Mode)+":"+e.Call)
	}
	const want = "CW:C CW:G SSB:A SSB:E RTTY:F Digital:D Other:B"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("got %s, want %s", s, want)
	}
}
