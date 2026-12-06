package scoring

import (
	"strings"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
)

// MultList is the custom multiplier list of a contest (the YAML list:).
type MultList struct {
	Entries []contest.MultEntry
}

func newMultList(entries []contest.MultEntry) *MultList {
	return &MultList{Entries: entries}
}

// Empty reports whether the contest has no custom list.
func (l *MultList) Empty() bool { return l == nil || len(l.Entries) == 0 }

// Resolve maps an entered value to its multiplier ID, honouring aliases and
// conditions (an entry's when:). ok is false when the value is not in the list.
func (l *MultList) Resolve(value string, f contest.Fields, env *expr.Env) (string, bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" || l.Empty() {
		return "", false
	}
	for _, e := range l.Entries {
		if e.HasValidFor() && !e.ValidFor.Eval(f, env) {
			continue
		}
		if e.ID == value {
			return e.ID, true
		}
		for _, a := range e.Aliases {
			if strings.EqualFold(a, value) {
				return e.ID, true
			}
		}
	}
	return "", false
}

// Visible returns the entries that apply for the given own-station fields,
// used by the multiplier windows.
func (l *MultList) Visible(f contest.Fields, env *expr.Env) []contest.MultEntry {
	var out []contest.MultEntry
	for _, e := range l.Entries {
		if !e.HasValidFor() || e.ValidFor.Eval(f, env) {
			out = append(out, e)
		}
	}
	return out
}
