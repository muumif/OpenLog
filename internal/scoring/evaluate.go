package scoring

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/qso"
)

// Reasons for invalid QSOs.
const (
	ReasonBand      = "band not in this contest"
	ReasonMode      = "mode not in this contest"
	ReasonExchange  = "exchange not valid"
	ReasonZone      = "zone not valid"
	ReasonGrid      = "locator not valid"
	ReasonMult      = "multiplier not valid"
	ReasonCallsign  = "callsign not valid"
	ReasonEntry     = "entry not valid"
	ReasonFieldNeed = "exchange missing"
)

// Engine evaluates QSOs for one contest and station.
type Engine struct {
	Rules  *Rules
	CTY    *cty.Database
	own    stationInfo
	env    *expr.Env
	worked []map[string]int // per mult: scope key -> times worked
	dupes  map[string][]time.Time
	log    []*qso.QSO
}

// NewEngine prepares an engine. The CTY database may be nil (no DXCC data).
func NewEngine(r *Rules, db *cty.Database, st Station) *Engine {
	e := &Engine{Rules: r, CTY: db, own: resolveStation(st, db)}
	e.env = &expr.Env{Vars: map[string]expr.Value{}, Funcs: helperFuncs()}
	e.Reset()
	return e
}

// Station returns the own station configuration.
func (e *Engine) Station() Station { return e.own.st }

// Reset clears worked state.
func (e *Engine) Reset() {
	e.worked = make([]map[string]int, len(e.Rules.Mults))
	for i := range e.worked {
		e.worked[i] = map[string]int{}
	}
	e.dupes = map[string][]time.Time{}
	e.log = nil
}

// EvaluateAll re-evaluates the complete log in chronological order and
// updates each QSO's Calc fields.
func (e *Engine) EvaluateAll(qsos []*qso.QSO) {
	e.Reset()
	sorted := append([]*qso.QSO(nil), qsos...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].Time.Equal(sorted[j].Time) {
			return sorted[i].Time.Before(sorted[j].Time)
		}
		return sorted[i].ID < sorted[j].ID
	})
	for _, q := range sorted {
		e.Add(q)
	}
}

// Add evaluates q against everything added before it and records it.
func (e *Engine) Add(q *qso.QSO) {
	var st evalState
	q.Calc = e.check(q, false, &st)
	e.commit(q, &st)
}

// Check evaluates q without recording it.
func (e *Engine) Check(q *qso.QSO) qso.Calc { return e.check(q, false, nil) }

// Preview is Check for a QSO still being typed: missing mandatory exchange
// fields do not make it invalid, so dupe and new-multiplier status show early.
func (e *Engine) Preview(q *qso.QSO) qso.Calc { return e.check(q, true, nil) }

// evalState is what check works out that commit needs to record a QSO:
// its dupe key and the worked-table key of each multiplier it counts for.
type evalState struct {
	dupeKey  string
	multKeys []string // per multiplier rule; "" when the rule does not apply
}

// check evaluates q. When st is not nil it is filled for commit.
func (e *Engine) check(q *qso.QSO, partial bool, st *evalState) qso.Calc {
	f := e.fields(q)
	var c qso.Calc
	if f.ok {
		c.DXCC = f.match.Entity.Prefix
		c.CQZone = strconv.Itoa(f.match.CQZone)
		c.ITUZone = strconv.Itoa(f.match.ITUZone)
		c.Cont = f.match.Continent
	}
	c.WPX = cty.WPXPrefix(q.Call)
	if q.XQSO {
		return c
	}
	if reason := e.validate(q, f, partial); reason != "" {
		c.Invalid, c.Reason = true, reason
	}
	dk := e.dupeKey(q)
	c.Dupe = e.isDupeKey(dk, q)
	if c.Invalid || c.Dupe {
		return c
	}
	pts, valid := e.points(q, f)
	if !valid {
		c.Invalid, c.Reason = true, ReasonEntry
		return c
	}
	c.Points = pts
	if st != nil {
		st.dupeKey, st.multKeys = dk, make([]string, len(e.Rules.Mults))
	}
	for i, m := range e.Rules.Mults {
		val, ok := e.multValue(m, q, f)
		if !ok {
			continue
		}
		key := m.scope.key(e, q) + "|" + val
		if st != nil {
			st.multKeys[i] = key
		}
		if i >= 3 {
			continue
		}
		limit := 1
		if n, ok := m.Repeat[val]; ok {
			limit = n
		}
		if e.worked[i][key] < limit {
			c.Mults[i] = val
			c.MultKey |= 1 << i
		}
	}
	return c
}

