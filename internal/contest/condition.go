package contest

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/muumif/openlog/internal/contest/expr"
)

// Scope selects which station a predicate inspects.
type Scope string

const (
	Source Scope = "SOURCE" // own station, from the log configuration
	Dest   Scope = "DEST"   // the worked station / QSO
	Config Scope = "CONFIG" // contest configuration values (EXCHANGE, CATEGORY, ...)
)

// Fields provides field values for predicate evaluation.
type Fields interface {
	// Field returns the value of e.g. (Dest, "DXCC") or (Config, "EXCHANGE").
	Field(scope Scope, name string) string
}

// Condition is one predicate from a contest file, such as
//
//	ALL
//	DEST->CONT:^NA$
//	!DEST->CONT:SOURCE->CONT        (field comparison)
//	FX(Helpers.GetLastLetter("CONFIG->CALL").Equals(...))
//	DXCC:^(K|VE)$                   (shorthand for DEST->DXCC)
type Condition struct {
	Src     string
	All     bool
	Negate  bool
	Scope   Scope
	Field   string
	Pattern *Pattern
	// Compare is set when the pattern is another field reference.
	CompareScope Scope
	CompareField string
	FX           expr.Evaluable
	// subst is set for FX expressions that pass "SCOPE->FIELD" strings
	// to helpers (see substitutingEnv); OpenLog programs read fields
	// directly.
	subst bool
}

var fieldRefRe = regexp.MustCompile(`^(SOURCE|DEST|CONFIG)->([A-Z0-9_]+)$`)

// ParseCondition parses a predicate.
func ParseCondition(s string) (Condition, error) { return parseCondition(s, compileExpr) }

// ParseCondition parses a predicate of this definition: FX(name) may name
// one of its compiled Programs.
func (d *Definition) ParseCondition(s string) (Condition, error) {
	return parseCondition(s, d.CompileExpr)
}

func compileExpr(src string) (expr.Evaluable, error) {
	e, err := expr.Compile(src)
	if err != nil {
		return nil, err
	}
	return e, nil
}

func parseCondition(s string, compile func(string) (expr.Evaluable, error)) (Condition, error) {
	c := Condition{Src: s}
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "ALL") {
		c.All = true
		return c, nil
	}
	if strings.HasPrefix(s, "!") {
		c.Negate = true
		s = s[1:]
	}
	if strings.HasPrefix(s, "FX(") && strings.HasSuffix(s, ")") {
		e, err := compile(s[3 : len(s)-1])
		if err != nil {
			return c, err
		}
		c.FX = e
		_, isProgram := e.(*program)
		c.subst = !isProgram && strings.Contains(s, "->")
		return c, nil
	}
	head, pat, ok := strings.Cut(s, ":")
	if !ok {
		return c, fmt.Errorf("malformed condition %q", c.Src)
	}
	if scope, field, ok := strings.Cut(head, "->"); ok {
		c.Scope, c.Field = Scope(strings.ToUpper(scope)), strings.ToUpper(field)
	} else {
		c.Scope, c.Field = Dest, strings.ToUpper(head)
	}
	switch c.Scope {
	case Source, Dest, Config:
	default:
		return c, fmt.Errorf("unknown scope %q in %q", c.Scope, c.Src)
	}
	if m := fieldRefRe.FindStringSubmatch(pat); m != nil {
		c.CompareScope, c.CompareField = Scope(m[1]), m[2]
		return c, nil
	}
	re, err := CompilePattern(pat)
	if err != nil {
		return c, fmt.Errorf("invalid regular expression %q: %w", pat, err)
	}
	c.Pattern = re
	return c, nil
}

// MustCondition parses a predicate or panics.
func MustCondition(s string) Condition {
	c, err := ParseCondition(s)
	if err != nil {
		panic(err)
	}
	return c
}

// Eval evaluates the condition. The FX form is given an environment in
// which quoted "SCOPE->FIELD" strings are replaced by their values.
func (c Condition) Eval(f Fields, env *expr.Env) bool {
	if c.All {
		return true
	}
	var res bool
	switch {
	case c.FX != nil:
		fenv := &expr.Env{}
		if c.subst {
			fenv = substitutingEnv(f, env)
		} else if env != nil {
			*fenv = *env // shares Vars and Funcs, which evaluation does not change
		}
		fenv.Field = func(scope, name string) string { return f.Field(Scope(scope), name) }
		v, err := c.FX.Eval(fenv)
		res = err == nil && expr.ToBool(v)
	case c.CompareField != "":
		res = f.Field(c.Scope, c.Field) == f.Field(c.CompareScope, c.CompareField)
	default:
		res = c.Pattern.MatchString(f.Field(c.Scope, c.Field))
	}
	return res != c.Negate
}

// substitutingEnv exposes SCOPE->FIELD strings to FX expressions: a call
// such as Helpers.GetLastLetter("DEST->CALL") receives the field value.
func substitutingEnv(f Fields, env *expr.Env) *expr.Env {
	out := &expr.Env{Vars: map[string]expr.Value{}, Funcs: map[string]expr.Func{}}
	if env != nil {
		for k, v := range env.Vars {
			out.Vars[k] = v
		}
		for k, fn := range env.Funcs {
			out.Funcs[k] = fn
		}
	}
	for name, fn := range out.Funcs {
		fn := fn
		out.Funcs[name] = func(args []expr.Value) (expr.Value, error) {
			for i, a := range args {
				if s, ok := a.(string); ok {
					if m := fieldRefRe.FindStringSubmatch(s); m != nil {
						args[i] = f.Field(Scope(m[1]), m[2])
					}
				}
			}
			return fn(args)
		}
	}
	return out
}

// ParseConditionalValue splits "COND>>value" (used by *_CHECK_FORMAT_FX and
// *RGX:...>> forms). Without ">>" the whole string is the value and the
// condition is ALL.
func ParseConditionalValue(s string) (Condition, string, error) {
	return parseConditionalValue(s, compileExpr)
}

// ParseConditionalValue is ParseConditionalValue for this definition's
// conditions (see Definition.ParseCondition).
func (d *Definition) ParseConditionalValue(s string) (Condition, string, error) {
	return parseConditionalValue(s, d.CompileExpr)
}

func parseConditionalValue(s string, compile func(string) (expr.Evaluable, error)) (Condition, string, error) {
	cond, val, ok := strings.Cut(s, ">>")
	if !ok {
		return Condition{All: true}, s, nil
	}
	c, err := parseCondition(cond, compile)
	return c, val, err
}
