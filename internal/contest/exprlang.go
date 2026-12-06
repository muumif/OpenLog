package contest

import (
	"fmt"
	"sort"
	"strings"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"

	"github.com/muumif/openlog/internal/contest/expr"
)

// myFieldNames maps the own-station field names of OpenLog definitions
// (my.<name> in conditions and expressions) to the engine's field names.
var myFieldNames = map[string]string{
	"call": "CALL", "country": "DXCC", "continent": "CONT", "cq_zone": "CQZONE",
	"itu_zone": "ITUZONE", "prefix": "WPX", "call_area": "PFX_AREA",
	"exchange": "EXCHANGE", "state": "STATE", "grid": "GRID", "class": "CLASS",
	"category": "CATEGORY", "overlay": "OVERLAY", "power": "POWER", "mode": "MODE",
	"station": "STATION", "name": "OPNAME",
}

// destFieldNames maps the worked-station field names (dest.<name>) to the
// engine's field names; a definition adds its exchange field ids.
var destFieldNames = map[string]string{
	"call": "CALL", "country": "DXCC", "continent": "CONT", "cq_zone": "CQZONE",
	"itu_zone": "ITUZONE", "prefix": "WPX", "call_area": "PFX_AREA",
	"mode": "MODE", "band": "BAND", "hour": "TIME_HOUR", "serial": "NR",
	"station": "STN", "operator": "OPERATOR", "period": "PERIOD",
}

// exprVars maps expression variables to the engine's variables. Which ones
// are set depends on where the expression is used (see docs/CONTEST-FORMAT.md).
var exprVars = map[string]string{
	"value": "VALUE", "qrb_km": "QRB", "field_value": "$FIELDVALUE",
	"points": "$FIELDVALUE.Points", "qsos": "$FIELDVALUE.QSO", "mults": "$FIELDVALUE.Mult",
	"mult1": "$FIELDVALUE.Mult1", "mult2": "$FIELDVALUE.Mult2", "mult3": "$FIELDVALUE.Mult3",
}

// numericVars are the exprVars that hold numbers.
var numericVars = map[string]bool{
	"value": true, "qrb_km": true, "points": true, "qsos": true, "mults": true,
	"mult1": true, "mult2": true, "mult3": true,
}

// exprHelpers maps helper function names to the engine's helper functions.
var exprHelpers = map[string]string{
	"last_letter":   "Helpers.GetLastLetter",
	"number_letter": "Helpers.GetNumberLetter",
	"pad2":          "Helpers.PadNumber2",
	"pad3":          "Helpers.PadNumber3",
	"canada13":      "Helpers.Canada13",
	"county_line":   "Helpers.ExtendCountyLine",
	"brazil_uf":     "Helpers.GetBrazilUF",
	"oblast":        "Helpers.GetOblast",
	"ve_area":       "Helpers.GetPrefixAreaVEGeo",
	"sarl_area":     "Helpers.GetSARLArea",
}

// program is an expression of an OpenLog definition, in the expr language
// (https://expr-lang.org), evaluated against the QSO and station fields.
type program struct {
	src  string
	prog *vm.Program
	dest map[string]string // dest.<name> -> engine field
	uses *names            // what the program refers to
}

// names are the environment names a program refers to, so that running
// it fills only those. all is set when that cannot be told (e.g. dest[x]).
type names struct {
	all                bool
	my, dest, vars, fn map[string]bool
}

// has reports whether name in set (my, dest, vars or fn) is used.
func (n *names) has(set map[string]bool, name string) bool { return n.all || set[name] }

// usedNames walks a compiled program's syntax tree for the names it uses.
func usedNames(node ast.Node) *names {
	n := &names{my: map[string]bool{}, dest: map[string]bool{}, vars: map[string]bool{}, fn: map[string]bool{}}
	v := &nameVisitor{n: n, roots: map[string]int{}}
	ast.Walk(&node, v)
	// my or dest used other than as my.<field> / dest.<field>.
	if v.roots["my"] > v.members["my"] || v.roots["dest"] > v.members["dest"] {
		n.all = true
	}
	return n
}

type nameVisitor struct {
	n       *names
	roots   map[string]int // identifier my / dest occurrences
	members map[string]int // my.<field> / dest.<field> accesses
}

