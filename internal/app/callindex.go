package app

import (
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// callIndex is the log looked up by call, multiplier and time, for the
// checks run on every keystroke. Session builds it when first needed
// and drops it whenever the log changes (callsLocked, staleLocked), so
// a check never reads the whole log.
type callIndex struct {
	byCall   map[string][]*qso.QSO // QSOs with each call, in id order
	calls    []string              // the distinct calls, in the order first logged
	bands    map[string]bool       // bands in the log
	newMults map[multKey][]*qso.QSO
	earliest time.Time // zero for an empty log
	latest   time.Time
}

// multKey is a multiplier (0-based rule) and its value.
type multKey struct {
	rule  int
	value string
}

// callsLocked returns the index, building it when the log changed.
func (s *Session) callsLocked() *callIndex {
	if s.calls != nil {
		return s.calls
	}
	x := &callIndex{byCall: map[string][]*qso.QSO{}, bands: map[string]bool{}, newMults: map[multKey][]*qso.QSO{}}
	for _, q := range s.qsos {
		list, seen := x.byCall[q.Call]
		if !seen {
			x.calls = append(x.calls, q.Call)
		}
		x.byCall[q.Call] = append(list, q)
		x.bands[q.Band] = true
		for i, v := range q.Calc.Mults {
			if q.Calc.IsNewMult(i + 1) {
				k := multKey{i, v}
				x.newMults[k] = append(x.newMults[k], q)
			}
		}
		if x.earliest.IsZero() || q.Time.Before(x.earliest) {
			x.earliest = q.Time
		}
		if q.Time.After(x.latest) {
			x.latest = q.Time
		}
	}
	s.calls = x
	return x
}

// staleLocked drops the index and the score summary after a change to the
// log or its scores.
func (s *Session) staleLocked() { s.calls, s.summary = nil, nil }
