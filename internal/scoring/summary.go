package scoring

import (
	"sort"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/qso"
)

// SummaryRow is one line of the score summary window.
type SummaryRow struct {
	Key     string // band, mode, band/mode or period, depending on SCORE
	QSOs    int
	Dupes   int
	Invalid int
	Points  float64
	Mults   []float64 // per multiplier rule
}

// Summary is the score breakdown and total.
type Summary struct {
	Rows      []SummaryRow
	Total     SummaryRow
	MultNames []string
	Score     float64
}

// AveragePoints returns points per counted QSO.
func (r SummaryRow) AveragePoints() float64 {
	if r.QSOs == 0 {
		return 0
	}
	return r.Points / float64(r.QSOs)
}

// MultTotal returns the sum of all multipliers in the row.
func (r SummaryRow) MultTotal() float64 {
	var t float64
	for _, m := range r.Mults {
		t += m
	}
	return t
}

// Summary computes the score from the QSOs evaluated so far.
func (e *Engine) Summary() Summary { return e.SummaryOf(e.log) }

// SummaryOf computes the score of part of the evaluated log, such as the
// QSOs up to a given hour (statistics). The QSOs must have been evaluated
// in log order, as their multiplier flags are used as they stand.
func (e *Engine) SummaryOf(log []*qso.QSO) Summary {
	r := e.Rules
	s := Summary{}
	for _, m := range r.Mults {
		s.MultNames = append(s.MultNames, m.Name())
	}
	rows := map[string]*SummaryRow{}
	newRow := func(k string) *SummaryRow {
		row := rows[k]
		if row == nil {
			row = &SummaryRow{Key: k, Mults: make([]float64, len(r.Mults))}
			rows[k] = row
		}
		return row
	}
	s.Total = SummaryRow{Key: "TOTAL", Mults: make([]float64, len(r.Mults))}
	var bonus float64
	for _, q := range log {
		if q.XQSO {
			continue
		}
		row := newRow(e.rowKey(q))
		switch {
		case q.Calc.Dupe:
			row.Dupes++
			s.Total.Dupes++
			continue
		case q.Calc.Invalid:
			row.Invalid++
			s.Total.Invalid++
			continue
		}
		row.QSOs++
		row.Points += q.Calc.Points
		s.Total.QSOs++
		s.Total.Points += q.Calc.Points
		for i, m := range r.Mults {
			if i >= 3 || !q.Calc.IsNewMult(i+1) {
				continue
			}
			w := 1.0
			if v, ok := m.Weights[strings.ToUpper(q.Calc.Mults[i])]; ok {
				w = v
			}
			if v, ok := m.BandBonus[q.Band]; ok {
				w *= v
			}
			row.Mults[i] += w
			s.Total.Mults[i] += w
			bonus += m.Bonus * w
		}
	}
	for _, row := range rows {
		s.Rows = append(s.Rows, *row)
	}
	sort.Slice(s.Rows, func(i, j int) bool { return rowOrder(s.Rows[i].Key) < rowOrder(s.Rows[j].Key) })

	mults := s.Total.MultTotal()
	switch {
	case r.ScoreFX != nil:
		vars := map[string]expr.Value{
			"$FIELDVALUE.Points": s.Total.Points,
			"$FIELDVALUE.QSO":    float64(s.Total.QSOs),
			"$FIELDVALUE.Mult":   mults,
		}
		for i, v := range s.Total.Mults {
			vars["$FIELDVALUE.Mult"+strconv.Itoa(i+1)] = v
		}
		env := e.env.With(vars)
		env.Field = (&qsoFields{own: &e.own, q: &qso.QSO{}}).scoped
		if v, err := r.ScoreFX.EvalNumber(env); err == nil {
			s.Score = v
		}
	case len(r.Mults) == 0 || !r.MultSum:
		s.Score = s.Total.Points + bonus
	default:
		s.Score = s.Total.Points*mults + bonus
	}
	return s
}

func (e *Engine) rowKey(q *qso.QSO) string {
	mode := e.ContestMode(q.Mode)
	switch e.Rules.Score {
	case "BY_BAND_MODE":
		return q.Band + " " + mode
	case "BY_MODE":
		return mode
	case "BY_PERIOD":
		return PeriodLabel(q.Period)
	case "BY_PERIOD_BAND":
		return PeriodLabel(q.Period) + " " + q.Band
	case "BY_PERIOD_MODE":
		return PeriodLabel(q.Period) + " " + mode
	case "BY_PERIOD_BAND_MODE":
		return PeriodLabel(q.Period) + " " + q.Band + " " + mode
	}
	return q.Band
}

// rowOrder sorts summary rows by band frequency, then text.
func rowOrder(key string) string {
	first, rest, _ := strings.Cut(key, " ")
	for i, b := range band.All {
		if b.Name == first {
			return strconv.Itoa(100+i) + rest
		}
	}
	return key
}
