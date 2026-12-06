// Package scp implements Super Check Partial (master.scp), N+1 matching and
// the in-log partial check.
package scp

import (
	"bufio"
	"io"
	"os"
	"sort"
	"strings"
)

// Database is a sorted list of known contest callsigns.
type Database struct {
	calls []string
	set   map[string]bool
}

// LoadFile reads a master.scp style file (one call per line, '#' comments).
func LoadFile(path string) (*Database, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads SCP data.
func Parse(r io.Reader) (*Database, error) {
	db := New(nil)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		c := strings.ToUpper(strings.TrimSpace(sc.Text()))
		if c == "" || strings.HasPrefix(c, "#") || strings.HasPrefix(c, "!!") {
			continue
		}
		db.Add(c)
	}
	db.sort()
	return db, sc.Err()
}

// New builds a database from a list of calls.
func New(calls []string) *Database {
	db := &Database{set: map[string]bool{}}
	for _, c := range calls {
		db.Add(strings.ToUpper(c))
	}
	db.sort()
	return db
}

// Add inserts a call; call Sort-sensitive methods only after loading.
func (db *Database) Add(call string) {
	if call == "" || db.set[call] {
		return
	}
	db.set[call] = true
	db.calls = append(db.calls, call)
}

func (db *Database) sort() { sort.Strings(db.calls) }

// Len returns the number of calls.
func (db *Database) Len() int { return len(db.calls) }

// Contains reports whether the exact call is known.
func (db *Database) Contains(call string) bool { return db.set[strings.ToUpper(call)] }

// Calls returns all calls in sorted order.
func (db *Database) Calls() []string { return db.calls }

// Partial returns all calls containing the fragment (minimum 2 characters).
// '?' in the fragment matches any single character.
func (db *Database) Partial(fragment string, limit int) []string {
	fragment = strings.ToUpper(strings.TrimSpace(fragment))
	if len(fragment) < 2 {
		return nil
	}
	var out []string
	for _, c := range db.calls {
		if containsWild(c, fragment) {
			out = append(out, c)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

func containsWild(s, pat string) bool {
	if !strings.Contains(pat, "?") {
		return strings.Contains(s, pat)
	}
	for i := 0; i+len(pat) <= len(s); i++ {
		ok := true
		for j := 0; j < len(pat); j++ {
			if pat[j] != '?' && pat[j] != s[i+j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// NPlusOne returns calls that differ from call by exactly one substitution,
// insertion or deletion (the "N+1" check window).
func (db *Database) NPlusOne(call string, limit int) []string {
	call = strings.ToUpper(strings.TrimSpace(call))
	if len(call) < 3 {
		return nil
	}
	var out []string
	for _, c := range db.calls {
		if c != call && editDistanceOne(c, call) {
			out = append(out, c)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

func editDistanceOne(a, b string) bool {
	la, lb := len(a), len(b)
	if la-lb > 1 || lb-la > 1 {
		return false
	}
	if la == lb {
		diff := 0
		for i := 0; i < la; i++ {
			if a[i] != b[i] {
				diff++
				if diff > 1 {
					return false
				}
			}
		}
		return diff == 1
	}
	if la < lb {
		a, b = b, a
	}
	// a is one longer than b
	for i := 0; i < len(b); i++ {
		if a[i] != b[i] {
			return a[i+1:] == b[i:]
		}
	}
	return true
}
