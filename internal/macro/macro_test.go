package macro

import (
	"reflect"
	"testing"
)

func TestExpand(t *testing.T) {
	r := Chain(Map(map[string]string{"mycall": "SM7IUN", "rst": "5NN", "cq_zone": "14", "zone": "MA"}), ControlResolver)
	for in, want := range map[string]string{
		"CQ {mycall} {mycall} TEST": "CQ SM7IUN SM7IUN TEST",
		"{rst} {cq_zone}{log}":      "5NN 14" + MarkLog,
		"{MyCall}":                  "SM7IUN",
		"{unknown} {zone}":          "{unknown} MA",
		"{f2}{f13}":                 "\x00f2\x00{f13}",
		"a { b } {mycall":           "a { b } {mycall",
		"{9x} {my call}":            "{9x} {my call}",
		"price $5 {mycall}":         "price $5 SM7IUN",
	} {
		if got := Expand(in, r); got != want {
			t.Errorf("Expand(%q) = %q, want %q", in, got, want)
		}
	}
	text := Expand("TU {log} {mycall}", r)
	if parts := SplitControls(text); !reflect.DeepEqual(parts, []string{"TU ", MarkLog, " SM7IUN"}) {
		t.Errorf("SplitControls: %q", parts)
	}
	if d := Display(text); d != "TU {log} SM7IUN" {
		t.Errorf("Display: %q", d)
	}
}