func (v *nameVisitor) Visit(node *ast.Node) {
	switch x := (*node).(type) {
	case *ast.IdentifierNode:
		switch name := x.Value; {
		case name == "my" || name == "dest":
			v.roots[name]++
		case name == "$env":
			v.n.all = true
		default:
			v.n.vars[name] = true
			v.n.fn[name] = true
		}
	case *ast.MemberNode:
		root, ok := x.Node.(*ast.IdentifierNode)
		if !ok || root.Value != "my" && root.Value != "dest" {
			return
		}
		prop, ok := x.Property.(*ast.StringNode)
		if !ok {
			v.n.all = true
			return
		}
		if v.members == nil {
			v.members = map[string]int{}
		}
		v.members[root.Value]++
		if root.Value == "my" {
			v.n.my[prop.Value] = true
		} else {
			v.n.dest[prop.Value] = true
		}
	}
}

// compileProgram compiles src. dest maps the dest.<name> fields,
// including the definition's exchange field ids.
func compileProgram(src string, dest map[string]string) (*program, error) {
	p, err := exprlang.Compile(src, exprlang.Env(exprSchema(nil, dest, nil)))
	if err != nil {
		return nil, fmt.Errorf("expression %q: %w", src, err)
	}
	return &program{src: src, prog: p, dest: dest, uses: usedNames(p.Node())}, nil
}

// exprSchema builds the expression environment. With env nil it is the
// compile-time schema: every name present, with zero values. With uses
// set only the names a program refers to are filled in.
func exprSchema(env *expr.Env, dest map[string]string, uses *names) map[string]any {
	if uses == nil {
		uses = &names{all: true}
	}
	field := func(scope, name string) string { return "" }
	if env != nil && env.Field != nil {
		field = env.Field
	}
	fields := func(scope string, fieldNames map[string]string, used map[string]bool) map[string]string {
		m := make(map[string]string, len(fieldNames))
		for k, v := range fieldNames {
			if uses.has(used, k) {
				m[k] = field(scope, v)
			}
		}
		return m
	}
	out := map[string]any{}
	if uses.all || len(uses.my) > 0 {
		out["my"] = fields(string(Source), myFieldNames, uses.my)
	}
	if uses.all || len(uses.dest) > 0 {
		out["dest"] = fields(string(Dest), dest, uses.dest)
	}
	for name, v := range exprVars {
		if !uses.has(uses.vars, name) {
			continue
		}
		val, ok := expr.Value(nil), false
		if env != nil {
			val, ok = env.Vars[v]
			if !ok && env.Resolve != nil {
				val, ok = env.Resolve(v)
			}
		}
		switch {
		case numericVars[name]:
			out[name] = expr.ToNumber(val)
		default:
			out[name] = expr.ToString(val)
		}
	}
	for name, helper := range exprHelpers {
		if !uses.has(uses.fn, name) {
			continue
		}
		var fn expr.Func
		if env != nil {
			fn = env.Funcs[helper]
		}
		out[name] = func(args ...any) any {
			if fn == nil {
				return ""
			}
			in := make([]expr.Value, len(args))
			for i, a := range args {
				in[i] = toValue(a)
			}
			v, err := fn(in)
			if err != nil {
				return ""
			}
			return v
		}
	}
	return out
}

// toValue converts an expr-lang result to the engine's value types.
func toValue(v any) expr.Value {
	switch x := v.(type) {
	case nil, string, bool, float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float32:
		return float64(x)
	}
	return fmt.Sprint(v)
}

// Eval runs the program.
func (p *program) Eval(env *expr.Env) (expr.Value, error) {
	v, err := vm.Run(p.prog, exprSchema(env, p.dest, p.uses))
	if err != nil {
		return nil, err
	}
	return toValue(v), nil
}

// EvalString runs the program and converts the result to a string.
func (p *program) EvalString(env *expr.Env) (string, error) {
	v, err := p.Eval(env)
	return expr.ToString(v), err
}

// EvalNumber runs the program and converts the result to a number.
func (p *program) EvalNumber(env *expr.Env) (float64, error) {
	v, err := p.Eval(env)
	return expr.ToNumber(v), err
}

// EvalBool runs the program and converts the result to a boolean.
func (p *program) EvalBool(env *expr.Env) (bool, error) {
	v, err := p.Eval(env)
	return expr.ToBool(v), err
}

// String returns the source text.
func (p *program) String() string { return p.src }

// ExprNames lists the names available to expressions of OpenLog
// definitions, for documentation and error messages.
func ExprNames() (vars, helpers []string) {
	for k := range exprVars {
		vars = append(vars, k)
	}
	for k := range exprHelpers {
		helpers = append(helpers, k)
	}
	sort.Strings(vars)
	sort.Strings(helpers)
	return vars, helpers
}

// exprString quotes s as an expr-lang string literal.
func exprString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
