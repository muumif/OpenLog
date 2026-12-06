package expr

import (
	"fmt"
	"strings"
)

// callMethod implements the subset of System.String members used by contest files.
// Index arguments follow .NET semantics but are clamped instead of throwing.
func callMethod(recv Value, name string, args []Value) (Value, error) {
	s := ToString(recv)
	n := len(s)
	intArg := func(i int) int { return int(ToNumber(arg(args, i))) }
	strArg := func(i int) string { return ToString(arg(args, i)) }
	clamp := func(v int) int { return max(0, min(v, n)) }
	switch strings.ToLower(name) {
	case "substring":
		start := clamp(intArg(0))
		if len(args) < 2 {
			return s[start:], nil
		}
		return s[start:clamp(start+intArg(1))], nil
	case "replace":
		return strings.ReplaceAll(s, strArg(0), strArg(1)), nil
	case "padleft", "padright":
		width := intArg(0)
		pad := " "
		if len(args) > 1 {
			pad = strArg(1)
		}
		if n >= width || pad == "" {
			return s, nil
		}
		fill := strings.Repeat(pad[:1], width-n)
		if strings.EqualFold(name, "padleft") {
			return fill + s, nil
		}
		return s + fill, nil
	case "trimstart":
		if len(args) == 0 {
			return strings.TrimLeft(s, " \t"), nil
		}
		return strings.TrimLeft(s, joinArgs(args)), nil
	case "trimend":
		if len(args) == 0 {
			return strings.TrimRight(s, " \t"), nil
		}
		return strings.TrimRight(s, joinArgs(args)), nil
	case "trim":
		if len(args) == 0 {
			return strings.TrimSpace(s), nil
		}
		return strings.Trim(s, joinArgs(args)), nil
	case "toupper":
		return strings.ToUpper(s), nil
	case "tolower":
		return strings.ToLower(s), nil
	case "length":
		return float64(n), nil
	case "startswith":
		return strings.HasPrefix(s, strArg(0)), nil
	case "endswith":
		return strings.HasSuffix(s, strArg(0)), nil
	case "contains":
		return strings.Contains(s, strArg(0)), nil
	case "equals":
		return s == strArg(0), nil
	case "indexof":
		return float64(strings.Index(s, strArg(0))), nil
	case "lastindexof":
		return float64(strings.LastIndex(s, strArg(0))), nil
	case "tostring":
		return s, nil
	case "remove":
		start := clamp(intArg(0))
		if len(args) < 2 {
			return s[:start], nil
		}
		return s[:start] + s[clamp(start+intArg(1)):], nil
	case "insert":
		at := clamp(intArg(0))
		return s[:at] + strArg(1) + s[at:], nil
	}
	return nil, fmt.Errorf("unknown method %s", name)
}

func joinArgs(args []Value) string {
	var b strings.Builder
	for _, a := range args {
		b.WriteString(ToString(a))
	}
	return b.String()
}
