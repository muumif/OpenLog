// Package stats computes the rate meter, hourly statistics, operator and
// band statistics, off-time and band-change counts shown in the Rate,
// Statistics windows (activity by hour, operators, beam headings).
package stats

import (
	"sort"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// counted returns QSOs that count (not dupes, invalid or X-QSO) sorted by time.
func counted(qsos []*qso.QSO) []*qso.QSO {
	var out []*qso.QSO
	for _, q := range qsos {
		if q.Counted() {
			out = append(out, q)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// HourRow is one row of the per-hour statistics: QSOs per band.
type HourRow struct {
	Hour   time.Time
	ByBand map[string]int
	Total  int
}

// Hourly returns per-hour, per-band QSO counts.
func Hourly(qsos []*qso.QSO) []HourRow {
	rows := map[time.Time]*HourRow{}
	for _, q := range counted(qsos) {
		h := q.Time.UTC().Truncate(time.Hour)
		r := rows[h]
		if r == nil {
			r = &HourRow{Hour: h, ByBand: map[string]int{}}
			rows[h] = r
		}
		r.ByBand[q.Band]++
		r.Total++
	}
	out := make([]HourRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hour.Before(out[j].Hour) })
	return out
}

// OperatorRow is QSOs and points per operator.
type OperatorRow struct {
	Operator string
	QSOs     int
	Points   float64
	Best60   int // best 60-minute run
}

// ByOperator returns operator statistics.
func ByOperator(qsos []*qso.QSO) []OperatorRow {
	m := map[string]*OperatorRow{}
	times := map[string][]time.Time{}
	for _, q := range counted(qsos) {
		op := q.Operator
		r := m[op]
		if r == nil {
			r = &OperatorRow{Operator: op}
			m[op] = r
		}
		r.QSOs++
		r.Points += q.Calc.Points
		times[op] = append(times[op], q.Time)
	}
	var out []OperatorRow
	for op, r := range m {
		r.Best60 = bestWindow(times[op], time.Hour)
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].QSOs > out[j].QSOs })
	return out
}

func bestWindow(ts []time.Time, w time.Duration) int {
	best, j := 0, 0
	for i := range ts {
		for ts[i].Sub(ts[j]) > w {
			j++
		}
		best = max(best, i-j+1)
	}
	return best
}

// OffTime is the operating/off-time summary. A break counts as off time
// when it is at least minOff (MIN_OFF_TIME) long.
type OffTime struct {
	Operating time.Duration
	Off       time.Duration
	Breaks    []Break
}

// Break is one off period.
type Break struct {
	From, To time.Time
}

// ComputeOffTime evaluates operating time between start and end (zero end = last QSO).
func ComputeOffTime(qsos []*qso.QSO, start, end time.Time, minOff time.Duration) OffTime {
	c := counted(qsos)
	var res OffTime
	if len(c) == 0 {
		return res
	}
	if start.IsZero() {
		start = c[0].Time
	}
	if end.IsZero() {
		end = c[len(c)-1].Time
	}
	prev := start
	for _, q := range append(c, &qso.QSO{Time: end}) {
		if gap := q.Time.Sub(prev); gap >= minOff && minOff > 0 {
			res.Breaks = append(res.Breaks, Break{From: prev, To: q.Time})
			res.Off += gap
		}
		prev = q.Time
	}
	res.Operating = end.Sub(start) - res.Off
	return res
}

// BandChanges counts band changes per station (Stn), for the multi-op
// band change rule (MULTIOP_BANDCHANGECOUNTER_ENABLED). Changes are
// counted per clock hour as in most contest rules.
func BandChanges(qsos []*qso.QSO) map[string]map[time.Time]int {
	out := map[string]map[time.Time]int{}
	last := map[string]string{}
	for _, q := range counted(qsos) {
		stn := q.Stn
		h := q.Time.UTC().Truncate(time.Hour)
		if out[stn] == nil {
			out[stn] = map[time.Time]int{}
		}
		if lb, ok := last[stn]; ok && lb != q.Band {
			out[stn][h]++
		}
		last[stn] = q.Band
	}
	return out
}

// Continents counts QSOs per continent (for statistics windows).
func Continents(qsos []*qso.QSO) map[string]int {
	out := map[string]int{}
	for _, q := range counted(qsos) {
		out[q.Calc.Cont]++
	}
	return out
}

// TargetPerHour returns how many QSOs per hour are needed to reach target
// QSOs by end.
func TargetPerHour(current, target int, now, end time.Time) float64 {
	left := end.Sub(now).Hours()
	if left <= 0 || target <= current {
		return 0
	}
	return float64(target-current) / left
}
