package scoring

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/qso"
)

// Rules is a contest definition compiled for evaluation.
type Rules struct {
	Def          *contest.Definition
	Bands        []string
	Modes        []string
	DoubleQSO    string // PER_BAND, PER_BAND_MODE, ...
	DupeMinutes  int    // DOUBLE_QSO_MINUTE_DIFFERENCE
	ModeCheck    bool   // DOUBLE_QSO_MODE_CHECK
	Mults        []*MultRule
	Points       PointsRule
	Score        string // BY_BAND, BY_BAND_MODE, BY_PERIOD...
	ScoreDisplay []string
	ScoreFX      expr.Evaluable
	MultSum      bool
	Fields       map[string]*FieldRule // RCVD, RECINFO, RECINFO2, RECINFO3
	Periods      PeriodRule
	MultList     *MultList
	modeGroups   map[string]string
	dupe         dupeRule // DoubleQSO and its options, parsed
}

// dupeRule is the parsed DOUBLE_QSO rule: what a dupe key is made of.
type dupeRule struct {
	none                  bool // NONE: a repeat is never a dupe (general logs)
	fullCall              bool // SLASH or SLASH_MULTIPLE_QSOS: K1ABC/P is not K1ABC
	period, band, mode    bool
	rcvd, recinfo, perDay bool
	minuteDiff            bool // MINUTE_DIFFERENCE: a dupe only within DupeMinutes
}

// scope is a parsed COUNT rule: the multiplier counting scope.
type scope struct{ period, band, mode bool }

func parseScope(count string) scope {
	return scope{
		period: strings.Contains(count, "PERIOD"),
		band:   strings.Contains(count, "BAND"),
		mode:   strings.Contains(count, "MODE"),
	}
}

// MultRule is one MULTn_* definition.
type MultRule struct {
	N          int
	Type       string // DXCC, WPX, CQZONE, ITUZONE, CUSTOM, FIELD, FX, CALLSIGN, CONT, HQ, PFX_AREA
	Count      string // ALL, PER_BAND, PER_MODE, PER_BAND_MODE, PER_PERIOD...
	Field      string // FROM_DXCC, FROM_WPX, CALLSIGN, RCVD, RECINFO...
	Display    string
	Exceptions []MultException
	FX         expr.Evaluable
	Repeat     map[string]int // MULTn_REPEAT: value -> max count
	BandBonus  map[string]float64
	Weights    map[string]float64 // MULTn_MULTIPLIER
	Bonus      float64            // MULTn_BONUS points per mult
	NoAlert    bool
	AddDXCC    bool // MULTn_ADD_DXCC: DXCC counts as mult when field is empty
	ContList   []string
	scope      scope // Count, parsed
}

// Name is the multiplier's caption: MULTn_DISPLAY, else its type.
func (m *MultRule) Name() string {
	if m.Display != "" {
		return m.Display
	}
	return m.Type
}

// PeriodLabel is how contest period n is written in scope keys, summary
// rows and check window columns: "P1", "P2", ...
func PeriodLabel(n int) string { return "P" + strconv.Itoa(n) }

// MultException is MULTn_EXCEPTION=condition;action.
type MultException struct {
	Cond   contest.Condition
	Action string // NONE, VALUE:x, CUSTOM_MULT_LIST, DXCC, PFX_AREA, WPX ...
}

// PointsRule describes how QSO points are computed.
type PointsRule struct {
	Type      string // CALC, QRB, QRB+CALCF, FROM_TABLE(...), RAEM
	Rules     []PointsLine
	CalcF     []CalcFLine
	BandBonus map[string]float64
	Table     *PointsTable
}

// PointsLine is POINTS_FIELD_BAND_MODE=src;dest;band;mode;points[;extra].
type PointsLine struct {
	Src, Dest contest.Condition
	Band      *contest.Pattern // nil = ALL
	Mode      *contest.Pattern
	Points    float64
	Extra     *contest.Condition
}

// CalcFLine is POINTS_CALC_F=cond;expression[;band][;guard].
type CalcFLine struct {
	Cond  contest.Condition
	Expr  expr.Evaluable
	Band  *contest.Pattern
	Guard expr.Evaluable
}

// FieldRule is the FIELD_<name>_* group for one exchange field.
type FieldRule struct {
	Name         string // RCVD, RECINFO...
	Label        string
	Type         string // NR, CQZONE, ITUZONE, GRID, GRID4, MULT, NAME, CUSTOM, CONT, or DXCC-dependent spec
	TypeSpec     []typeChoice
	Mandatory    bool
	Numeric      bool
	Copy         bool
	MaxLength    int
	MinLength    int
	Visible      bool
	Check        []checkLine // *_RGX_CHECK
	FormatFX     expr.Evaluable
	CheckFX      []conditionalFX
	SlashAllowed bool
}

