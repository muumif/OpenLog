package scoring

import (
	"strings"

	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/cty"
)

// helperFuncs implements the Helpers.* functions available to contest file
// expressions. Behaviour is reconstructed from how the definitions use them.
func helperFuncs() map[string]expr.Func {
	str := func(a []expr.Value, i int) string {
		if i < len(a) {
			return strings.ToUpper(expr.ToString(a[i]))
		}
		return ""
	}
	return map[string]expr.Func{
		"Helpers.Canada13":      func(a []expr.Value) (expr.Value, error) { return canada13(str(a, 0)), nil },
		"Helpers.PadNumber2":    func(a []expr.Value) (expr.Value, error) { return padNumber(str(a, 0), 2), nil },
		"Helpers.PadNumber3":    func(a []expr.Value) (expr.Value, error) { return padNumber(str(a, 0), 3), nil },
		"Helpers.GetLastLetter": func(a []expr.Value) (expr.Value, error) { return lastLetter(str(a, 0)), nil },
		"Helpers.GetNumberLetter": func(a []expr.Value) (expr.Value, error) {
			return numberLetter(str(a, 0)), nil
		},
		"Helpers.ExtendCountyLine": func(a []expr.Value) (expr.Value, error) {
			n := 0
			if len(a) > 1 {
				n = int(expr.ToNumber(a[1]))
			}
			return extendCountyLine(str(a, 0), n), nil
		},
		"Helpers.GetBrazilUF": func(a []expr.Value) (expr.Value, error) { return brazilUF(str(a, 0), str(a, 1)), nil },
		"Helpers.GetOblast":   func(a []expr.Value) (expr.Value, error) { return str(a, 0), nil },
		"Helpers.GetOblastSPLO": func(a []expr.Value) (expr.Value, error) {
			v := str(a, 0)
			if len(v) > 2 {
				return v[:2], nil
			}
			return v, nil
		},
		"Helpers.GetPrefixAreaVEGeo": func(a []expr.Value) (expr.Value, error) { return veArea(str(a, 0)), nil },
		"Helpers.GetSARLArea": func(a []expr.Value) (expr.Value, error) {
			return numberLetter(cty.EffectivePrefixSource(str(a, 0))), nil
		},
	}
}

var canadaAliases = map[string]string{
	"PQ": "QC", "NF": "NL", "LB": "NL", "NFL": "NL", "PEI": "PE", "NWT": "NT", "YUK": "YT",
	"YK": "YT", "NUN": "NU", "SAS": "SK", "MAN": "MB", "ALB": "AB", "ALTA": "AB", "ONT": "ON",
	"QUE": "QC", "NWB": "NB", "NSC": "NS", "TER": "YT",
}

// canada13 normalises Canadian province/territory abbreviations to the 13 standard ones.
func canada13(v string) string {
	if c, ok := canadaAliases[v]; ok {
		return c
	}
	return v
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func padNumber(v string, n int) string {
	if !isDigits(v) || len(v) >= n {
		return v
	}
	return strings.Repeat("0", n-len(v)) + v
}

// lastLetter returns the last letter of the base callsign (K1ABC/P -> C).
func lastLetter(call string) string {
	base := cty.BaseCall(call)
	for i := len(base) - 1; i >= 0; i-- {
		if base[i] >= 'A' && base[i] <= 'Z' {
			return string(base[i])
		}
	}
	return ""
}

// numberLetter returns the call-area digit and the following letter (ZS6ABC -> 6A).
func numberLetter(call string) string {
	for i := 0; i < len(call); i++ {
		if call[i] >= '0' && call[i] <= '9' {
			if i+1 < len(call) {
				return call[i : i+2]
			}
			return call[i:]
		}
	}
	return ""
}

// extendCountyLine expands abbreviated county-line exchanges: with n=5,
// "WAADA/DOU" becomes "WAADA/WADOU" by borrowing the state prefix.
func extendCountyLine(v string, n int) string {
	parts := strings.Split(v, "/")
	if len(parts) < 2 || n <= 0 {
		return v
	}
	first := parts[0]
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		if len(p) < n && len(first) >= n {
			p = first[:n-len(p)] + p
		}
		parts[i] = p
	}
	return strings.Join(parts, "/")
}

var brazilByDigit = map[byte]string{
	'1': "RJ", '2': "SP", '3': "RS", '4': "MG", '5': "SC", '6': "BA", '7': "PE", '8': "AM", '9': "MS",
}

// brazilUF returns the exchanged UF, or guesses it from the call-area digit.
func brazilUF(v, call string) string {
	if v != "" {
		return v
	}
	for i := 0; i < len(call); i++ {
		if call[i] >= '0' && call[i] <= '9' {
			return brazilByDigit[call[i]]
		}
	}
	return ""
}

var veAreas = map[byte]string{
	'1': "NS", '2': "QC", '3': "ON", '4': "MB", '5': "SK", '6': "AB", '7': "BC", '8': "NT", '9': "NB", '0': "NL",
}

// veArea derives a Canadian province from the prefix area digit.
func veArea(call string) string {
	base := cty.EffectivePrefixSource(call)
	for i := 0; i < len(base); i++ {
		if base[i] >= '0' && base[i] <= '9' {
			return veAreas[base[i]]
		}
	}
	return ""
}
