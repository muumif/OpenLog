package expr

import (
	"fmt"
	"math"
	"strings"
)

type node interface {
	eval(env *Env) (Value, error)
}

type literal struct{ v Value }

func (n *literal) eval(*Env) (Value, error) { return n.v, nil }

type ident struct {
	name   string
	parent *ident // for dotted names, the receiver identifier
	member string
}

func (n *ident) eval(env *Env) (Value, error) {
	if v, ok := lookupVar(env, n.name); ok {
		return v, nil
	}
	if n.parent != nil {
		recv, err := n.parent.eval(env)
		if err != nil {
			return nil, err
		}
		return callMethod(recv, n.member, nil)
	}
	return nil, fmt.Errorf("unknown identifier %s", n.name)
}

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

type unary struct {
	op string
	x  node
}

func (n *unary) eval(env *Env) (Value, error) {
	v, err := n.x.eval(env)
	if err != nil {
		return nil, err
	}
	if n.op == "-" {
		return -ToNumber(v), nil
	}
	return !ToBool(v), nil
}

type binary struct {
	op   string
	l, r node
}

func (n *binary) eval(env *Env) (Value, error) {
	l, err := n.l.eval(env)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case "&&", "AND":
		if !ToBool(l) {
			return false, nil
		}
		r, err := n.r.eval(env)
		return ToBool(r), err
	case "||", "OR":
		if ToBool(l) {
			return true, nil
		}
		r, err := n.r.eval(env)
		return ToBool(r), err
	}
	r, err := n.r.eval(env)
	if err != nil {
		return nil, err
	}
	_, ls := l.(string)
	_, rs := r.(string)
	switch n.op {
	case "+":
		if ls || rs {
			return ToString(l) + ToString(r), nil
		}
		return ToNumber(l) + ToNumber(r), nil
	case "-":
		return ToNumber(l) - ToNumber(r), nil
	case "*":
		return ToNumber(l) * ToNumber(r), nil
	case "/":
		d := ToNumber(r)
		if d == 0 {
			return 0.0, nil
		}
		return ToNumber(l) / d, nil
	case "%":
		return math.Mod(ToNumber(l), ToNumber(r)), nil
	case "=", "==":
		return equal(l, r), nil
	case "<>", "!=":
		return !equal(l, r), nil
	case "<", ">", "<=", ">=":
		var c int
		if ls && rs {
			c = strings.Compare(l.(string), r.(string))
		} else {
			a, b := ToNumber(l), ToNumber(r)
			switch {
			case a < b:
				c = -1
			case a > b:
				c = 1
			}
		}
		switch n.op {
		case "<":
			return c < 0, nil
		case ">":
			return c > 0, nil
		case "<=":
			return c <= 0, nil
		}
		return c >= 0, nil
	}
	return nil, fmt.Errorf("unknown operator %s", n.op)
}

func equal(l, r Value) bool {
	_, ls := l.(string)
	_, rs := r.(string)
	if ls && rs {
		return l.(string) == r.(string)
	}
	if ls != rs {
		return ToString(l) == ToString(r)
	}
	return ToNumber(l) == ToNumber(r)
}

type call struct {
	name         string
	args         []node
	recvFallback *ident // for X.Method(...) where X turns out to be a variable
}

func (n *call) eval(env *Env) (Value, error) {
	args, err := evalArgs(env, n.args)
	if err != nil {
		return nil, err
	}
	if f, ok := env.Funcs[n.name]; ok {
		return f(args)
	}
	if f, ok := builtins[strings.ToLower(n.name)]; ok {
		return f(args)
	}
	if n.recvFallback != nil {
		if recv, ok := lookupVar(env, n.recvFallback.name); ok {
			dot := strings.LastIndexByte(n.name, '.')
			return callMethod(recv, n.name[dot+1:], args)
		}
	}
	return nil, fmt.Errorf("unknown function %s", n.name)
}

// If is evaluated lazily so only the selected branch runs.
func evalArgs(env *Env, nodes []node) ([]Value, error) {
	out := make([]Value, len(nodes))
	for i, a := range nodes {
		v, err := a.eval(env)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

type method struct {
	recv node
	name string
	args []node
}

func (n *method) eval(env *Env) (Value, error) {
	recv, err := n.recv.eval(env)
	if err != nil {
		return nil, err
	}
	args, err := evalArgs(env, n.args)
	if err != nil {
		return nil, err
	}
	return callMethod(recv, n.name, args)
}

var builtins = map[string]Func{
	"if": func(a []Value) (Value, error) {
		if len(a) != 3 {
			return nil, fmt.Errorf("If needs 3 arguments")
		}
		if ToBool(a[0]) {
			return a[1], nil
		}
		return a[2], nil
	},
	"floor":    num1(math.Floor),
	"ceiling":  num1(math.Ceil),
	"round":    num1(math.Round),
	"abs":      num1(math.Abs),
	"sqrt":     num1(math.Sqrt),
	"log10":    num1(math.Log10),
	"log":      num1(math.Log),
	"truncate": num1(math.Trunc),
	"min": func(a []Value) (Value, error) {
		return math.Min(ToNumber(arg(a, 0)), ToNumber(arg(a, 1))), nil
	},
	"max": func(a []Value) (Value, error) {
		return math.Max(ToNumber(arg(a, 0)), ToNumber(arg(a, 1))), nil
	},
	"pow": func(a []Value) (Value, error) {
		return math.Pow(ToNumber(arg(a, 0)), ToNumber(arg(a, 1))), nil
	},
	"math.floor":   num1(math.Floor),
	"math.ceiling": num1(math.Ceil),
	"math.round":   num1(math.Round),
	"math.abs":     num1(math.Abs),
}

func num1(f func(float64) float64) Func {
	return func(a []Value) (Value, error) { return f(ToNumber(arg(a, 0))), nil }
}

func arg(a []Value, i int) Value {
	if i < len(a) {
		return a[i]
	}
	return nil
}