// checkLine is one *_RGX_CHECK line: the field is valid when any of its
// ;-separated conditions holds.
type checkLine []contest.Condition

func (l checkLine) eval(f contest.Fields, env *expr.Env) bool {
	for _, c := range l {
		if c.Eval(f, env) {
			return true
		}
	}
	return false
}

type typeChoice struct {
	cond contest.Condition
	typ  string
}

type conditionalFX struct {
	cond contest.Condition
	fx   expr.Evaluable
}

// PeriodRule configures contests that are divided into periods.
type PeriodRule struct {
	Number     int // PERIOD_NUMBER; 0 = CALC_FROM_TIME
	LengthMin  int // PERIOD_LENGTH
	FirstHour  int // CONTEST_FIRST_HOUR UTC; -1 = starts with the first QSO
	ContestMin int // CONTEST_LENGTH in minutes
	Auto       bool
	// Align starts a contest without a fixed first hour at the period
	// boundary before its first QSO rather than the full hour
	// (PERIOD_ALIGN, set by OpenLog definitions).
	Align bool
}

// Compile builds Rules from a definition. Problems that make a rule
// unusable are returned as an error; the definition otherwise loads.
func Compile(d *contest.Definition) (*Rules, error) {
	r := &Rules{
		Def:          d,
		Bands:        d.Bands(),
		Modes:        d.Modes(),
		DoubleQSO:    strings.ToUpper(d.GetDefault("DOUBLE_QSO", "PER_BAND")),
		DupeMinutes:  d.Int("DOUBLE_QSO_MINUTE_DIFFERENCE", 0),
		ModeCheck:    d.Bool("DOUBLE_QSO_MODE_CHECK", false),
		Score:        strings.ToUpper(d.GetDefault("SCORE", "BY_BAND")),
		ScoreDisplay: d.List("SCORE_DISPLAY"),
		MultSum:      d.Bool("MULT_SUM", true),
		Fields:       map[string]*FieldRule{},
		MultList:     newMultList(d.MultList),
		Periods: PeriodRule{
			Number: d.Int("PERIOD_NUMBER", 0), LengthMin: d.Int("PERIOD_LENGTH", 0),
			FirstHour: d.Int("CONTEST_FIRST_HOUR", 0), ContestMin: d.Int("CONTEST_LENGTH", 0),
			Auto: d.Bool("PERIOD_AUTOSWITCH", false), Align: d.Bool("PERIOD_ALIGN", false),
		},
	}
	r.modeGroups = parseModeGroups(d.All("MODE_GROUP"))
	rule := r.DoubleQSO
	r.dupe = dupeRule{
		none:       rule == "NONE",
		fullCall:   strings.Contains(rule, "SLASH") || d.Bool("SLASH_MULTIPLE_QSOS", false),
		period:     strings.Contains(rule, "PERIOD"),
		band:       strings.Contains(rule, "BAND"),
		mode:       strings.Contains(rule, "MODE") || r.ModeCheck,
		rcvd:       strings.Contains(rule, "RCVD"),
		recinfo:    strings.Contains(rule, "RECINFO"),
		perDay:     strings.HasSuffix(rule, "_DAY"),
		minuteDiff: strings.Contains(rule, "MINUTE_DIFFERENCE"),
	}
	var errs []string
	add := func(err error) {
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	if fx := d.Get("SCORE_TOTAL_FX"); fx != "" {
		e, err := d.CompileExpr(fx)
		add(err)
		r.ScoreFX = e
	}
	for n := 1; n <= 3; n++ {
		m, err := compileMult(d, n)
		add(err)
		if m != nil {
			r.Mults = append(r.Mults, m)
		}
	}
	add(r.compilePoints(d))
	for _, name := range qso.ExchangeFields {
		f, err := compileField(d, name)
		add(err)
		if f != nil {
			r.Fields[name] = f
		}
	}
	if len(errs) > 0 {
		return r, fmt.Errorf("%s: %s", d.ID, strings.Join(errs, "; "))
	}
	return r, nil
}

func compileMult(d *contest.Definition, n int) (*MultRule, error) {
	p := fmt.Sprintf("MULT%d_", n)
	typ := strings.ToUpper(d.Get(p + "TYPE"))
	if typ == "" {
		return nil, nil
	}
	m := &MultRule{
		N: n, Type: typ,
		Count:     strings.ToUpper(d.GetDefault(p+"COUNT", "ALL")),
		Field:     strings.ToUpper(d.Get(p + "FIELD")),
		Display:   d.Get(p + "DISPLAY"),
		NoAlert:   d.Bool(p+"NO_ALERT", false),
		AddDXCC:   d.Bool(p+"ADD_DXCC", false),
		ContList:  d.List(p + "CONT_LIST"),
		Repeat:    map[string]int{},
		BandBonus: map[string]float64{},
		Weights:   map[string]float64{},
	}
	if m.Field == "" {
		switch typ {
		case "DXCC", "CONT":
			m.Field = "FROM_DXCC"
		case "WPX":
			m.Field = "FROM_WPX"
		case "CALLSIGN":
			m.Field = "CALLSIGN"
		default:
			m.Field = "RCVD"
		}
	}
	var errs []string
	for _, ex := range d.All(p + "EXCEPTION") {
		cond, action, _ := cutLast(ex, ";")
		c, err := d.ParseCondition(cond)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.Exceptions = append(m.Exceptions, MultException{Cond: c, Action: strings.TrimSpace(action)})
	}
	if fx := d.Get(p + "FX"); fx != "" {
		e, err := d.CompileExpr(fx)
		if err != nil {
			errs = append(errs, err.Error())
		}
		m.FX = e
	}
	for _, item := range d.List(p + "REPEAT") {
		if i := strings.IndexByte(item, '['); i > 0 && strings.HasSuffix(item, "]") {
			cnt, _ := strconv.Atoi(item[i+1 : len(item)-1])
			m.Repeat[strings.ToUpper(item[:i])] = cnt
		}
	}
	for _, v := range d.All(p + "BAND_BONUS") {
		if b, f, ok := strings.Cut(v, ";"); ok {
			m.BandBonus[b], _ = strconv.ParseFloat(f, 64)
		}
	}
	for _, v := range d.All(p + "MULTIPLIER") {
		if id, f, ok := strings.Cut(v, ";"); ok {
			m.Weights[strings.ToUpper(id)], _ = strconv.ParseFloat(f, 64)
		}
	}
	m.Bonus, _ = strconv.ParseFloat(d.Get(p+"BONUS"), 64)
	m.scope = parseScope(m.Count)
	if len(errs) > 0 {
		return m, fmt.Errorf("%s: %s", p, strings.Join(errs, ", "))
	}
	return m, nil
}

// cutLast splits at the last separator; conditions may contain ';' in regexes
// only rarely, but actions never do.
func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func compilePattern(s string) (*contest.Pattern, error) {
	if s == "" || strings.EqualFold(s, "ALL") {
		return nil, nil
	}
	return contest.CompilePattern(s)
}

func (r *Rules) compilePoints(d *contest.Definition) error {
	pr := &r.Points
	pr.Type = strings.ToUpper(d.GetDefault("POINTS_TYPE", "CALC"))
	pr.BandBonus = map[string]float64{}
	var errs []string
	for _, line := range d.All("POINTS_FIELD_BAND_MODE") {
		f := strings.Split(strings.TrimSuffix(line, ";"), ";")
		if len(f) < 5 {
			errs = append(errs, "invalid POINTS_FIELD_BAND_MODE parameter count: "+line)
			continue
		}
		var pl PointsLine
		var err error
		if pl.Src, err = d.ParseCondition(f[0]); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if pl.Dest, err = d.ParseCondition(f[1]); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if pl.Band, err = compilePattern(f[2]); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if pl.Mode, err = compilePattern(f[3]); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		pl.Points, _ = strconv.ParseFloat(f[4], 64)
		if len(f) > 5 && f[5] != "" {
			c, err := d.ParseCondition(f[5])
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			pl.Extra = &c
		}
		pr.Rules = append(pr.Rules, pl)
	}
	for _, line := range d.All("POINTS_CALC_F") {
		f := strings.Split(line, ";")
		if len(f) < 2 {
			errs = append(errs, "invalid POINTS_CALC_F: "+line)
			continue
		}
		c, err := d.ParseCondition(f[0])
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		e, err := d.CompileExpr(f[1])
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		cl := CalcFLine{Cond: c, Expr: e}
		if len(f) > 2 {
			cl.Band, _ = compilePattern(f[2])
		}
		if len(f) > 3 && f[3] != "" {
			if g, err := d.CompileExpr(f[3]); err == nil {
				cl.Guard = g
			}
		}
		pr.CalcF = append(pr.CalcF, cl)
	}
	for _, v := range d.All("POINTS_BAND_BONUS") {
		if b, f, ok := strings.Cut(v, ";"); ok {
			pr.BandBonus[b], _ = strconv.ParseFloat(f, 64)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("points: %s", strings.Join(errs, ", "))
	}
	return nil
}

func compileField(d *contest.Definition, name string) (*FieldRule, error) {
	p := "FIELD_" + name + "_"
	if !d.Has(p+"TYPE") && !d.Has(p+"NAME") {
		return nil, nil
	}
	f := &FieldRule{
		Name:         name,
		Label:        d.GetDefault(p+"NAME", name),
		Type:         strings.ToUpper(d.Get(p + "TYPE")),
		Mandatory:    d.Bool(p+"MANDATORY", false),
		Numeric:      d.Bool(p+"NUMERIC", false),
		Copy:         d.Bool(p+"COPY", false),
		MaxLength:    d.Int(p+"MAX_LENGTH", 0),
		MinLength:    d.Int(p+"MIN_LENGTH", 0),
		Visible:      d.Bool(p+"VISIBLE", true),
		SlashAllowed: d.Bool(p+"SLASH_ALLOWED", false),
	}
	var errs []string
	if strings.ContainsAny(f.Type, ":=") {
		// e.g. DXCC:^(K|VE)$=MULT;!DXCC:^(K|VE)$=NR
		for _, choice := range strings.Split(f.Type, ";") {
			cond, typ, ok := cutLast(choice, "=")
			if !ok {
				continue
			}
			c, err := d.ParseCondition(cond)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			f.TypeSpec = append(f.TypeSpec, typeChoice{cond: c, typ: typ})
		}
	}
	for _, chk := range d.All(p + "RGX_CHECK") {
		var line checkLine
		for _, part := range strings.Split(chk, ";") {
			c, err := parseCheck(d, part, name)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			line = append(line, c)
		}
		if len(line) > 0 {
			f.Check = append(f.Check, line)
		}
	}
	if fx := d.Get(p + "FORMAT_FX"); fx != "" {
		e, err := d.CompileExpr(fx)
		if err != nil {
			errs = append(errs, err.Error())
		}
		f.FormatFX = e
	}
	for _, fx := range d.All(p + "CHECK_FORMAT_FX") {
		cond, val, err := d.ParseConditionalValue(fx)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		e, err := d.CompileExpr(val)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		f.CheckFX = append(f.CheckFX, conditionalFX{cond: cond, fx: e})
	}
	if len(errs) > 0 {
		return f, fmt.Errorf("%s: %s", name, strings.Join(errs, ", "))
	}
	return f, nil
}

// TypeFor returns the effective field type for a QSO (resolving DXCC-dependent types).
func (f *FieldRule) TypeFor(fields contest.Fields, env *expr.Env) string {
	for _, tc := range f.TypeSpec {
		if tc.cond.Eval(fields, env) {
			return strings.ToUpper(tc.typ)
		}
	}
	if len(f.TypeSpec) > 0 {
		return ""
	}
	return f.Type
}

func parseModeGroups(lines []string) map[string]string {
	g := map[string]string{}
	for _, l := range lines {
		// MODE_GROUP=PH;SSB;AM;FM style: first element is the group
		parts := contest.SplitList(l)
		if len(parts) < 2 {
			continue
		}
		for _, m := range parts[1:] {
			g[strings.ToUpper(m)] = strings.ToUpper(parts[0])
		}
	}
	return g
}

// parseCheck parses one part of a *_RGX_CHECK line. CUSTOM_MULT_LIST as
// the pattern stands for the contest's multiplier list (IDs and aliases);
// a bare regex applies to the field itself.
func parseCheck(d *contest.Definition, s, field string) (contest.Condition, error) {
	if head, pat, ok := strings.Cut(s, ":"); ok && strings.TrimSpace(pat) == "CUSTOM_MULT_LIST" {
		var alts []string
		for _, e := range d.MultList {
			alts = append(alts, regexp.QuoteMeta(e.ID))
			for _, a := range e.Aliases {
				alts = append(alts, regexp.QuoteMeta(a))
			}
		}
		s = head + ":^(" + strings.Join(alts, "|") + ")$"
	}
	c, err := d.ParseCondition(s)
	if err != nil {
		c, err = d.ParseCondition("DEST->" + field + ":" + s)
	}
	return c, err
}
