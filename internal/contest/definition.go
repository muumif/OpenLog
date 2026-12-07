// Package contest loads contest definitions, OpenLog's own YAML files
// (contests/*.yaml and the operator's contests folder), into the
// key=value model the scoring engine runs on (Definition), and parses the
// rule predicates they use.
package contest

import (
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest/expr"
)

// Definition is one contest definition, lowered from YAML. Values are kept by
// upper-case key in file order because many keys repeat (CW_MESSAGE_1,
// POINTS_FIELD_BAND_MODE, MULT1_EXCEPTION ...).
type Definition struct {
	ID       string // the YAML id, e.g. "cqww"
	Path     string
	keys     map[string][]string
	order    []string
	MultList []MultEntry // the YAML list:
	Problems []string    // non-fatal syntax problems
	// Origin is OriginOpenLog for definitions loaded from YAML.
	Origin string
	// Aliases are other names of the contest (YAML definitions' aliases:),
	// found by Library.Find like the name.
	Aliases []string
	// Fields maps the exchange field ids to the engine's fields (RCVD,
	// RECINFO, RECINFO2, RECINFO3), so {zone} in a message is what was
	// received in the zone field.
	Fields map[string]string
	// Programs holds the compiled expressions of a YAML definition by the
	// name its keys refer to them with (see CompileExpr).
	Programs map[string]expr.Evaluable
}

// OriginOpenLog marks definitions loaded from OpenLog's YAML format.
const OriginOpenLog = "openlog"

// CompileExpr compiles an expression from one of the definition's keys:
// the name of one of its Programs, or source text in the key=value
// files' expression language.
func (d *Definition) CompileExpr(src string) (expr.Evaluable, error) {
	if d != nil {
		if p, ok := d.Programs[strings.TrimSpace(src)]; ok {
			return p, nil
		}
	}
	return compileExpr(src)
}

// MultEntry is one entry of the contest's multiplier list.
type MultEntry struct {
	ID          string   // multiplier value, e.g. "WY"
	Aliases     []string // accepted inputs mapping to ID
	Description string
	Group       string    // list group, e.g. a call area
	ValidFor    Condition // when the entry counts; zero value = always
	hasValidFor bool
}

// HasValidFor reports whether the entry counts only under a condition.
func (e MultEntry) HasValidFor() bool { return e.hasValidFor }

func (d *Definition) newEntry(id string, aliases []string, desc, group string, vf *Condition) MultEntry {
	e := MultEntry{ID: strings.ToUpper(id), Aliases: aliases, Description: desc, Group: group}
	if vf != nil {
		e.ValidFor, e.hasValidFor = *vf, true
	}
	return e
}

// Keys returns all keys in first-appearance order.
func (d *Definition) Keys() []string { return d.order }

// Has reports whether key is present.
func (d *Definition) Has(key string) bool { _, ok := d.keys[strings.ToUpper(key)]; return ok }

// Get returns the last value of key, or "" if missing.
func (d *Definition) Get(key string) string {
	v := d.keys[strings.ToUpper(key)]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// GetDefault returns the value of key or def when missing or empty.
func (d *Definition) GetDefault(key, def string) string {
	if v := d.Get(key); v != "" {
		return v
	}
	return def
}

// All returns every value of a repeated key.
func (d *Definition) All(key string) []string { return d.keys[strings.ToUpper(key)] }

// List splits a ';' separated value.
func (d *Definition) List(key string) []string { return SplitList(d.Get(key)) }

// Bool interprets YES/NO values; def applies when the key is missing.
func (d *Definition) Bool(key string, def bool) bool {
	v := strings.ToUpper(d.Get(key))
	switch v {
	case "YES", "TRUE", "1", "ON":
		return true
	case "NO", "FALSE", "0", "OFF":
		return false
	}
	return def
}

// Int returns an integer value or def.
func (d *Definition) Int(key string, def int) int {
	n, err := strconv.Atoi(d.Get(key))
	if err != nil {
		return def
	}
	return n
}

// SplitList splits "a;b;c" into trimmed, non-empty elements.
func SplitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Name is the human readable contest name.
func (d *Definition) Name() string { return d.GetDefault("CONTESTNAME", d.ID) }

// Bands lists the contest bands.
func (d *Definition) Bands() []string { return d.List("BANDS") }

// Modes lists the contest modes.
func (d *Definition) Modes() []string { return d.List("MODES") }

// General reports whether this is a general log (GENERAL_LOG=YES):
// everyday logging rather than a contest.
func (d *Definition) General() bool { return d.Bool("GENERAL_LOG", false) }

// Group is the CONTESTGROUP used to organize the contest selection list.
func (d *Definition) Group() string { return d.Get("CONTESTGROUP") }