// commit records a QSO that check evaluated into st.
func (e *Engine) commit(q *qso.QSO, st *evalState) {
	e.log = append(e.log, q)
	if q.XQSO || q.Calc.Invalid || q.Calc.Dupe {
		return
	}
	e.dupes[st.dupeKey] = append(e.dupes[st.dupeKey], q.Time)
	for i, key := range st.multKeys {
		if key != "" {
			e.worked[i][key]++
		}
	}
}

// Log returns the QSOs added so far, in evaluation order.
func (e *Engine) Log() []*qso.QSO { return e.log }

func (e *Engine) fields(q *qso.QSO) *qsoFields {
	if q == nil {
		q = &qso.QSO{} // own-station only evaluation (e.g. list conditions on CONFIG fields)
	}
	f := &qsoFields{own: &e.own, q: q, mode: e.ContestMode(q.Mode)}
	if e.CTY != nil {
		f.match, f.ok = e.CTY.Lookup(q.Call)
	}
	return f
}

// ContestMode maps a radio mode onto one of the contest's modes.
func (e *Engine) ContestMode(mode string) string {
	mode = strings.ToUpper(mode)
	if g, ok := e.Rules.modeGroups[mode]; ok {
		return g
	}
	for _, m := range e.Rules.Modes {
		if strings.EqualFold(m, mode) {
			return strings.ToUpper(m)
		}
	}
	group := ModeGroup(mode)
	for _, m := range e.Rules.Modes {
		if ModeGroup(m) == group {
			return strings.ToUpper(m)
		}
	}
	return mode
}

// ModeGroup returns the Cabrillo mode family: CW, PH, RY or DG (see
// band.ModeFamily).
func ModeGroup(mode string) string { return band.ModeFamily(mode) }

// MultValue is the value one multiplier rule gives a QSO; OK is false
// when the rule does not apply to it.
type MultValue struct {
	Rule  *MultRule
	Value string
	OK    bool
}

// MultValues returns what every multiplier rule gives a QSO, new or not
// (the check multipliers window).
func (e *Engine) MultValues(q *qso.QSO) []MultValue {
	f := e.fields(q)
	var out []MultValue
	for i, m := range e.Rules.Mults {
		if i >= 3 {
			break
		}
		v, ok := e.multValue(m, q, f)
		out = append(out, MultValue{Rule: m, Value: v, OK: ok})
	}
	return out
}

// ScopeKey is the multiplier counting scope of a QSO for a COUNT rule:
// "" once per contest, else e.g. "20", "P2", "P1/80/CW".
func (e *Engine) ScopeKey(count string, q *qso.QSO) string { return parseScope(count).key(e, q) }

// key is the scope key of q, e.g. "P2/20/CW".
func (s scope) key(e *Engine, q *qso.QSO) string {
	var b strings.Builder
	sep := func() {
		if b.Len() > 0 {
			b.WriteByte('/')
		}
	}
	if s.period {
		b.WriteString(PeriodLabel(q.Period))
	}
	if s.band {
		sep()
		b.WriteString(q.Band)
	}
	if s.mode {
		sep()
		b.WriteString(e.ContestMode(q.Mode))
	}
	return b.String()
}

func (e *Engine) dupeKey(q *qso.QSO) string {
	r := e.Rules.dupe
	var b strings.Builder
	if r.fullCall {
		b.WriteString(strings.ToUpper(q.Call))
	} else {
		b.WriteString(cty.BaseCall(q.Call))
	}
	add := func(s string) { b.WriteByte('|'); b.WriteString(s) }
	if r.period {
		add(PeriodLabel(q.Period))
	}
	if r.band {
		add(q.Band)
	}
	if r.mode {
		add(e.ContestMode(q.Mode))
	}
	if r.rcvd {
		add(strings.ToUpper(q.Rcvd))
	}
	if r.recinfo {
		add(strings.ToUpper(q.RecInfo))
	}
	if r.perDay {
		add(q.Time.UTC().Format("2006-01-02"))
	}
	return b.String()
}

func (e *Engine) isDupe(q *qso.QSO) bool { return e.isDupeKey(e.dupeKey(q), q) }

// isDupeKey is isDupe for q's dupe key dk.
func (e *Engine) isDupeKey(dk string, q *qso.QSO) bool {
	if e.Rules.dupe.none {
		return false
	}
	prev := e.dupes[dk]
	if len(prev) == 0 {
		return false
	}
	if e.Rules.dupe.minuteDiff {
		window := time.Duration(e.Rules.DupeMinutes) * time.Minute
		last := prev[len(prev)-1]
		return q.Time.Sub(last) < window
	}
	return true
}

