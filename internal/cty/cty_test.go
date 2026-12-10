package cty

import (
	"os"
	"strings"
	"testing"
)

const sample = `United States:            05:  08:  NA:   37.53:    91.67:     5.0:  K:
    AA,K,N,W,=K1ABC(4)[7],KH6<21.0/157.0>;
Hawaii:                   31:  61:  OC:   21.12:   157.48:    10.0:  KH6:
    AH6,KH6,NH6,WH6;
European Russia:          16:  29:  EU:   53.65:   -41.37:    -4.0:  UA:
    R,U,UA;
Asiatic Russia:           17:  30:  AS:   55.88:   -84.08:    -7.0:  UA9:
    UA9,UA0(19)[34]{AS};
Germany:                  14:  28:  EU:   51.00:   -10.00:    -1.0:  DL:
    DA,DL;
`

func load(t *testing.T) *Database {
	t.Helper()
	db, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLookup(t *testing.T) {
	db := load(t)
	cases := []struct {
		call, prefix string
		cq           int
	}{
		{"W1AW", "K", 5},
		{"K1ABC", "K", 4}, // exact-call override
		{"KH6XX", "KH6", 31},
		{"DL/W1AW", "DL", 14},
		{"W1AW/P", "K", 5},
		{"UA0ZZ", "UA9", 19},
		{"R1AB", "UA", 16},
	}
	for _, c := range cases {
		m, ok := db.Lookup(c.call)
		if !ok || m.Entity.Prefix != c.prefix || m.CQZone != c.cq {
			t.Errorf("%s: got %+v ok=%v, want %s cq %d", c.call, m, ok, c.prefix, c.cq)
		}
	}
	if m, _ := db.Lookup("W1AW"); m.Lon > 0 {
		t.Errorf("longitude should be west-negative, got %f", m.Lon)
	}
}

// TestWAEEntityWins resolves a call that a WAE entity and its DXCC entity
// both list to the WAE entity, before or after it in the file.
func TestWAEEntityWins(t *testing.T) {
	const vienna = `Vienna Intl Ctr:          15:  28:  EU:   48.20:   -16.30:    -1.0:  *4U1V:
    =4U1A,=C7A;
`
	const austria = `Austria:                  15:  28:  EU:   47.33:   -13.33:    -1.0:  OE:
    OE,=4U1A,=C7A;
`
	for _, data := range []string{vienna + austria, austria + vienna} {
		db, err := Parse(strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for call, want := range map[string]string{"4U1A": "4U1V", "C7A": "4U1V", "OE1A": "OE"} {
			if m, ok := db.Lookup(call); !ok || m.Entity.Prefix != want {
				t.Errorf("%s: got %+v, want %s", call, m.Entity, want)
			}
		}
	}
}

func TestWPXPrefix(t *testing.T) {
	cases := map[string]string{
		"K1ABC":     "K1",
		"N8BJQ/KH9": "KH9",
		"PA/OK1XYZ": "PA0",
		"W8AB/6":    "W6",
		"RAEM":      "RA0",
		"YU1ABC/P":  "YU1",
		"9A1A":      "9A1",
		"OH2BH/MM":  "OH2",
	}
	for call, want := range cases {
		if got := WPXPrefix(call); got != want {
			t.Errorf("WPXPrefix(%s) = %s, want %s", call, got, want)
		}
	}
}

func TestRealFile(t *testing.T) {
	path := "../../data/cty_wt_mod.dat"
	if _, err := os.Stat(path); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	db, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(db.Entities) < 340 {
		t.Fatalf("only %d entities", len(db.Entities))
	}
	for call, want := range map[string]string{"SM7IUN": "SM", "K1XM": "K", "JA1ZZZ": "JA", "VK9XX": "VK9X"} {
		m, ok := db.Lookup(call)
		if !ok {
			t.Errorf("%s not resolved", call)
			continue
		}
		if call != "VK9XX" && m.Entity.Prefix != want {
			t.Errorf("%s -> %s, want %s", call, m.Entity.Prefix, want)
		}
	}
}
