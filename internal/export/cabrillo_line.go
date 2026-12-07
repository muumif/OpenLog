package export

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// cabTerm is one element of a CABRILLO_LINE definition:
//
//	NAME              field value
//	NAME*             value glued to the next element (no space)
//	(NAME)            optional; omitted when empty
//	'TEXT             literal text
//	NAME{F=L,10,}     left aligned in 10 columns padded with spaces
//	NAME{F=R,3,0,4}   right aligned to 3 with '0', then the column is 4 wide
//	NAME{FX=expr}     value transformed by an expression ($FIELDVALUE)
//	*RGX:COND>>A/B    A when COND holds, otherwise B
//	*SP>A/B           A when the own DXCC is SP, otherwise B
type cabTerm struct {
	name     string
	literal  bool
	optional bool
	glue     bool
	format   *cabFormat
	fx       *expr.Expr
	cond     *contest.Condition
	then     *cabTerm
	other    *cabTerm
}

type cabFormat struct {
	right  bool
	width  int
	pad    byte
	column int
}

var shortCondRe = regexp.MustCompile(`^\*([A-Z0-9]{1,3}(?:/[a-z])?)>(.+)$`)

func parseCabLine(spec string) []*cabTerm {
	var out []*cabTerm
	for _, part := range splitTopLevel(spec, ';') {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, parseCabTerm(part))
		}
	}
	return out
}

// splitTopLevel splits on sep outside {...}.
func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func parseCabTerm(s string) *cabTerm {
	if rest, ok := strings.CutPrefix(s, "*RGX:"); ok {
		cond, alts, _ := strings.Cut(rest, ">>")
		c, err := contest.ParseCondition(cond)
		if err == nil {
			a, b := splitAlternatives(alts)
			return &cabTerm{cond: &c, then: parseCabTerm(a), other: parseCabTerm(b)}
		}
	}
	if m := shortCondRe.FindStringSubmatch(s); m != nil {
		c := contest.MustCondition("SOURCE->DXCC:^" + regexp.QuoteMeta(m[1]) + "$")
		a, b := splitAlternatives(m[2])
		return &cabTerm{cond: &c, then: parseCabTerm(a), other: parseCabTerm(b)}
	}
	t := &cabTerm{}
	if i := strings.IndexByte(s, '{'); i >= 0 {
		spec := strings.TrimSuffix(s[i+1:], "}")
		s = s[:i]
		if fx, ok := strings.CutPrefix(spec, "FX="); ok {
			t.fx, _ = expr.Compile(fx)
		} else if f, ok := strings.CutPrefix(spec, "F="); ok {
			t.format = parseCabFormat(f)
		}
	}
	if strings.HasSuffix(s, "*") {
		t.glue = true
		s = strings.TrimSuffix(s, "*")
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		t.optional = true
		s = s[1 : len(s)-1]
	}
	if strings.HasPrefix(s, "'") {
		t.literal = true
		s = strings.TrimSuffix(s[1:], "'")
	}
	t.name = s
	return t
}

// splitAlternatives splits "A/B" at the last '/' that is not inside {...}
// and not part of a nested *RGX term's alternatives.
func splitAlternatives(s string) (string, string) {
	parts := splitTopLevel(s, '/')
	if len(parts) == 1 {
		return parts[0], "NOTHING"
	}
	// A nested conditional on the left consumes its own two alternatives.
	if strings.HasPrefix(parts[0], "*RGX:") && len(parts) > 2 {
		return strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1]
	}
	return parts[0], strings.Join(parts[1:], "/")
}

func parseCabFormat(f string) *cabFormat {
	p := strings.Split(f, ",")
	cf := &cabFormat{pad: ' '}
	if len(p) > 0 {
		cf.right = strings.EqualFold(p[0], "R")
	}
	if len(p) > 1 {
		cf.width, _ = strconv.Atoi(p[1])
	}
	if len(p) > 2 && p[2] != "" {
		cf.pad = p[2][0]
	}
	if len(p) > 3 {
		cf.column, _ = strconv.Atoi(p[3])
	}
	return cf
}

func (f *cabFormat) apply(v string) string {
	if n := len(v); n < f.width {
		fill := strings.Repeat(string(f.pad), f.width-n)
		if f.right {
			v = fill + v
		} else {
			v += fill
		}
	}
	if f.column > len(v) {
		v += strings.Repeat(" ", f.column-len(v))
	}
	return v
}

// cabValues resolves Cabrillo field names for one QSO.
type cabValues struct {
	ctx  *Context
	q    *qso.QSO
	prev *qso.QSO // previous QSO with the same call (PREV_RCVD)
}

