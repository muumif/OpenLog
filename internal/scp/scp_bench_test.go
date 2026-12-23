package scp

import (
	"os"
	"testing"
)

// realDB loads ../../data/master.scp, skipping without it.
func realDB(b *testing.B) *Database {
	b.Helper()
	if _, err := os.Stat("../../data/master.scp"); err != nil {
		b.Skip("reference data not downloaded")
	}
	db, err := LoadFile("../../data/master.scp")
	if err != nil {
		b.Fatal(err)
	}
	return db
}

// The fragments: common (many hits, stops at the limit early), rare
// (scans the whole list) and with a wildcard.
var benchFragments = []string{"DL", "DL1", "K1AB", "SM7IUN", "QX", "Z9Z", "D?1A"}

func BenchmarkPartial(b *testing.B) {
	db := realDB(b)
	for _, f := range benchFragments {
		b.Run(f, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				db.Partial(f, 40)
			}
		})
	}
}

func BenchmarkNPlusOne(b *testing.B) {
	db := realDB(b)
	for _, f := range []string{"DL1", "K1AB", "SM7IUN", "Z9ZZZ"} {
		b.Run(f, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				db.NPlusOne(f, 20)
			}
		})
	}
}

func BenchmarkLoad(b *testing.B) {
	realDB(b)
	for i := 0; i < b.N; i++ {
		LoadFile("../../data/master.scp")
	}
}
