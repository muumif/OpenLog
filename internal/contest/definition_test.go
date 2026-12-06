package contest

import (
	"testing"
)

type fakeFields map[string]string

func (f fakeFields) Field(s Scope, n string) string { return f[string(s)+"->"+n] }

func TestConditions(t *testing.T) {
	f := fakeFields{"DEST->CONT": "EU", "SOURCE->CONT": "EU", "DEST->DXCC": "TA", "DEST->CALL": "K1ABC/MM"}
	cases := map[string]bool{
		"ALL":                      true,
		"DEST->CONT:^EU$":          true,
		"!DEST->CONT:SOURCE->CONT": false,
		"DEST->CONT:SOURCE->CONT":  true,
		"DEST->DXCC:TA":            true,
		"!DEST->DXCC:TA":           false,
		"DEST->CALL:/[AM]M$":       true,
		"DXCC:^(K|VE)$":            false,
		"SOURCE->CONT:^NA$":        false,
	}
	for src, want := range cases {
		c, err := ParseCondition(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if got := c.Eval(f, nil); got != want {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
}
