package scp

import (
	"reflect"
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
