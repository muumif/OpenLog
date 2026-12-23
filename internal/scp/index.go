package scp

import (
	"hash/maphash"
	"slices"
	"strings"
)

// index finds candidate calls for Partial and NPlusOne without reading
// the whole list. Each table is a posting list: entries key<<32 | pos,
// sorted, where pos is a call's place in the sorted calls, so the calls
// with one key are one run and come out in sorted order. At 8 bytes an
// entry the index takes about 6 MB for MASTER.SCP.
type index struct {
	grams postings // 2- and 3-character pieces → calls containing them
	dels  postings // a call with one character removed → that call
	whole postings // a whole call → the call
	seed  maphash.Seed
}

type postings []uint64

// find returns the positions with a key, ascending.
func (t postings) find(key uint32) []uint64 {
	lo, _ := slices.BinarySearch(t, uint64(key)<<32)
	hi := lo
	for hi < len(t) && uint32(t[hi]>>32) == key {
		hi++
	}
	return t[lo:hi]
}

func newPostings(t postings) postings {
	slices.Sort(t)
	return slices.Clip(slices.Compact(t))
}

func entry(key uint32, pos int) uint64 { return uint64(key)<<32 | uint64(uint32(pos)) }

// gramKey packs a 2- or 3-byte piece with its length, so the two sizes
// never share a key.
func gramKey(s string) uint32 {
	k := uint32(len(s))
	for i := 0; i < len(s); i++ {
		k = k<<8 | uint32(s[i])
	}
	return k
}

// hash is a 32-bit hash of a+b. Two strings sharing one only add a
// candidate, which the search checks anyway.
func (x *index) hash(a, b string) uint32 {
	var h maphash.Hash
	h.SetSeed(x.seed)
	h.WriteString(a)
	h.WriteString(b)
	return uint32(h.Sum64())
}

func buildIndex(calls []string) *index {
	x := &index{seed: maphash.MakeSeed()}
	n := 0
	for _, c := range calls {
		n += len(c)
	}
	grams := make(postings, 0, 2*n)
	dels := make(postings, 0, n)
	whole := make(postings, 0, len(calls))
	for p, c := range calls {
		for size := 2; size <= 3; size++ {
			for j := 0; j+size <= len(c); j++ {
				grams = append(grams, entry(gramKey(c[j:j+size]), p))
			}
		}
		for j := 0; j < len(c); j++ {
			dels = append(dels, entry(x.hash(c[:j], c[j+1:]), p))
		}
		whole = append(whole, entry(x.hash(c, ""), p))
	}
	x.grams, x.dels, x.whole = newPostings(grams), newPostings(dels), newPostings(whole)
	return x
}

// partialCandidates returns the calls holding the fragment's rarest
// piece without '?', of 3 characters when it has one, else of 2. ok is
// false when it has neither, and every call must be read.
func (x *index) partialCandidates(fragment string) (cand []uint64, ok bool) {
	runs := strings.Split(fragment, "?")
	size := 2
	for _, r := range runs {
		if len(r) >= 3 {
			size = 3
		}
	}
	for _, r := range runs {
		for j := 0; j+size <= len(r); j++ {
			if list := x.grams.find(gramKey(r[j : j+size])); !ok || len(list) < len(cand) {
				cand, ok = list, true
			}
		}
	}
	return cand, ok
}

// nPlusOneCandidates returns the positions, ascending and without
// repeats, of every call one edit from call (and some that are not: the
// caller checks):
//   - a character changed or inserted: the two share a call with one
//     character removed, or the candidate with one removed is call;
//   - a character deleted: call with one removed is the candidate.
func (x *index) nPlusOneCandidates(call string) []int {
	var out []int
	add := func(list []uint64) {
		for _, e := range list {
			out = append(out, int(uint32(e)))
		}
	}
	add(x.dels.find(x.hash(call, "")))
	for j := 0; j < len(call); j++ {
		h := x.hash(call[:j], call[j+1:])
		add(x.dels.find(h))
		add(x.whole.find(h))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// pos is a posting's call position.
func pos(e uint64) int { return int(uint32(e)) }