// DefaultFormat applies the built-in formatting for an exchange type
// before any FIELD_x_FORMAT_FX: zones are zero-padded to two digits and
// serial numbers lose leading zeros.
func DefaultFormat(typ, v string) string {
	switch typ {
	case "CQZONE", "ITUZONE":
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < 100 {
			return fmt.Sprintf("%02d", n)
		}
	case "NR":
		if n, err := strconv.Atoi(v); err == nil {
			return strconv.Itoa(n)
		}
	}
	return v
}

// IsDupe reports whether q would be a dupe of something already added.
func (e *Engine) IsDupe(q *qso.QSO) bool { return e.isDupe(q) }

func (e *Engine) validate(q *qso.QSO, f *qsoFields, partial bool) string {
	if !cty.IsValidCallsign(strings.ToUpper(q.Call)) {
		return ReasonCallsign
	}
	if len(e.Rules.Bands) > 0 && !containsFold(e.Rules.Bands, q.Band) {
		return ReasonBand
	}
	if len(e.Rules.Modes) > 0 && !containsFold(e.Rules.Modes, e.ContestMode(q.Mode)) {
		return ReasonMode
	}
	for _, name := range qso.ExchangeFields {
		fr := e.Rules.Fields[name]
		if fr == nil {
			continue
		}
		val := f.Field(contest.Dest, name)
		typ := fr.TypeFor(f, e.env)
		if val == "" {
			if fr.Mandatory && typ != "" && !partial {
				return ReasonExchange
			}
			continue
		}
		switch typ {
		case "CQZONE":
			if n, err := strconv.Atoi(val); err != nil || n < 1 || n > 40 {
				return ReasonZone
			}
		case "ITUZONE":
			if n, err := strconv.Atoi(val); err != nil || n < 1 || n > 90 {
				return ReasonZone
			}
		case "GRID", "GRID4":
			if !geo.ValidLocator(val) {
				return ReasonGrid
			}
		case "NR":
			if _, err := strconv.Atoi(val); err != nil && fr.Numeric {
				return ReasonExchange
			}
		}
		for _, c := range fr.Check {
			if !c.eval(f, e.env) {
				return ReasonExchange
			}
		}
	}
	return ""
}

// containsFold reports whether list holds s, ignoring case.
func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
}

// multValue extracts the multiplier value of rule m for q.
func (e *Engine) multValue(m *MultRule, q *qso.QSO, f *qsoFields) (string, bool) {
	var raw string
	switch m.Field {
	case "FROM_DXCC":
		raw = f.Field(contest.Dest, "DXCC")
		if raw == "-" {
			raw = ""
		}
		if m.Type == "CONT" {
			raw = f.Field(contest.Dest, "CONT")
		}
	case "FROM_WPX":
		raw = cty.WPXPrefix(q.Call)
	case "CALLSIGN":
		raw = strings.ToUpper(cty.BaseCall(q.Call))
	default:
		raw = strings.ToUpper(f.Field(contest.Dest, m.Field))
	}
	for _, ex := range m.Exceptions {
		if !ex.Cond.Eval(f, e.env) {
			continue
		}
		switch a := strings.ToUpper(ex.Action); {
		case a == "NONE":
			return "", false
		case strings.HasPrefix(a, "VALUE:"):
			return ex.Action[len("VALUE:"):], true
		case a == "DXCC":
			v := f.Field(contest.Dest, "DXCC")
			return v, v != "-" && v != ""
		case a == "PFX_AREA":
			v := f.Field(contest.Dest, "PFX_AREA")
			return v, v != ""
		case a == "WPX":
			return cty.WPXPrefix(q.Call), true
		case a == "CUSTOM_MULT_LIST":
			return e.Rules.MultList.Resolve(raw, f, e.env)
		}
		break
	}
	if raw == "" {
		if m.AddDXCC {
			v := f.Field(contest.Dest, "DXCC")
			return v, v != "-" && v != ""
		}
		return "", false
	}
	switch m.Type {
	case "CQZONE", "ITUZONE":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return "", false
		}
		return strconv.Itoa(n), true
	case "CUSTOM":
		if !e.Rules.MultList.Empty() {
			return e.Rules.MultList.Resolve(raw, f, e.env)
		}
	case "FX":
		if m.FX != nil {
			env := e.env.With(map[string]expr.Value{"$FIELDVALUE": raw, "$CALLSIGN": q.Call})
			env.Field = f.scoped
			v, err := m.FX.EvalString(env)
			if err != nil || v == "" {
				return "", false
			}
			return strings.ToUpper(v), true
		}
	case "PFX_AREA":
		v := f.Field(contest.Dest, "PFX_AREA")
		return v, v != ""
	}
	if m.Field == "RCVD" || strings.HasPrefix(m.Field, "RECINFO") {
		// Exchanges used as mults may be restricted by the custom list.
		if (m.Type == "FIELD" || m.Type == "HQ") || e.Rules.MultList.Empty() {
			return raw, true
		}
		if id, ok := e.Rules.MultList.Resolve(raw, f, e.env); ok {
			return id, true
		}
		return raw, true
	}
	return raw, true
}

