package scoring

import (
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/qso"
)

// Fields exposes predicate fields for q (own station, config and QSO).
func (e *Engine) Fields(q *qso.QSO) contest.Fields { return e.fields(q) }

// Env returns the expression environment with the helper functions.
func (e *Engine) Env() *expr.Env { return e.env }

// EvalCondition evaluates a predicate for q.
func (e *Engine) EvalCondition(c contest.Condition, q *qso.QSO) bool {
	return c.Eval(e.fields(q), e.env)
}

// Vars resolves the {placeholders} of messages and templates concerning
// q (q may be nil for messages sent before a call is entered). The names
// are macro.Placeholders and the contest's exchange field ids.
func (e *Engine) Vars(q *qso.QSO) macro.Resolver {
	st := e.own.st
	return func(name string) (string, bool) {
		switch name {
		case "mycall":
			return strings.ToUpper(st.Call), true
		case "exchange":
			return strings.ToUpper(st.Exchange), true
		case "state":
			return strings.ToUpper(st.State), true
		case "grid":
			return strings.ToUpper(st.Grid), true
		case "grid4":
			g := strings.ToUpper(st.Grid)
			if len(g) > 4 {
				g = g[:4]
			}
			return g, true
		case "name":
			return strings.ToUpper(st.OpName), true
		case "power":
			return strings.ToUpper(st.Power), true
		case "class":
			return strings.ToUpper(st.Class), true
		case "cq_zone":
			return e.own.field("CQZONE"), true
		case "itu_zone":
			return e.own.field("ITUZONE"), true
		case "country":
			return e.own.field("DXCC"), true
		case "operator":
			if q != nil && q.Operator != "" {
				return q.Operator, true
			}
			return strings.ToUpper(st.Call), true
		case "exchange_or_serial": // own exchange (e.g. a DOK), else the serial
			if st.Exchange != "" {
				return strings.ToUpper(st.Exchange), true
			}
			if q == nil {
				return "", false
			}
			return padSerial(q.Nr, 3), true
		case "exchange_or_itu_zone": // own exchange (e.g. a county), else the ITU zone
			if st.Exchange != "" {
				return strings.ToUpper(st.Exchange), true
			}
			return e.own.field("ITUZONE"), true
		}
		if q == nil {
			return "", false
		}
		switch name {
		case "call", "corrected":
			return strings.ToUpper(q.Call), true
		case "rst":
			return orDefaultRST(q.RST, q.Mode), true
		case "rst_cut":
			return CutNumbers(orDefaultRST(q.RST, q.Mode)), true
		case "rst_rcvd":
			return orDefaultRST(q.RSTRcvd, q.Mode), true
		case "serial":
			return padSerial(q.Nr, 3), true
		case "serial_nopad":
			return strconv.Itoa(q.Nr), true
		case "serial2":
			return padSerial(q.Nr, 2), true
		case "time":
			return q.Time.UTC().Format("1504"), true
		case "freq":
			return strconv.FormatFloat(q.FreqKHz, 'f', 1, 64), true
		case "band":
			return q.Band, true
		case "mode":
			return q.Mode, true
		}
		if e.Rules != nil && e.Rules.Def != nil {
			switch e.Rules.Def.Fields[name] {
			case "RCVD":
				return q.Rcvd, true
			case "RECINFO":
				return q.RecInfo, true
			case "RECINFO2":
				return q.RecInfo2, true
			case "RECINFO3":
				return q.RecInfo3, true
			}
		}
		return "", false
	}
}

// DefaultRST returns 599 for CW/digital modes and 59 for phone.
func DefaultRST(mode string) string {
	if ModeGroup(mode) == "PH" {
		return "59"
	}
	return "599"
}

// cutDigits are the cut numbers CW operators send for digits: 9 as N and
// 0 as T, the two every contester reads.
var cutDigits = strings.NewReplacer("9", "N", "0", "T")

// CutNumbers writes the digits 9 and 0 in s as cut numbers: 599 becomes
// 5NN, 100 becomes 1TT.
func CutNumbers(s string) string { return cutDigits.Replace(s) }

// padSerial formats serial n with leading zeros to width digits.
func padSerial(n, width int) string { return padNumber(strconv.Itoa(n), width) }

// orDefaultRST returns rst, or the mode's default report when it is empty.
func orDefaultRST(rst, mode string) string {
	if rst == "" {
		return DefaultRST(mode)
	}
	return rst
}
