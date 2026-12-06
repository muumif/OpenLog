// Package expr evaluates the C#-style expressions used by contest
// definitions in *_FX keys and POINTS_CALC_F, for example:
//
//	$FIELDVALUE.Substring(0,2)+$FIELDVALUE.Substring(2).TrimStart('0')
//	Helpers.PadNumber3($FIELDVALUE)
//	If($FIELDVALUE.Mult1<>0,1000000000,0)
//	VALUE+Floor(VALUE/500)*0.1
//	QRB>=100&&QRB<=800
package expr

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Value is a dynamically typed expression value: string, float64 or bool.
type Value any

// Func is a callable function such as Floor or Helpers.Canada13.
type Func func(args []Value) (Value, error)

// Env supplies variables and functions to an evaluation.
type Env struct {
	// Vars holds variables by name, e.g. "$FIELDVALUE", "VALUE", "QRB", "$FIELDVALUE.Mult1".
	Vars map[string]Value
	// Funcs holds extra functions by (possibly dotted) name, e.g. "Helpers.Canada13".
	Funcs map[string]Func
	// Resolve, when set, is consulted for variables missing from Vars.
	Resolve func(name string) (Value, bool)
	// Field, when set, returns a QSO or own-station field by scope
	// ("SOURCE", "DEST", "CONFIG") and name, for evaluators that read
	// fields directly rather than through quoted "SCOPE->FIELD" strings.
	Field func(scope, name string) string
}

// With returns an environment with vars layered over e: the same
// functions and fields, vars looked up first, then e's variables. e is
// not copied or changed, so this is cheap enough for every evaluation.
func (e *Env) With(vars map[string]Value) *Env {
	if e == nil {
		return &Env{Vars: vars}
	}
	return &Env{Vars: vars, Funcs: e.Funcs, Field: e.Field,
		Resolve: func(name string) (Value, bool) { return lookupVar(e, name) }}
}

// Evaluable is a compiled expression of either language a contest file
// can use: this package's Expr or an OpenLog definition's program.
type Evaluable interface {
	Eval(env *Env) (Value, error)
	EvalString(env *Env) (string, error)
	EvalNumber(env *Env) (float64, error)
	EvalBool(env *Env) (bool, error)
	String() string
}

// Expr is a compiled expression.
type Expr struct {
	src  string
	root node
}

// String returns the source text.
func (e *Expr) String() string { return e.src }

// Compile parses an expression.
func Compile(src string) (*Expr, error) {
	p := &parser{lex: newLexer(src)}
	p.next()
	n, err := p.parseExpr(0)
	if err != nil {
		return nil, fmt.Errorf("expr %q: %w", src, err)
	}
	if p.tok.kind != tEOF {
		return nil, fmt.Errorf("expr %q: unexpected %q", src, p.tok.text)
	}
	return &Expr{src: src, root: n}, nil
}

// MustCompile is Compile that panics on error, for constant expressions.
func MustCompile(src string) *Expr {
	e, err := Compile(src)
	if err != nil {
		panic(err)
	}
	return e
}

// Eval evaluates the expression in env.
func (e *Expr) Eval(env *Env) (Value, error) {
	if env == nil {
		env = &Env{}
	}
	return e.root.eval(env)
}

// EvalString evaluates and converts the result to a string.
func (e *Expr) EvalString(env *Env) (string, error) {
	v, err := e.Eval(env)
	if err != nil {
		return "", err
	}
	return ToString(v), nil
}

// EvalNumber evaluates and converts the result to a number.
func (e *Expr) EvalNumber(env *Env) (float64, error) {
	v, err := e.Eval(env)
	if err != nil {
		return 0, err
	}
	return ToNumber(v), nil
}

// EvalBool evaluates and converts the result to a boolean.
func (e *Expr) EvalBool(env *Env) (bool, error) {
	v, err := e.Eval(env)
	if err != nil {
		return false, err
	}
	return ToBool(v), nil
}

// ToString converts a value the way .NET ToString() would for our types.
func ToString(v Value) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// ToNumber converts strings and booleans to numbers; unparsable strings are 0.
func ToNumber(v Value) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0
		}
		return f
	}
	return 0
}

// ToBool converts a value to a boolean.
func ToBool(v Value) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return strings.EqualFold(x, "true") || (x != "" && x != "0" && !strings.EqualFold(x, "false"))
	}
	return false
}
