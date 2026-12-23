package scp

import (
	"reflect"
	"slices"
	"testing"
)

func TestPartialAndNPlusOne(t *testing.T) {
	db := New([]string{"K1XM", "SM7IUN", "K1ZM", "K1XMA", "N2WQ"})
	if got := db.Partial("1XM", 0); !reflect.DeepEqual(got, []string{"K1XM", "K1XMA"}) {
		t.Errorf("partial = %v", got)
	}
	if got := db.Partial("K1?M", 0); len(got) != 3 {
		t.Errorf("wildcard = %v", got)
	}
	if got := db.NPlusOne("K1XM", 0); !reflect.DeepEqual(got, []string{"K1XMA", "K1ZM"}) {
		t.Errorf("n+1 = %v", got)
	}
}

// TestIndexMatchesScan checks the indexed searches against reading
// every call, on master.scp when downloaded.
func TestIndexMatchesScan(t *testing.T) {
	db := New([]string{"K1XM", "SM7IUN", "K1ZM", "K1XMA", "N2WQ", "DL1ABC", "DL1AB", "DL1BC", "DK1AB", "LDL1AB", "D1AB", "DLAB"})
	if real, err := LoadFile("../../data/master.scp"); err == nil {
		db = real
	}
	scanPartial := func(f string, limit int) (out []string) {
		for _, c := range db.calls {
			if containsWild(c, f) {
				out = append(out, c)
				if limit > 0 && len(out) >= limit {
					break
				}
			}
		}
		return
	}
	scanN1 := func(call string, limit int) (out []string) {
		for _, c := range db.calls {
			if c != call && editDistanceOne(c, call) {
				out = append(out, c)
				if limit > 0 && len(out) >= limit {
					break
				}
			}
		}
		return
	}
	frags := []string{"DL", "DL1", "1AB", "K1XM", "SM7IUN", "QX", "Z9Z", "D?1A", "?L1", "D?", "K?X?", "1?B", "AB?", "/P", "XXXX"}
	for i := 0; i < len(db.calls); i += 997 {
		c := db.calls[i]
		frags = append(frags, c, c[1:], c[:len(c)-1], c[:1]+"?"+c[2:])
	}
	for _, f := range frags {
		for _, limit := range []int{0, 40} {
			if got, want := db.Partial(f, limit), scanPartial(f, limit); !reflect.DeepEqual(got, want) {
				t.Errorf("Partial(%s, %d) = %v, want %v", f, limit, got, want)
			}
			if len(f) < 3 {
				continue
			}
			if got, want := db.NPlusOne(f, limit/2), scanN1(f, limit/2); !reflect.DeepEqual(got, want) {
				t.Errorf("NPlusOne(%s, %d) = %v, want %v", f, limit/2, got, want)
			}
		}
	}
	db.Add("DL1ABD") // a late Add rebuilds the index
	if got := db.NPlusOne("DL1ABC", 0); !slices.Contains(got, "DL1ABD") {
		t.Errorf("after Add: %v", got)
	}
}
