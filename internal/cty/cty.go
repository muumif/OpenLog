// Package cty loads country files in the CTY.DAT format (cty.dat, cty_wt.dat,
// cty_wt_mod.dat) and resolves callsigns to DXCC/WAE entities.
package cty

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Entity is one country (DXCC or WAE) from a CTY file.
type Entity struct {
	Name      string
	CQZone    int
	ITUZone   int
	Continent string
	Lat       float64 // degrees, north positive
	Lon       float64 // degrees, east positive (CTY files store west positive)
	UTCOffset float64
	Prefix    string // primary prefix, used as the DXCC identifier in contest rules
	WAEOnly   bool   // primary prefix was marked with '*' (WAE/CQ-only entity)
}

// Match is the result of resolving a callsign: the entity plus any
// per-prefix overrides of zones, continent and location.
type Match struct {
	Entity    *Entity
	CQZone    int
	ITUZone   int
	Continent string
	Lat       float64
	Lon       float64
}

type prefixEntry struct {
	entity *Entity
	cq     int
	itu    int
	cont   string
	lat    float64
	lon    float64
	hasLoc bool
}

// Database holds all entities and their prefix and exact-call tables.
type Database struct {
	Entities []*Entity
	prefixes map[string]prefixEntry
	exact    map[string]prefixEntry
	maxLen   int
}

// LoadFile parses a CTY file from disk.
func LoadFile(path string) (*Database, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads CTY.DAT formatted data.
func Parse(r io.Reader) (*Database, error) {
	db := &Database{prefixes: map[string]prefixEntry{}, exact: map[string]prefixEntry{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	var cur *Entity
	var aliases strings.Builder
	flush := func() {
		if cur == nil {
			return
		}
		for _, a := range strings.Split(aliases.String(), ",") {
			a = strings.TrimSpace(a)
			if a != "" {
				db.addAlias(cur, a)
			}
		}
		aliases.Reset()
	}
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(text) == "" {
			continue
		}
		if !strings.HasPrefix(text, " ") && !strings.HasPrefix(text, "\t") && strings.Count(text, ":") >= 8 {
			flush()
			e, err := parseHeader(text)
			if err != nil {
				return nil, fmt.Errorf("cty line %d: %w", line, err)
			}
			cur = e
			db.Entities = append(db.Entities, e)
			continue
		}
		if cur == nil {
			continue
		}
		body := strings.TrimSpace(text)
		done := strings.HasSuffix(body, ";")
		aliases.WriteString(strings.TrimSuffix(body, ";"))
		aliases.WriteString(",")
		if done {
			flush()
			cur = nil
		}
	}
	flush()
	return db, sc.Err()
}

func parseHeader(text string) (*Entity, error) {
	f := strings.Split(text, ":")
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	cq, err1 := strconv.Atoi(f[1])
	itu, err2 := strconv.Atoi(f[2])
	lat, err3 := strconv.ParseFloat(f[4], 64)
	lon, err4 := strconv.ParseFloat(f[5], 64)
	tz, err5 := strconv.ParseFloat(f[6], 64)
	for _, err := range []error{err1, err2, err3, err4, err5} {
		if err != nil {
			return nil, err
		}
	}
	e := &Entity{Name: f[0], CQZone: cq, ITUZone: itu, Continent: f[3], Lat: lat, Lon: -lon, UTCOffset: -tz, Prefix: f[7]}
	if strings.HasPrefix(e.Prefix, "*") {
		e.WAEOnly = true
		e.Prefix = e.Prefix[1:]
	}
	return e, nil
}

// addAlias registers one alias such as "=K1ABC(5)[8]", "VE2" or "UA9<55.0/-61.0>{AS}".
func (db *Database) addAlias(e *Entity, alias string) {
	pe := prefixEntry{entity: e, cq: e.CQZone, itu: e.ITUZone, cont: e.Continent, lat: e.Lat, lon: e.Lon}
	exact := strings.HasPrefix(alias, "=")
	if exact {
		alias = alias[1:]
	}
	var key strings.Builder
	for i := 0; i < len(alias); i++ {
		c := alias[i]
		closeFor := map[byte]byte{'(': ')', '[': ']', '<': '>', '{': '}', '~': '~'}
		if end, ok := closeFor[c]; ok {
			j := strings.IndexByte(alias[i+1:], end)
			if j < 0 {
				break
			}
			val := alias[i+1 : i+1+j]
			switch c {
			case '(':
				pe.cq, _ = strconv.Atoi(val)
			case '[':
				pe.itu, _ = strconv.Atoi(val)
			case '{':
				pe.cont = val
			case '<':
				if p := strings.SplitN(val, "/", 2); len(p) == 2 {
					lat, _ := strconv.ParseFloat(p[0], 64)
					lon, _ := strconv.ParseFloat(p[1], 64)
					pe.lat, pe.lon, pe.hasLoc = lat, -lon, true
				}
			}
			i += j + 1
			continue
		}
		key.WriteByte(c)
	}
	k := strings.ToUpper(key.String())
	table := db.prefixes
	if exact {
		table = db.exact
	}
	// A WAE entity's calls are listed again under its DXCC entity, for
	// programs that skip WAE entities (=4U1A: Vienna Intl Ctr and
	// Austria): here the WAE entity keeps them, whichever comes first.
	if old, ok := table[k]; ok && old.entity.WAEOnly && !e.WAEOnly {
		return
	}
	table[k] = pe
	if exact {
		return
	}
	if len(k) > db.maxLen {
		db.maxLen = len(k)
	}
}

// EntityByPrefix returns the entity whose primary prefix equals p.
func (db *Database) EntityByPrefix(p string) *Entity {
	for _, e := range db.Entities {
		if strings.EqualFold(e.Prefix, p) {
			return e
		}
	}
	return nil
}

// LookupPrefix resolves the longest matching prefix for s (no callsign parsing).
func (db *Database) LookupPrefix(s string) (Match, bool) {
	s = strings.ToUpper(s)
	n := min(len(s), db.maxLen)
	for l := n; l > 0; l-- {
		if pe, ok := db.prefixes[s[:l]]; ok {
			return pe.match(), true
		}
	}
	return Match{}, false
}

// Lookup resolves a full callsign, honouring exact-call entries, portable
// designators (DL/K1ABC, K1ABC/4, K1ABC/P, /MM) and longest-prefix matching.
func (db *Database) Lookup(call string) (Match, bool) {
	call = strings.ToUpper(strings.TrimSpace(call))
	if call == "" {
		return Match{}, false
	}
	if pe, ok := db.exact[call]; ok {
		return pe.match(), true
	}
	base := EffectivePrefixSource(call)
	if base != call {
		if pe, ok := db.exact[base]; ok {
			return pe.match(), true
		}
	}
	return db.LookupPrefix(base)
}

func (pe prefixEntry) match() Match {
	return Match{Entity: pe.entity, CQZone: pe.cq, ITUZone: pe.itu, Continent: pe.cont, Lat: pe.lat, Lon: pe.lon}
}