func (cv cabValues) get(name string) string {
	q, st, e := cv.q, cv.ctx.Engine.Station(), cv.ctx.Engine
	vars := e.Vars(q)
	switch strings.ToUpper(name) {
	case "FREQ":
		return CabrilloFreq(q)
	case "MODE":
		return CabrilloMode(q.Mode)
	case "DATE":
		return q.Time.UTC().Format("2006-01-02")
	case "TIME":
		return q.Time.UTC().Format("1504")
	case "MYCALL":
		return strings.ToUpper(st.Call)
	case "CALL":
		return strings.ToUpper(q.Call)
	case "SENT":
		v, _ := vars("rst")
		return v
	case "RCVD1":
		v, _ := vars("rst_rcvd")
		return v
	case "RCVD", "RCVD2":
		return strings.ToUpper(q.Rcvd)
	case "RECINFO":
		return strings.ToUpper(q.RecInfo)
	case "RECINFO2":
		return strings.ToUpper(q.RecInfo2)
	case "RECINFO3":
		return strings.ToUpper(q.RecInfo3)
	case "NR":
		return strconv.Itoa(q.Nr)
	case "STN":
		if q.Stn == "" {
			return ""
		}
		return transmitterID(q.Stn)
	case "SLASH":
		return "/"
	case "NOTHING", "DUMMY":
		return ""
	case "PTS":
		return strconv.FormatFloat(q.Calc.Points, 'f', -1, 64)
	case "PERIOD":
		return strconv.Itoa(q.Period)
	case "MYCQZONE":
		v, _ := vars("cq_zone")
		return v
	case "MYITUZONE":
		v, _ := vars("itu_zone")
		return v
	case "PREV_RCVD":
		if cv.prev != nil {
			return strings.ToUpper(cv.prev.Rcvd)
		}
		return ""
	case "PREV_RECINFO":
		if cv.prev != nil {
			return strings.ToUpper(cv.prev.RecInfo)
		}
		return ""
	}
	if v, ok := vars(cabPlaceholders[name]); ok {
		return v
	}
	return ""
}

// cabPlaceholders maps the other QSO line items to the placeholders
// (macro.Placeholders) that give their values.
var cabPlaceholders = map[string]string{
	"MYCALL": "mycall", "EXCHANGE": "exchange", "STATE": "state", "GRID": "grid", "GRID4": "grid4",
	"OPNAME": "name", "POWER": "power", "CLASS": "class", "EXCHORSERIAL": "exchange_or_serial",
	"EXCHORITUZONE": "exchange_or_itu_zone",
	"SERIAL":        "serial", "OPERATOR": "operator", "BAND": "band",
}

func (cv cabValues) render(terms []*cabTerm) string {
	var b strings.Builder
	glue := true // no leading space
	for _, t := range terms {
		v, keep, g := cv.term(t)
		if !keep {
			continue
		}
		if !glue {
			b.WriteByte(' ')
		}
		b.WriteString(v)
		glue = g
	}
	return b.String()
}

func (cv cabValues) term(t *cabTerm) (value string, keep bool, glue bool) {
	if t.cond != nil {
		if cv.ctx.Engine.EvalCondition(*t.cond, cv.q) {
			return cv.term(t.then)
		}
		return cv.term(t.other)
	}
	v := t.name
	if !t.literal {
		v = cv.get(t.name)
	}
	if t.fx != nil {
		env := &expr.Env{Vars: map[string]expr.Value{"$FIELDVALUE": v}, Funcs: cv.ctx.Engine.Env().Funcs}
		if r, err := t.fx.EvalString(env); err == nil {
			v = r
		}
	}
	if t.optional && v == "" {
		return "", false, false
	}
	if t.format != nil {
		v = t.format.apply(v)
	}
	return v, true, t.glue
}

func transmitterID(stn string) string {
	s := strings.TrimLeft(strings.ToUpper(stn), "STNRUMLA")
	if s == "" {
		return "0"
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return strconv.Itoa(n - 1)
	}
	return s
}

// CabrilloFreq returns the kHz frequency for HF or the band token for VHF+.
func CabrilloFreq(q *qso.QSO) string {
	b, ok := band.ByName(q.Band)
	if ok && !b.IsHF() {
		return b.Cabrillo
	}
	if q.FreqKHz > 0 {
		return strconv.Itoa(int(q.FreqKHz))
	}
	if ok {
		return strconv.Itoa(int(b.LowerKHz))
	}
	return "0"
}

// CabrilloMode maps a mode to CW, PH, FM, RY or DG.
func CabrilloMode(mode string) string {
	switch strings.ToUpper(mode) {
	case "FM":
		return "FM"
	}
	return scoring.ModeGroup(mode)
}
