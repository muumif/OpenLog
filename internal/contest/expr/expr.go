// Package expr holds the value types and environment that contest
// expressions are evaluated with. The expressions themselves are expr-lang
// programs compiled by the contest package (exprlang.go).
package expr

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Value is a dynamically typed expression value: string, float64 or bool.
type Value any

// Func is a helper function an expression can call, such as pad3.
type Func func(args []Value) (Value, error)

// Env supplies variables and functions to an evaluation.
type Env struct {
	// Vars holds variables by name, e.g. "$FIELDVALUE", "VALUE", "QRB", "$FIELDVALUE.Mult1".
	Vars map[string]Value
	// Funcs holds the helper functions by name, e.g. "pad3".
	Funcs map[string]Func
	// Resolve, when set, is consulted for variables missing from Vars.
	Resolve func(name string) (Value, bool)
	// Field, when set, returns a QSO or own-station field by scope
	// ("SOURCE", "DEST", "CONFIG") and name.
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

// Evaluable is a compiled expression: a definition's expr-lang program.
type Evaluable interface {
	Eval(env *Env) (Value, error)
	EvalString(env *Env) (string, error)
	EvalNumber(env *Env) (float64, error)
	EvalBool(env *Env) (bool, error)
	String() string
}

// ToString converts a value to text: whole numbers without a decimal point,
// booleans as True / False.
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

// lookupVar finds a variable in env: exact name, then ignoring case, then
// through Resolve.
func lookupVar(env *Env, name string) (Value, bool) {
	if v, ok := env.Vars[name]; ok {
		return v, true
	}
	for k, v := range env.Vars {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	if env.Resolve != nil {
		return env.Resolve(name)
	}
	return nil, false
}
