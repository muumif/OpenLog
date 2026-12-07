package app

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// CallGrid is the Check callsign window: where the call
// in the entry line is already in the log, by mode group (rows) and band
// (columns), or by period for contests whose dupe rule is per period.
type CallGrid struct {
	Call        string
	Rows        []string            // mode groups of the contest: CW, PH, RY, DG
	Columns     []string            // bands, or P1…Pn
	Cells       map[string]*qso.QSO // row+"|"+column → the first such QSO
	Row, Column string              // where the entry would go
}

// Cell returns the QSO in a cell, if any.
func (g CallGrid) Cell(row, column string) *qso.QSO { return g.Cells[row+"|"+column] }

// CheckCall fills the Check callsign grid for an entry.
func (s *Session) CheckCall(e Entry) CallGrid {
	q := s.toQSO(e)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := CallGrid{Call: q.Call, Cells: map[string]*qso.QSO{}, Row: scoring.ModeGroup(q.Mode)}
	seen := map[string]bool{}
	for _, m := range s.Def.Modes() {
		if grp := scoring.ModeGroup(m); !seen[grp] {
			seen[grp] = true
			g.Rows = append(g.Rows, grp)
		}
	}
	byPeriod := strings.Contains(s.Rules.DoubleQSO, "PERIOD")
	column := func(x *qso.QSO) string { return x.Band }
	if byPeriod {
		g.Columns = s.periodLabelsLocked()
		column = func(x *qso.QSO) string { return scoring.PeriodLabel(x.Period) }
	} else {
		g.Columns = s.Def.Bands()
		if s.Def.General() {
			// A general log allows every band: show the ones in use
			// (and the entry's), so the grid stays readable.
			used := map[string]bool{q.Band: true}
			for _, x := range s.qsos {
				used[x.Band] = true
			}
			g.Columns = slices.DeleteFunc(slices.Clone(g.Columns), func(b string) bool { return !used[b] })
		}
	}
	g.Column = column(q)
	if len(q.Call) < 3 {
		return g
	}
	for _, x := range s.qsos {
		if x.Call == q.Call && !x.XQSO {
			key := scoring.ModeGroup(x.Mode) + "|" + column(x)
			if g.Cells[key] == nil {
				g.Cells[key] = x
			}
		}
	}
	return g
}

// periodCountLocked is the number of contest periods: PERIOD_NUMBER,
// else CONTEST_LENGTH / PERIOD_LENGTH, else the highest period logged.
func (s *Session) periodCountLocked() int {
	p := s.Rules.Periods
	if p.Number > 0 {
		return p.Number
	}
	if p.ContestMin > 0 && p.LengthMin > 0 {
		return (p.ContestMin + p.LengthMin - 1) / p.LengthMin
	}
	n := 1
	for _, q := range s.qsos {
		n = max(n, q.Period)
	}
	return n
}

// periodLabelsLocked lists the contest's periods: P1 … Pn.
func (s *Session) periodLabelsLocked() []string {
	n := s.periodCountLocked()
	out := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, scoring.PeriodLabel(i))
	}
	return out
}

// MultCheck is one row of the Check multipliers window: the call's
// value for a multiplier and when it was worked in each counting scope.
type MultCheck struct {
	Name, Value string
	Columns     []string            // scope keys; "" alone for once per contest
	Worked      map[string]*qso.QSO // scope key → the QSO that counted it
	Current     string              // the entry's scope key
}

// MultInfo is the Check multipliers window: the call's multipliers and
// the DXCC information line (short and long path, sunrise, sunset).
type MultInfo struct {
	Call, Country     string
	Mults             []MultCheck
	Located           bool
	Bearing, LongPath float64
	Sunrise, Sunset   time.Time
	SunKnown          bool
}

// CheckMults fills the Check multipliers window for an entry.
func (s *Session) CheckMults(e Entry) MultInfo {
	q := s.toQSO(e)
	s.mu.Lock()
	defer s.mu.Unlock()
	info := MultInfo{Call: q.Call}
	if len(q.Call) < 2 {
		return info
	}
	m, found := s.CTY.Lookup(q.Call)
	if found {
		info.Country = m.Entity.Name
		if _, _, ok := s.OwnLocation(); ok {
			info.Located = true
			info.Bearing, _ = s.pathTo(m.Lat, m.Lon)
			info.LongPath = math.Mod(info.Bearing+180, 360)
		}
		info.Sunrise, info.Sunset, info.SunKnown = geo.SunTimes(time.Now().UTC(), m.Lat, m.Lon)
	}
	for i, mv := range s.Engine.MultValues(q) {
		if !mv.OK && found {
			// Zone multipliers come from the exchange; before it is typed
			// use the call's zone from the country file.
			switch mv.Rule.Type {
			case "CQZONE":
				mv.Value, mv.OK = strconv.Itoa(m.CQZone), m.CQZone > 0
			case "ITUZONE":
				mv.Value, mv.OK = strconv.Itoa(m.ITUZone), m.ITUZone > 0
			}
		}
		if !mv.OK {
			continue
		}
		mc := MultCheck{Name: mv.Rule.Name(), Value: mv.Value, Worked: map[string]*qso.QSO{},
			Columns: s.scopeColumnsLocked(mv.Rule.Count), Current: s.Engine.ScopeKey(mv.Rule.Count, q)}
		for _, x := range s.qsos {
			if x.Calc.IsNewMult(i+1) && x.Calc.Mults[i] == mv.Value {
				if key := s.Engine.ScopeKey(mv.Rule.Count, x); mc.Worked[key] == nil {
					mc.Worked[key] = x
				}
			}
		}
		info.Mults = append(info.Mults, mc)
	}
	return info
}

// scopeColumnsLocked lists every scope key of a COUNT rule in the order
// the engine builds them: period, band, mode.
func (s *Session) scopeColumnsLocked(count string) []string {
	keys := []string{""}
	extend := func(parts []string) {
		var next []string
		for _, k := range keys {
			for _, p := range parts {
				if k == "" {
					next = append(next, p)
				} else {
					next = append(next, k+"/"+p)
				}
			}
		}
		keys = next
	}
	if strings.Contains(count, "PERIOD") {
		extend(s.periodLabelsLocked())
	}
	if strings.Contains(count, "BAND") {
		extend(s.Def.Bands())
	}
	if strings.Contains(count, "MODE") {
		seen := map[string]bool{}
		var ms []string
		for _, m := range s.Def.Modes() {
			if cm := s.Engine.ContestMode(m); !seen[cm] {
				seen[cm] = true
				ms = append(ms, cm)
			}
		}
		extend(ms)
	}
	return keys
}
