// Package scoring evaluates a log against a contest definition: dupes,
// validity, points, multipliers and the score summary.
package scoring

import (
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/qso"
)

// Station is the own-station contest configuration (the "Contest
// configuration" dialog and log header).
type Station struct {
	Call                          string
	Operators                     string
	OpName                        string
	Exchange                      string // sent exchange (CONFIG->EXCHANGE)
	State                         string
	Grid                          string
	CQZone                        string
	ITUZone                       string
	DXCC                          string // overrides the entity derived from Call when set
	Category                      string // e.g. SINGLE-OP, MULTI-OP
	Class                         string // power class or contest specific class
	Power                         string
	Overlay                       string
	StationCat                    string // CATEGORY-STATION
	Mode                          string // CATEGORY-MODE
	Band                          string // CATEGORY-BAND
	Assisted                      string
	Transmitter                   string
	TimeCat                       string
	Email                         string
	Club                          string
	Name                          string
	Address                       [3]string
	City, Zip, AddrState, Country string
	Location                      string
	ARRLRR                        string
}

// stationInfo is the own station resolved through the country file.
type stationInfo struct {
	st    Station
	match cty.Match
	ok    bool
	wpx   string
}

func resolveStation(st Station, db *cty.Database) stationInfo {
	si := stationInfo{st: st, wpx: cty.WPXPrefix(st.Call)}
	if db != nil {
		si.match, si.ok = db.Lookup(st.Call)
		if st.DXCC != "" {
			if e := db.EntityByPrefix(st.DXCC); e != nil {
				si.match = cty.Match{Entity: e, CQZone: e.CQZone, ITUZone: e.ITUZone, Continent: e.Continent, Lat: e.Lat, Lon: e.Lon}
				si.ok = true
			}
		}
	}
	return si
}

func (si stationInfo) field(name string) string {
	switch name {
	case "CALL", "CALLSIGN":
		return strings.ToUpper(si.st.Call)
	case "DXCC":
		if si.ok {
			return si.match.Entity.Prefix
		}
	case "CONT":
		if si.ok {
			return si.match.Continent
		}
	case "CQZONE":
		if si.st.CQZone != "" {
			return si.st.CQZone
		}
		if si.ok {
			return strconv.Itoa(si.match.CQZone)
		}
	case "ITUZONE":
		if si.st.ITUZone != "" {
			return si.st.ITUZone
		}
		if si.ok {
			return strconv.Itoa(si.match.ITUZone)
		}
	case "WPX":
		return si.wpx
	case "PFX_AREA":
		if si.ok {
			return prefixArea(si.match.Entity.Prefix, si.st.Call)
		}
	case "EXCHANGE":
		return strings.ToUpper(si.st.Exchange)
	case "STATE":
		return strings.ToUpper(si.st.State)
	case "GRID", "GRIDSQUARE":
		return strings.ToUpper(si.st.Grid)
	case "CLASS":
		return strings.ToUpper(si.st.Class)
	case "CATEGORY":
		return strings.ToUpper(si.st.Category)
	case "OVERLAY":
		return strings.ToUpper(si.st.Overlay)
	case "POWER":
		return strings.ToUpper(si.st.Power)
	case "MODE":
		return strings.ToUpper(si.st.Mode)
	case "STATION":
		return strings.ToUpper(si.st.StationCat)
	case "OPNAME":
		return strings.ToUpper(si.st.OpName)
	case "ARRLRR":
		return strings.ToUpper(si.st.ARRLRR)
	}
	return ""
}

// prefixArea returns entity prefix plus the call-area digit, e.g. SM + SM7IUN -> SM7.
func prefixArea(entity, call string) string {
	base := cty.EffectivePrefixSource(call)
	for i := 0; i < len(base); i++ {
		if base[i] >= '0' && base[i] <= '9' {
			return strings.TrimRight(entity, "0123456789") + string(base[i])
		}
	}
	return entity
}

// qsoFields implements contest.Fields for one QSO being evaluated.
type qsoFields struct {
	own   *stationInfo
	q     *qso.QSO
	match cty.Match
	ok    bool
	mode  string // contest mode of the QSO
}

// scoped is Field for expression environments (expr.Env.Field).
func (f *qsoFields) scoped(scope, name string) string { return f.Field(contest.Scope(scope), name) }

func (f *qsoFields) Field(scope contest.Scope, name string) string {
	switch scope {
	case contest.Source, contest.Config:
		return f.own.field(name)
	}
	q := f.q
	switch name {
	case "CALL", "CALLSIGN":
		return q.Call
	case "DXCC":
		if f.ok {
			return f.match.Entity.Prefix
		}
		return "-"
	case "CONT":
		if f.ok {
			return f.match.Continent
		}
	case "CQZONE":
		if f.ok {
			return strconv.Itoa(f.match.CQZone)
		}
	case "ITUZONE":
		if f.ok {
			return strconv.Itoa(f.match.ITUZone)
		}
	case "WPX":
		return cty.WPXPrefix(q.Call)
	case "PFX_AREA":
		if f.ok {
			return prefixArea(f.match.Entity.Prefix, q.Call)
		}
	case "RCVD", "RECINFO", "RECINFO2", "RECINFO3":
		return q.Exchange(name)
	case "MODE":
		return f.mode
	case "BAND":
		return q.Band
	case "TIME_HOUR":
		return q.Time.UTC().Format("15")
	case "NR":
		return strconv.Itoa(q.Nr)
	case "STN":
		return q.Stn
	case "OPERATOR":
		return q.Operator
	case "PERIOD":
		return strconv.Itoa(q.Period)
	}
	return ""
}
