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

// BandChanges counts band changes per station (Stn) and clock hour.
// The band change rule itself is app.Session.BandChanges.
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