// points computes QSO points. valid is false when a rule assigns -1.
func (e *Engine) points(q *qso.QSO, f *qsoFields) (float64, bool) {
	pr := e.Rules.Points
	var base float64
	switch {
	case strings.HasPrefix(pr.Type, "QRB"):
		base = math.Round(e.qrb(q))
		if strings.Contains(pr.Type, "GRIDP2") {
			base += 2
		}
	case strings.HasPrefix(pr.Type, "FROM_TABLE"):
		if pr.Table != nil {
			base = pr.Table.Lookup(f)
		}
	default:
		matched := false
		for _, pl := range pr.Rules {
			if pl.matches(f, e.env, q.Band) {
				base, matched = pl.Points, true
				break
			}
		}
		if !matched && len(pr.Rules) == 0 {
			base = 1
		}
	}
	if base < 0 {
		return 0, false
	}
	if len(pr.CalcF) > 0 {
		qrb := e.qrb(q)
		env := e.env.With(map[string]expr.Value{"VALUE": base, "QRB": qrb})
		outer := env.Resolve
		env.Resolve = func(name string) (expr.Value, bool) {
			if v, ok := e.resolveQRBVar(name, q, qrb); ok {
				return v, true
			}
			return outer(name)
		}
		env.Field = f.scoped
		for _, cf := range pr.CalcF {
			if !cf.Cond.Eval(f, env) {
				continue
			}
			if cf.Band != nil && !cf.Band.MatchString(q.Band) {
				continue
			}
			if cf.Guard != nil {
				if ok, err := cf.Guard.EvalBool(env); err != nil || !ok {
					continue
				}
			}
			v, err := cf.Expr.EvalNumber(env)
			if err != nil {
				continue
			}
			if v < 0 {
				return 0, false
			}
			base = v
			break
		}
	}
	if mul, ok := pr.BandBonus[q.Band]; ok && mul > 0 {
		base *= mul
	}
	return base, true
}

func (pl PointsLine) matches(f *qsoFields, env *expr.Env, bandName string) bool {
	if pl.Band != nil && !pl.Band.MatchString(bandName) {
		return false
	}
	if pl.Mode != nil && !pl.Mode.MatchString(f.mode) {
		return false
	}
	if !pl.Src.Eval(f, env) || !pl.Dest.Eval(f, env) {
		return false
	}
	return pl.Extra == nil || pl.Extra.Eval(f, env)
}

// resolveQRBVar handles VALUE{QRB:LOC} (distance from the worked station to
// LOC), VALUE{*QRB:LOC} (from the own station to LOC) and VALUE{QRB:IARU}
// (the normal QSO distance).
func (e *Engine) resolveQRBVar(name string, q *qso.QSO, qrb float64) (expr.Value, bool) {
	open := strings.IndexByte(name, '{')
	if open < 0 || !strings.HasSuffix(name, "}") {
		return nil, false
	}
	arg := name[open+1 : len(name)-1]
	own := strings.HasPrefix(arg, "*")
	arg = strings.TrimPrefix(arg, "*")
	kind, loc, _ := strings.Cut(arg, ":")
	if !strings.EqualFold(kind, "QRB") {
		return nil, false
	}
	if strings.EqualFold(loc, "IARU") || loc == "" {
		return qrb, true
	}
	from := e.dxGrid(q)
	if own {
		from = e.own.st.Grid
	}
	km, _, err := geo.QRB(from, loc)
	if err != nil {
		return 0.0, true
	}
	return km, true
}

// qrb returns the distance between own grid and the grid in the exchange.
func (e *Engine) qrb(q *qso.QSO) float64 {
	km, _, err := geo.QRB(e.own.st.Grid, e.dxGrid(q))
	if err != nil {
		return 0
	}
	return km
}

// dxGrid returns the locator of the worked station from the exchange.
func (e *Engine) dxGrid(q *qso.QSO) string {
	grid := ""
	for _, name := range qso.ExchangeFields {
		if fr := e.Rules.Fields[name]; fr != nil && strings.HasPrefix(fr.Type, "GRID") {
			grid = q.Exchange(name)
			break
		}
	}
	if grid == "" {
		grid = q.Rcvd
	}
	return grid
}
