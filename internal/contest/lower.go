package contest

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/qso"
)

var (
	idRe        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	fieldIDRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	adifFieldRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

// Definition lowers the file into the engine's key=value model, the same
// one the data folder's files load into, so both run through one scoring
// and export path. Expressions are compiled here and stored in Programs.
func (f *File) Definition() (*Definition, error) {
	l := &lowering{f: f, d: &Definition{
		ID: f.ID, keys: map[string][]string{}, Origin: OriginOpenLog,
		Programs: map[string]expr.Evaluable{}, Aliases: f.Aliases,
	}, fields: map[string]string{}}
	l.lower()
	l.d.Fields = l.fields
	if len(l.errs) > 0 {
		id := f.ID
		if id == "" {
			id = "definition"
		}
		return nil, fmt.Errorf("%s: %s", id, strings.Join(l.errs, "; "))
	}
	return l.d, nil
}

// exchangeSlots are the engine's received exchange fields, in order.
var exchangeSlots = qso.ExchangeFields[:]

// fieldKinds maps exchange field kinds to the engine's field types.
var fieldKinds = map[string]string{
	"serial": "NR", "cq_zone": "CQZONE", "itu_zone": "ITUZONE", "grid": "GRID",
	"grid4": "GRID4", "list": "MULT", "name": "NAME", "text": "CUSTOM", "continent": "CONT",
	"note": "NOTE",
}

// cabrilloNames maps Cabrillo QSO line items to the export's terms;
// exchange field ids are added per definition.
var cabrilloNames = map[string]string{
	"freq": "FREQ", "mode": "MODE", "date": "DATE", "time": "TIME", "mycall": "MYCALL",
	"call": "CALL", "rst": "SENT", "rst_rcvd": "RCVD1", "serial": "NR",
	"exchange_or_serial": "EXCHORSERIAL", "exchange_or_itu_zone": "EXCHORITUZONE", "cq_zone": "MYCQZONE", "itu_zone": "MYITUZONE",
	"exchange": "EXCHANGE", "state": "STATE", "grid": "GRID", "grid4": "GRID4", "name": "OPNAME",
	"power": "POWER", "class": "CLASS", "transmitter": "(STN)", "points": "PTS", "period": "PERIOD",
}

// messageKeys maps message keys to the engine's function key names.
var messageKeys = map[string]string{
	"f1": "1", "f2": "2", "f3": "3", "f4": "4", "f5": "5", "f6": "6", "f7": "7",
	"ins": "INS", "plus": "PLUS",
}

// scopes are the per-count and dupe scopes ("band_mode" ...).
var scopes = map[string]string{
	"contest": "ALL", "band": "PER_BAND", "mode": "PER_MODE", "band_mode": "PER_BAND_MODE",
	"period": "PER_PERIOD", "period_band": "PER_PERIOD_BAND", "period_mode": "PER_PERIOD_MODE",
	"period_band_mode": "PER_PERIOD_BAND_MODE", "none": "NONE",
}

type lowering struct {
	f      *File
	d      *Definition
	fields map[string]string // exchange id -> engine field
	dest   map[string]string // dest.<name> for expressions
	errs   []string
}

func (l *lowering) errorf(format string, args ...any) {
	l.errs = append(l.errs, fmt.Sprintf(format, args...))
}

// lowerBandChanges sets the band change rule (band_changes).
func (l *lowering) lowerBandChanges() {
	b := l.f.BandChanges
	if b == nil {
		return
	}
	switch {
	case b.MinTime < 0 || b.PerHour < 0:
		l.errorf("band_changes: min_time and per_hour cannot be negative")
		return
	case b.MinTime == 0 && b.PerHour == 0:
		l.errorf("band_changes: give min_time, per_hour or both")
		return
	}
	if b.MinTime != 0 {
		l.set("BAND_CHANGE_MIN_TIME", strconv.Itoa(b.MinTime.Minutes()))
	}
	if b.PerHour != 0 {
		l.set("BAND_CHANGE_PER_HOUR", strconv.Itoa(b.PerHour))
	}
	l.setBool("BAND_CHANGE_RUNNING_ONLY", b.RunningOnly)
	if len(b.Categories) > 0 {
		cats := make([]string, len(b.Categories))
		for i, c := range b.Categories {
			cats[i] = strings.ToUpper(strings.TrimSpace(c))
		}
		l.set("BAND_CHANGE_CATEGORIES", strings.Join(cats, ";"))
	}
}

func (l *lowering) set(key, value string) {
	if _, seen := l.d.keys[key]; !seen {
		l.d.order = append(l.d.order, key)
	}
	l.d.keys[key] = append(l.d.keys[key], value)
}

func (l *lowering) setBool(key string, v bool) {
	if v {
		l.set(key, "YES")
	} else {
		l.set(key, "NO")
	}
}

func (l *lowering) lower() {
	f := l.f
	if f.Format != FormatVersion {
		l.errorf("format: %d is not supported (want %d)", f.Format, FormatVersion)
		return
	}
	if !idRe.MatchString(f.ID) {
		l.errorf("id: %q must be lower case letters, digits, - and _", f.ID)
	}
	if f.Name == "" {
		l.errorf("name: missing")
	}
	l.set("CONTESTNAME", f.Name)
	l.optional("CONTESTGROUP", f.Group)
	l.optional("CONTESTWEB", f.Web)
	l.optional("CONTESTRULES", f.Rules)
	if f.General {
		l.set("GENERAL_LOG", "YES")
	}
	if len(f.Bands) == 0 {
		l.errorf("bands: missing")
	}
	l.set("BANDS", strings.Join(f.Bands, ";"))
	if len(f.Modes) == 0 {
		l.errorf("modes: missing")
	}
	l.set("MODES", strings.ToUpper(strings.Join(f.Modes, ";")))
	for _, g := range slices.Sorted(maps.Keys(f.ModeGroups)) {
		if !slices.ContainsFunc(f.Modes, func(m string) bool { return strings.EqualFold(m, g) }) {
			l.errorf("mode_groups: %s is not one of the modes", g)
		}
		if len(f.ModeGroups[g]) == 0 {
			l.errorf("mode_groups: %s lists no radio modes", g)
		}
		l.set("MODE_GROUP", strings.ToUpper(g+";"+strings.Join(f.ModeGroups[g], ";")))
	}

	switch f.CountryList {
	case "", "wae":
	case "dxcc":
		l.set("DXCC_DB_USE_ARRL_LIST", "YES")
	default:
		l.errorf("country_list: %q is not wae or dxcc", f.CountryList)
	}
	l.lowerExchange()
	l.lowerDupes()
	if f.MinOffTime != 0 {
		l.set("MIN_OFF_TIME", strconv.Itoa(f.MinOffTime.Minutes()))
	}
	if f.FirstSerial != 0 {
		l.set("INITIAL_SERIAL_NUMBER", strconv.Itoa(f.FirstSerial))
	}
	l.lowerBandChanges()
	l.lowerSchedule() // before periods: its length is CONTEST_LENGTH
	l.lowerPeriods()
	l.lowerSent()
	l.lowerList()
	l.lowerPoints()
	l.lowerMults()
	l.lowerScore()
	l.lowerMessages()
	l.lowerCabrillo()
	l.lowerADIF()
	if f.Livescore.Contest != "" {
		l.set("LIVESCORE_CONTEST_NAME", f.Livescore.Contest)
	}
	if len(f.Livescore.Mults) > 0 {
		l.set("LIVESCORE_MULT", strings.ToUpper(strings.Join(f.Livescore.Mults, ";")))
	}
}

func (l *lowering) optional(key, v string) {
	if v != "" {
		l.set(key, v)
	}
}

func (l *lowering) lowerExchange() {
	f := l.f
	if len(f.Exchange) > len(exchangeSlots) {
		l.errorf("exchange: at most %d fields", len(exchangeSlots))
	}
	l.dest = map[string]string{}
	for k, v := range destFieldNames {
		l.dest[k] = v
	}
	for i, x := range f.Exchange {
		if i >= len(exchangeSlots) {
			break
		}
		slot := exchangeSlots[i]
		where := fmt.Sprintf("exchange[%d]", i)
		switch {
		case !fieldIDRe.MatchString(x.ID):
			l.errorf("%s.id: %q must be lower case letters, digits and _", where, x.ID)
		case destFieldNames[x.ID] != "" || macro.IsPlaceholder(x.ID) || cabrilloNames[x.ID] != "":
			l.errorf("%s.id: %q is a built-in name; choose another", where, x.ID)
		case l.fields[x.ID] != "":
			l.errorf("%s.id: %q is used twice", where, x.ID)
		}
		l.fields[x.ID] = slot
		l.dest[x.ID] = slot
	}
	for i, x := range f.Exchange {
		if i >= len(exchangeSlots) {
			break
		}
		slot := exchangeSlots[i]
		where := fmt.Sprintf("exchange[%d]", i)
		p := "FIELD_" + slot + "_"
		l.set(p+"NAME", cmp.Or(x.Label, x.ID))
		switch {
		case len(x.KindBy) > 0 && x.Kind != "":
			l.errorf("%s: give kind or kind_by, not both", where)
		case len(x.KindBy) > 0:
			var parts []string
			for j, c := range x.KindBy {
				typ, ok := fieldKinds[c.Kind]
				if !ok {
					l.errorf("%s.kind_by[%d].kind: unknown kind %q", where, j, c.Kind)
					continue
				}
				cond := l.condString(c.When, fmt.Sprintf("%s.kind_by[%d].when", where, j))
				parts = append(parts, cond+"="+typ)
			}
			l.set(p+"TYPE", strings.Join(parts, ";"))
		default:
			typ, ok := fieldKinds[x.Kind]
			if !ok {
				l.errorf("%s.kind: unknown kind %q", where, x.Kind)
			}
			l.set(p+"TYPE", typ)
		}
		l.setBool(p+"MANDATORY", x.Required)
		l.setBool(p+"NUMERIC", x.Numeric)
		l.setBool(p+"COPY", x.Copy)
		l.setBool(p+"VISIBLE", !x.Hidden)
		if x.Slash {
			l.set(p+"SLASH_ALLOWED", "YES")
		}
		if x.MaxLength > 0 {
			l.set(p+"MAX_LENGTH", strconv.Itoa(x.MaxLength))
		}
		if x.MinLength > 0 {
			l.set(p+"MIN_LENGTH", strconv.Itoa(x.MinLength))
		}
		var checks []string
		for j, re := range x.Check {
			full := "^(?:" + re + ")$"
			if _, err := regexp.Compile(full); err != nil {
				l.errorf("%s.check[%d]: %v", where, j, err)
				continue
			}
			if unsafeInKey(full) {
				name := l.program(fmt.Sprintf("dest.%s matches %s", x.ID, exprString(full)), where+".check")
				checks = append(checks, "FX("+name+")")
			} else {
				checks = append(checks, "DEST->"+slot+":"+full)
			}
		}
		if x.InList {
			checks = append(checks, "DEST->"+slot+":CUSTOM_MULT_LIST")
		}
		if len(checks) > 0 {
			l.set(p+"RGX_CHECK", strings.Join(checks, ";"))
		}
		if x.Format != "" {
			l.set(p+"FORMAT_FX", l.program(x.Format, where+".format"))
		}
	}
}

// unsafeInKey reports whether a pattern would break the key=value
// model's separators; such patterns go through a program instead.
func unsafeInKey(s string) bool { return strings.ContainsAny(s, ";=") || strings.Contains(s, ">>") }

func (l *lowering) lowerDupes() {
	f := l.f
	def := "band"
	if f.General {
		def = "none"
	}
	v := cmp.Or(f.Dupes, def)
	rule, ok := scopes[v]
	if !ok {
		l.errorf("dupes: unknown value %q", v)
	}
	if f.DupeWindow != 0 {
		rule += "_MINUTE_DIFFERENCE"
		l.set("DOUBLE_QSO_MINUTE_DIFFERENCE", strconv.Itoa(f.DupeWindow.Minutes()))
	}
	l.set("DOUBLE_QSO", rule)
	if f.PortableDistinct {
		l.set("SLASH_MULTIPLE_QSOS", "YES")
	}
}

// weekdays are the day names a schedule start may begin with.
var weekdays = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

// lowerSchedule writes CONTEST_START, CONTEST_LENGTH and
// OPERATING_TIME_MAX from schedule.
func (l *lowering) lowerSchedule() {
	s := l.f.Schedule
	if s == nil {
		return
	}
	if len(s.Start) == 0 || s.Length <= 0 {
		l.errorf("schedule: give start and length")
		return
	}
	starts := make([]string, 0, len(s.Start))
	for _, v := range s.Start {
		norm, ok := ScheduleStart(v)
		if !ok {
			l.errorf("schedule.start: %q is not a UTC start such as \"sat 00:00\" or \"10:00\"", v)
			return
		}
		starts = append(starts, norm)
	}
	if p := l.f.Periods; p != nil && p.Contest != 0 && p.Contest != s.Length {
		l.errorf("schedule.length and periods.contest differ")
	}
	l.set("CONTEST_START", strings.Join(starts, ";"))
	l.set("CONTEST_LENGTH", strconv.Itoa(s.Length.Minutes()))
	cats := make([]string, 0, len(s.Operating))
	for c := range s.Operating {
		cats = append(cats, c)
	}
	slices.Sort(cats)
	limits := make([]string, 0, len(cats))
	for _, c := range cats {
		d := s.Operating[c]
		if d <= 0 || d > s.Length {
			l.errorf("schedule.operating.%s: between 0 and the contest length", c)
			return
		}
		limits = append(limits, strings.ToUpper(strings.TrimSpace(c))+":"+strconv.Itoa(d.Minutes()))
	}
	if len(limits) > 0 {
		l.set("OPERATING_TIME_MAX", strings.Join(limits, ";"))
	}
}

// ScheduleStart normalises a schedule start, "sat 00:00" or "10:00", to
// "SAT 00:00" or "10:00".
func ScheduleStart(v string) (string, bool) {
	f := strings.Fields(strings.ToUpper(v))
	day := ""
	if len(f) == 2 {
		day, f = f[0], f[1:]
		if !slices.Contains(weekdays, day) {
			return "", false
		}
	}
	if len(f) != 1 {
		return "", false
	}
	t, err := time.Parse("15:04", f[0])
	if err != nil {
		return "", false
	}
	if day != "" {
		return day + " " + t.Format("15:04"), true
	}
	return t.Format("15:04"), true
}

func (l *lowering) lowerPeriods() {
	p := l.f.Periods
	if p == nil {
		return
	}
	l.set("PERIOD_NUMBER", strconv.Itoa(p.Count))
	l.set("PERIOD_LENGTH", strconv.Itoa(p.Length.Minutes()))
	if p.Length.Minutes() <= 0 {
		l.errorf("periods.length: missing")
	}
	if p.FirstHour != nil {
		l.set("CONTEST_FIRST_HOUR", strconv.Itoa(*p.FirstHour))
	} else {
		l.set("CONTEST_FIRST_HOUR", "-1")
		l.set("PERIOD_ALIGN", "YES")
	}
	l.set("CONTEST_LENGTH", strconv.Itoa(p.Contest.Minutes()))
	l.set("PERIOD_AUTOSWITCH", "YES")
}

func (l *lowering) lowerSent() {
	if l.f.Sent == nil {
		return
	}
	rst, serial := false, false
	for _, s := range l.f.Sent {
		switch s {
		case "rst":
			rst = true
		case "serial":
			serial = true
		default:
			l.errorf("sent: %q is not rst or serial", s)
		}
	}
	l.setBool("FIELD_RST_VISIBLE", rst)
	l.setBool("FIELD_NR_VISIBLE", serial)
}

func (l *lowering) lowerList() {
	seen := map[string]bool{}
	for i, e := range l.f.List {
		where := fmt.Sprintf("list[%d]", i)
		id := strings.ToUpper(e.ID)
		if id == "" {
			l.errorf("%s.id: missing", where)
			continue
		}
		if seen[id] {
			l.errorf("%s.id: %q is listed twice", where, e.ID)
		}
		seen[id] = true
		var aliases []string
		for _, a := range e.Aliases {
			aliases = append(aliases, strings.ToUpper(a))
		}
		var vf *Condition
		if e.ValidFor != nil {
			c, err := l.d.ParseCondition(l.condString(e.ValidFor, where+".valid_for"))
			if err != nil {
				l.errorf("%s.valid_for: %v", where, err)
			}
			vf = &c
		}
		l.d.MultList = append(l.d.MultList, l.d.newEntry(id, aliases, e.Name, e.Group, vf))
	}
}

func (l *lowering) lowerPoints() {
	f := l.f
	for _, kv := range sortedFloats(f.BandFactor) {
		l.set("POINTS_BAND_BONUS", kv[0]+";"+kv[1])
	}
	if len(f.Points) == 0 {
		return // one point per QSO
	}
	l.set("POINTS_TYPE", "CALC")
	computed := false
	for i, r := range f.Points {
		where := fmt.Sprintf("points[%d]", i)
		switch {
		case (r.Points == nil) == (r.Expr == ""):
			l.errorf("%s: give points or expr", where)
		case r.Expr != "":
			computed = true
		}
	}
	if computed {
		// Rules with expressions are computed rules; all rules become
		// computed ones so that the first match wins across the list.
		for i, r := range f.Points {
			where := fmt.Sprintf("points[%d]", i)
			cond := l.condString(r.When, where+".when")
			val := ""
			if r.Points != nil {
				val = formatFloat(*r.Points)
			} else {
				val = l.program(r.Expr, where+".expr")
			}
			l.set("POINTS_CALC_F", cond+";"+val)
		}
		if f.Points[len(f.Points)-1].When != nil {
			l.set("POINTS_CALC_F", "ALL;0") // no rule matched
		}
		return
	}
	for i, r := range f.Points {
		if r.Points == nil {
			continue
		}
		l.set("POINTS_FIELD_BAND_MODE", l.pointsLine(r.When, fmt.Sprintf("points[%d].when", i), formatFloat(*r.Points)))
	}
}

// pointsLine lowers a fixed-points rule to src;dest;band;mode;points[;extra].
// Conditions that do not fit those slots become one program.
func (l *lowering) pointsLine(c *Cond, where, pts string) string {
	if c == nil {
		return "ALL;ALL;ALL;ALL;" + pts
	}
	atoms, band, mode, ok := l.atoms(c, where)
	if ok {
		src, dest, extra := "ALL", "ALL", ""
		var rest []string
		for _, a := range atoms {
			switch {
			case a.scope == Source && src == "ALL":
				src = a.s
			case a.scope == Dest && dest == "ALL":
				dest = a.s
			default:
				rest = append(rest, a.s)
			}
		}
		if len(rest) <= 1 {
			if len(rest) == 1 {
				extra = ";" + rest[0]
			}
			return src + ";" + dest + ";" + band + ";" + mode + ";" + pts + extra
		}
	}
	return "ALL;FX(" + l.program(l.condExpr(c, where), where) + ");ALL;ALL;" + pts
}

// atom is one field test in the key=value condition syntax.
type atom struct {
	scope Scope
	s     string
}

// atoms splits c into single field tests and band/mode patterns, or
// reports false when it needs a program (any, not, expr or patterns that
// do not fit the key syntax).
func (l *lowering) atoms(c *Cond, where string) (atoms []atom, band, mode string, ok bool) {
	band, mode = "ALL", "ALL"
	if len(c.Any) > 0 || c.Not != nil || c.Expr != "" {
		return nil, "", "", false
	}
	for _, sc := range []struct {
		scope Scope
		m     map[string]Match
	}{{Source, c.My}, {Dest, c.Dest}} {
		for _, name := range sortedKeys(sc.m) {
			s, fits := l.atomString(sc.scope, name, sc.m[name], where)
			if !fits {
				return nil, "", "", false
			}
			atoms = append(atoms, atom{sc.scope, s})
		}
	}
	for _, bm := range []struct {
		m   *Match
		out *string
	}{{c.Band, &band}, {c.Mode, &mode}} {
		if bm.m == nil {
			continue
		}
		m := *bm.m
		if m.Negate || m.Same || m.Different {
			return nil, "", "", false
		}
		p := m.Regex
		if p == "" {
			p = exactPattern(m.Values)
		}
		if unsafeInKey(p) {
			return nil, "", "", false
		}
		*bm.out = p
	}
	return atoms, band, mode, true
}

// atomString lowers one field test, or reports false when it needs a program.
func (l *lowering) atomString(scope Scope, name string, m Match, where string) (string, bool) {
	field := l.fieldName(scope, name, where)
	if field == "" {
		return "", true // reported
	}
	other := Dest
	if scope == Dest {
		other = Source
	}
	var s string
	neg := m.Negate
	switch {
	case m.Same || m.Different:
		if m.Different {
			neg = !neg
		}
		otherField := l.fieldName(other, name, where)
		if otherField == "" {
			return "", true
		}
		s = fmt.Sprintf("%s->%s:%s->%s", scope, field, other, otherField)
	case m.Regex != "":
		if _, err := regexp.Compile(m.Regex); err != nil {
			l.errorf("%s: %v", where, err)
			return "", true
		}
		if unsafeInKey(m.Regex) || strings.Contains(m.Regex, "->") {
			return "", false
		}
		s = fmt.Sprintf("%s->%s:%s", scope, field, m.Regex)
	default:
		if len(m.Values) == 0 {
			l.errorf("%s.%s: no values", where, name)
			return "", true
		}
		p := exactPattern(m.Values)
		if unsafeInKey(p) {
			return "", false
		}
		s = fmt.Sprintf("%s->%s:%s", scope, field, p)
	}
	if neg {
		s = "!" + s
	}
	return s, true
}

// fieldName maps my.<name> / dest.<name> to an engine field.
func (l *lowering) fieldName(scope Scope, name, where string) string {
	names := myFieldNames
	prefix := "my"
	if scope == Dest {
		names, prefix = l.dest, "dest"
	}
	if f := names[name]; f != "" {
		return f
	}
	l.errorf("%s: unknown field %s.%s", where, prefix, name)
	return ""
}

func exactPattern(values []string) string {
	q := make([]string, len(values))
	for i, v := range values {
		q[i] = regexp.QuoteMeta(strings.ToUpper(v))
	}
	return "^(?:" + strings.Join(q, "|") + ")$"
}

// condString lowers a condition used on its own (exceptions, list
// validity, kind choices, computed points): a single field test where
// possible, otherwise a program.
func (l *lowering) condString(c *Cond, where string) string {
	if c == nil {
		return "ALL"
	}
	atoms, band, mode, ok := l.atoms(c, where)
	if ok {
		n := len(atoms)
		if band != "ALL" {
			n++
		}
		if mode != "ALL" {
			n++
		}
		switch {
		case n == 0:
			return "ALL"
		case n == 1 && len(atoms) == 1:
			return atoms[0].s
		case n == 1 && band != "ALL":
			return "DEST->BAND:" + band
		case n == 1:
			return "DEST->MODE:" + mode
		}
	}
	return "FX(" + l.program(l.condExpr(c, where), where) + ")"
}

// condExpr writes c in the expression language.
func (l *lowering) condExpr(c *Cond, where string) string {
	if c == nil {
		return "true"
	}
	var parts []string
	for _, sc := range []struct {
		prefix string
		scope  Scope
		m      map[string]Match
	}{{"my", Source, c.My}, {"dest", Dest, c.Dest}} {
		for _, name := range sortedKeys(sc.m) {
			if l.fieldName(sc.scope, name, where) == "" {
				continue
			}
			parts = append(parts, matchExpr(sc.prefix, name, sc.m[name]))
		}
	}
	if c.Band != nil {
		parts = append(parts, matchExpr("dest", "band", *c.Band))
	}
	if c.Mode != nil {
		parts = append(parts, matchExpr("dest", "mode", *c.Mode))
	}
	if len(c.Any) > 0 {
		var alts []string
		for i := range c.Any {
			alts = append(alts, "("+l.condExpr(&c.Any[i], fmt.Sprintf("%s.any[%d]", where, i))+")")
		}
		parts = append(parts, "("+strings.Join(alts, " || ")+")")
	}
	if c.Not != nil {
		parts = append(parts, "!("+l.condExpr(c.Not, where+".not")+")")
	}
	if c.Expr != "" {
		parts = append(parts, "("+c.Expr+")")
	}
	if len(parts) == 0 {
		return "true"
	}
	return strings.Join(parts, " && ")
}

func matchExpr(prefix, name string, m Match) string {
	lhs := prefix + "." + name
	var s string
	switch {
	case m.Same || m.Different:
		other := "my"
		if prefix == "my" {
			other = "dest"
		}
		op := "=="
		if m.Different {
			op = "!="
		}
		s = lhs + " " + op + " " + other + "." + name
	case m.Regex != "":
		s = lhs + " matches " + exprString(m.Regex)
	case len(m.Values) == 1:
		s = lhs + " == " + exprString(strings.ToUpper(m.Values[0]))
	default:
		q := make([]string, len(m.Values))
		for i, v := range m.Values {
			q[i] = exprString(strings.ToUpper(v))
		}
		s = lhs + " in [" + strings.Join(q, ", ") + "]"
	}
	if m.Negate {
		s = "!(" + s + ")"
	}
	return s
}

// program compiles src and returns the name the keys refer to it by.
func (l *lowering) program(src, where string) string {
	p, err := compileProgram(src, l.dest)
	if err != nil {
		l.errorf("%s: %v", where, err)
		return "0"
	}
	name := fmt.Sprintf("program#%d", len(l.d.Programs)+1)
	l.d.Programs[name] = p
	return name
}

// multKinds maps multiplier kinds to the engine's type and source field
// ("" = an exchange field).
var multKinds = map[string][2]string{
	"country":   {"DXCC", "FROM_DXCC"},
	"continent": {"CONT", "FROM_DXCC"},
	"prefix":    {"WPX", "FROM_WPX"},
	"callsign":  {"CALLSIGN", "CALLSIGN"},
	"call_area": {"PFX_AREA", "CALLSIGN"},
	"exchange":  {"FIELD", ""},
	"cq_zone":   {"CQZONE", ""},
	"itu_zone":  {"ITUZONE", ""},
	"list":      {"CUSTOM", ""},
	"expr":      {"FX", ""},
}

// multUses maps multiplier rule replacements to engine actions.
var multUses = map[string]string{
	"none": "NONE", "country": "DXCC", "prefix": "WPX", "call_area": "PFX_AREA", "list": "CUSTOM_MULT_LIST",
}

func (l *lowering) lowerMults() {
	if len(l.f.Multipliers) > 3 {
		l.errorf("multipliers: at most 3")
	}
	for i, m := range l.f.Multipliers {
		if i >= 3 {
			break
		}
		where := fmt.Sprintf("multipliers[%d]", i)
		p := fmt.Sprintf("MULT%d_", i+1)
		kind, ok := multKinds[m.Kind]
		if !ok {
			l.errorf("%s.kind: unknown kind %q", where, m.Kind)
			continue
		}
		field := kind[1]
		switch {
		case m.Field == "call" && (m.Kind == "expr"):
			field = "CALLSIGN"
		case m.Field != "":
			if field != "" {
				l.errorf("%s.field: kind %s takes no field", where, m.Kind)
			}
			field = l.fields[m.Field]
			if field == "" {
				l.errorf("%s.field: no exchange field %q", where, m.Field)
			}
		case field == "":
			if len(l.f.Exchange) == 0 {
				l.errorf("%s.field: kind %s needs an exchange field", where, m.Kind)
			}
			field = "RCVD"
		}
		if m.Name == "" {
			l.errorf("%s.name: missing", where)
		}
		l.set(p+"TYPE", kind[0])
		l.set(p+"FIELD", field)
		l.set(p+"DISPLAY", m.Name)
		per, ok := scopes[cmp.Or(m.Per, "contest")]
		if !ok {
			l.errorf("%s.per: unknown value %q", where, m.Per)
		}
		l.set(p+"COUNT", per)
		if m.Skip != nil {
			l.set(p+"EXCEPTION", l.condString(m.Skip, where+".skip")+";NONE")
		}
		for j, r := range m.Rules {
			rw := fmt.Sprintf("%s.rules[%d]", where, j)
			action := ""
			switch {
			case r.Value != nil && r.Use == "":
				action = "VALUE:" + *r.Value
			case r.Value == nil && multUses[r.Use] != "":
				action = multUses[r.Use]
			default:
				l.errorf("%s: give value or use (none, country, prefix, call_area, list)", rw)
			}
			l.set(p+"EXCEPTION", l.condString(r.When, rw+".when")+";"+action)
		}
		switch {
		case m.Kind == "expr" && m.Expr == "":
			l.errorf("%s.expr: missing", where)
		case m.Kind != "expr" && m.Expr != "":
			l.errorf("%s.expr: only for kind expr", where)
		case m.Expr != "":
			l.set(p+"FX", l.program(m.Expr, where+".expr"))
		}
		for _, kv := range sortedFloats(m.Weight) {
			l.set(p+"MULTIPLIER", strings.ToUpper(kv[0])+";"+kv[1])
		}
		if m.Bonus != 0 {
			l.set(p+"BONUS", formatFloat(m.Bonus))
		}
		for _, kv := range sortedFloats(m.BandFactor) {
			l.set(p+"BAND_BONUS", kv[0]+";"+kv[1])
		}
		if m.CountryIfEmpty {
			l.set(p+"ADD_DXCC", "YES")
		}
		if m.Quiet {
			l.set(p+"NO_ALERT", "YES")
		}
	}
}

func (l *lowering) lowerScore() {
	switch s := strings.TrimSpace(l.f.Score); s {
	case "", "points * mults":
	case "points":
		l.set("MULT_SUM", "NO")
	default:
		l.set("SCORE_TOTAL_FX", l.program(s, "score"))
	}
	by := cmp.Or(l.f.ScoreBy, "band")
	rule, ok := scopes[by]
	if !ok || by == "contest" {
		l.errorf("score_by: unknown value %q", by)
	}
	l.set("SCORE", strings.Replace(rule, "PER_", "BY_", 1))
}

// macro checks the {name} references of a message or template; the text
// stays as written and is expanded when sent (macro.Expand with the
// scoring engine's Vars).
func (l *lowering) macro(s, where string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			b.WriteString(s)
			break
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			l.errorf("%s: unclosed {", where)
			return ""
		}
		name := s[i+1 : i+j]
		b.WriteString(s[:i])
		if macro.IsPlaceholder(name) || l.fields[name] != "" {
			b.WriteString("{" + name + "}")
		} else {
			l.errorf("%s: unknown name {%s}", where, name)
		}
		s = s[i+j+1:]
	}
	return b.String()
}

