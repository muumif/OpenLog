// Package prefill provides exchange prefill ("call history") databases,
// regular-expression exchange guessing and frequency warning files from the
// Database directory.
package prefill

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/qso"
)

// DB is a CALL=col1;col2;... file.
type DB struct {
	rows map[string][]string
}

// LoadDB reads a prefill database.
func LoadDB(path string) (*DB, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	db := &DB{rows: map[string][]string{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		call, rest, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		db.rows[strings.ToUpper(strings.TrimSpace(call))] = strings.Split(rest, ";")
	}
	return db, sc.Err()
}

// Len returns the number of calls.
func (db *DB) Len() int { return len(db.rows) }

// Calls returns all calls (used to build an SCP list from the exchange DB).
func (db *DB) Calls() []string {
	out := make([]string, 0, len(db.rows))
	for c := range db.rows {
		out = append(out, c)
	}
	return out
}

// Column returns the 1-based column for call; the base call is tried when
// the full call (with /P etc.) is unknown.
func (db *DB) Column(call string, col int) (string, bool) {
	if col <= 0 {
		return "", false
	}
	row, ok := db.rows[strings.ToUpper(call)]
	if !ok {
		row, ok = db.rows[cty.BaseCall(call)]
	}
	if !ok || col > len(row) {
		return "", false
	}
	v := strings.TrimSpace(row[col-1])
	return v, v != ""
}

// Guess is a RGX_GUESS_DB rule: field;dxcc-regex;default;file.
type Guess struct {
	Field   string
	DXCC    *contest.Pattern
	Default string
	rules   []guessRule
}

type guessRule struct {
	re    *contest.Pattern
	value string
}

// LoadGuess reads a regex guess definition and its file.
func LoadGuess(spec, dir string) (*Guess, error) {
	p := strings.Split(spec, ";")
	if len(p) < 4 {
		return nil, os.ErrInvalid
	}
	re, err := contest.CompilePattern(p[1])
	if err != nil {
		return nil, err
	}
	g := &Guess{Field: strings.ToUpper(p[0]), DXCC: re, Default: p[2]}
	f, err := os.Open(filepath.Join(dir, p[3]))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.LastIndexByte(line, '=')
		if i <= 0 {
			continue
		}
		if r, err := contest.CompilePattern(line[:i]); err == nil {
			g.rules = append(g.rules, guessRule{re: r, value: line[i+1:]})
		}
	}
	return g, sc.Err()
}

// Apply returns the guessed value for call when its DXCC matches.
func (g *Guess) Apply(call, dxcc string) (string, bool) {
	if !g.DXCC.MatchString(dxcc) {
		return "", false
	}
	call = strings.ToUpper(call)
	for _, r := range g.rules {
		if r.re.MatchString(call) {
			return r.value, true
		}
	}
	if g.Default != "" && !strings.EqualFold(g.Default, "NONE") {
		return g.Default, true
	}
	return "", false
}

// Warning is one frequency warning: mode regex, kHz range, message.
type Warning struct {
	Mode     *contest.Pattern
	From, To float64
	Message  string
}

// LoadWarnings reads a *_warning.txt file.
func LoadWarnings(path string) ([]Warning, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Warning
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.SplitN(line, ";", 3)
		if len(p) != 3 {
			continue
		}
		lo, hi, _ := strings.Cut(p[1], "-")
		w := Warning{Message: p[2]}
		w.From, _ = strconv.ParseFloat(lo, 64)
		w.To, _ = strconv.ParseFloat(hi, 64)
		if w.Mode, err = contest.CompilePattern(p[0]); err != nil {
			continue
		}
		out = append(out, w)
	}
	return out, sc.Err()
}

// Check returns the warning message for a mode/frequency, if any.
func Check(ws []Warning, mode string, khz float64) (string, bool) {
	for _, w := range ws {
		if khz >= w.From && khz <= w.To && w.Mode.MatchString(strings.ToUpper(mode)) {
			return w.Message, true
		}
	}
	return "", false
}

// Set is everything a contest needs for prefill: up to five DB files with
// column mappings, regex guesses and warnings.
type Set struct {
	Files    []FileMapping
	Guesses  []*Guess
	Warnings []Warning
}

// FileMapping maps database columns to exchange fields.
type FileMapping struct {
	DB      *DB
	Columns map[string]int // RCVD, RECINFO, RECINFO2, RECINFO3 -> column
}

var fieldNames = qso.ExchangeFields[:]

// Load builds the prefill set for a contest definition. mode replaces
// {MODE} in per-mode database file names.
func Load(d *contest.Definition, dbDir, mode string) (*Set, []error) {
	s := &Set{}
	var errs []error
	for _, n := range []string{"", "1", "2", "3", "4", "5"} {
		key := "DB_FILE" + n
		name := d.Get(key)
		if name == "" {
			continue
		}
		name = strings.ReplaceAll(name, "{MODE}", mode)
		db, err := LoadDB(filepath.Join(dbDir, name))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		fm := FileMapping{DB: db, Columns: map[string]int{}}
		for _, f := range fieldNames {
			if c := d.Int(key+"_COL_"+f, -1); c > 0 {
				fm.Columns[f] = c
			}
		}
		s.Files = append(s.Files, fm)
	}
	for _, spec := range d.All("RGX_GUESS_DB") {
		g, err := LoadGuess(spec, dbDir)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		s.Guesses = append(s.Guesses, g)
	}
	if w := d.Get("WARNING_FILE"); w != "" {
		ws, err := LoadWarnings(filepath.Join(dbDir, w))
		if err != nil {
			errs = append(errs, err)
		}
		s.Warnings = ws
	}
	return s, errs
}

// Fill returns prefill values per exchange field for a call. Earlier
// database files win; regex guesses fill remaining fields.
func (s *Set) Fill(call, dxcc string) map[string]string {
	out := map[string]string{}
	for _, f := range s.Files {
		for field, col := range f.Columns {
			if _, done := out[field]; done {
				continue
			}
			if v, ok := f.DB.Column(call, col); ok {
				out[field] = v
			}
		}
	}
	for _, g := range s.Guesses {
		if _, done := out[g.Field]; done {
			continue
		}
		if v, ok := g.Apply(call, dxcc); ok {
			out[g.Field] = v
		}
	}
	return out
}