func (l *lowering) lowerMessages() {
	for _, set := range []struct {
		prefix string
		m      map[string]string
		name   string
	}{{"CW_MESSAGE_", l.f.Messages.Run, "run"}, {"SP_CW_MESSAGE_", l.f.Messages.SP, "sp"}} {
		for _, k := range sortedKeys(set.m) {
			key, ok := messageKeys[k]
			if !ok {
				l.errorf("messages.%s.%s: keys are f1-f7, ins and plus", set.name, k)
				continue
			}
			l.set(set.prefix+key, l.macro(set.m[k], "messages."+set.name+"."+k))
		}
	}
}

func (l *lowering) lowerCabrillo() {
	c := l.f.Cabrillo
	if c.Contest != "" {
		l.set("CABRILLO_CONTEST_NAME", strings.ReplaceAll(c.Contest, "{mode}", "{MODE}"))
	}
	switch c.Location {
	case "":
	case "state", "exchange":
		l.set("CABRILLO_LOCATION_FIELD", strings.ToUpper(c.Location))
	default:
		l.errorf("cabrillo.location: %q is not state or exchange", c.Location)
	}
	if c.Assisted != nil && !*c.Assisted {
		l.set("CABRILLO_ASSISTED_DISABLED", "YES")
	}
	if len(c.QSO) == 0 {
		return
	}
	terms := make([]string, 0, len(c.QSO))
	for i, item := range c.QSO {
		switch t, ok := cabrilloNames[item]; {
		case ok:
			terms = append(terms, t)
		case l.fields[item] != "":
			terms = append(terms, l.fields[item])
		default:
			l.errorf("cabrillo.qso[%d]: unknown item %q", i, item)
		}
	}
	l.set("CABRILLO_LINE", strings.Join(terms, ";"))
}

func (l *lowering) lowerADIF() {
	for _, field := range sortedKeys(l.f.ADIF) {
		if !adifFieldRe.MatchString(field) {
			l.errorf("adif: %q is not an upper case ADIF field name", field)
			continue
		}
		l.set("ADIF_KEYS", field+";"+l.macro(l.f.ADIF[field], "adif."+field))
	}
}

func formatFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

// sortedFloats returns m's key and formatted value pairs in key order.
func sortedFloats(m map[string]float64) [][2]string {
	out := make([][2]string, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, [2]string{k, formatFloat(m[k])})
	}
	return out
}
