package stats

import (
	"math/bits"
	"sort"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/qso"
)

// Metric is what a statistics chart shows.
type Metric int

const (
	QSOsWithDupes Metric = iota
	QSOsWithoutDupes
	Dupes
	Multipliers
	QSOPoints
	Score // "Score": the contest score
	AvgPoints
	Kilometers
	AvgKm
)

// MetricNames are the metrics' names in menu order.
var MetricNames = []string{"All QSOs", "Valid QSOs", "Dupes", "Multipliers",
	"Points", "Score", "Points per QSO", "Distance (km)", "km per QSO"}

func (m Metric) String() string { return MetricNames[m] }

// Filter limits the QSOs a statistic counts; empty fields mean all.
type Filter struct{ Band, Mode string }

func (f Filter) match(q *qso.QSO) bool {
	return !q.XQSO && (f.Band == "" || q.Band == f.Band) && (f.Mode == "" || q.Mode == f.Mode)
}

// AllBands names the single series of a chart that is not split by band.
const AllBands = "All bands"

// Chart is a statistic per UTC hour, from the hour of the first QSO to
// the hour of the last: Values[hour][series].
type Chart struct {
	Hours  []time.Time
	Series []string
	Values [][]float64
}

// Sources supplies what QSO records alone do not hold: a QSO's distance
// in km (ok false when unknown) and the contest score before a time.
type Sources struct {
	Distance func(*qso.QSO) (float64, bool)
	ScoreAt  func(time.Time) float64
}

// acc accumulates one hour (or, cumulatively, all hours so far) of a series.
type acc struct {
	all, counted, dupes, mults int
	points, km                 float64
	kmN                        int
}

func (a *acc) add(q *qso.QSO, src Sources) {
	a.all++
	switch {
	case q.Calc.Dupe:
		a.dupes++
	case q.Calc.Invalid:
	default:
		a.counted++
		a.points += q.Calc.Points
		a.mults += bits.OnesCount(uint(q.Calc.MultKey))
	}
	if src.Distance != nil {
		if km, ok := src.Distance(q); ok {
			a.km += km
			a.kmN++
		}
	}
}

func (a *acc) plus(b acc) {
	a.all += b.all
	a.counted += b.counted
	a.dupes += b.dupes
	a.mults += b.mults
	a.points += b.points
	a.km += b.km
	a.kmN += b.kmN
}

func (a acc) value(m Metric) float64 {
	switch m {
	case QSOsWithDupes:
		return float64(a.all)
	case QSOsWithoutDupes:
		return float64(a.counted)
	case Dupes:
		return float64(a.dupes)
	case Multipliers:
		return float64(a.mults)
	case QSOPoints:
		return a.points
	case AvgPoints:
		if a.counted > 0 {
			return a.points / float64(a.counted)
		}
	case Kilometers:
		return a.km
	case AvgKm:
		if a.kmN > 0 {
			return a.km / float64(a.kmN)
		}
	}
	return 0
}

// HourlyChart computes a metric for every hour, or cumulatively ("Running total")
// when overall is set; split by band when byBand is set. The score metric
// is the whole contest's (one series, filters do not apply).
func HourlyChart(qsos []*qso.QSO, m Metric, f Filter, byBand, overall bool, src Sources) Chart {
	var c Chart
	var first, last time.Time
	for _, q := range qsos {
		t := q.Time.UTC().Truncate(time.Hour)
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
	}
	if first.IsZero() {
		return c
	}
	for t := first; !t.After(last); t = t.Add(time.Hour) {
		c.Hours = append(c.Hours, t)
	}
	if m == Score {
		byBand = false
	}
	c.Series = []string{AllBands}
	if byBand {
		c.Series = bandsIn(qsos, f)
	}
	index := map[string]int{}
	for i, s := range c.Series {
		index[s] = i
	}
	hours := make([][]acc, len(c.Hours))
	for i := range hours {
		hours[i] = make([]acc, len(c.Series))
	}
	for _, q := range qsos {
		if !f.match(q) {
			continue
		}
		h := int(q.Time.UTC().Truncate(time.Hour).Sub(first) / time.Hour)
		s := 0
		if byBand {
			s = index[q.Band]
		}
		hours[h][s].add(q, src)
	}
	total := make([]acc, len(c.Series))
	for h := range hours {
		row := make([]float64, len(c.Series))
		for s := range c.Series {
			cur := hours[h][s]
			if overall {
				total[s].plus(cur)
				cur = total[s]
			}
			row[s] = cur.value(m)
		}
		if m == Score && src.ScoreAt != nil {
			end := c.Hours[h].Add(time.Hour)
			row[0] = src.ScoreAt(end)
			if !overall {
				row[0] -= src.ScoreAt(c.Hours[h])
			}
		}
		c.Values = append(c.Values, row)
	}
	return c
}

// bandsIn lists the bands the filtered QSOs are on, low to high.
func bandsIn(qsos []*qso.QSO, f Filter) []string {
	seen := map[string]bool{}
	var out []string
	for _, q := range qsos {
		if f.match(q) && q.Band != "" && !seen[q.Band] {
			seen[q.Band] = true
			out = append(out, q.Band)
		}
	}
	SortBands(out)
	return out
}

// SortBands orders band names by frequency.
func SortBands(names []string) {
	sort.Slice(names, func(i, j int) bool {
		a, _ := band.ByName(names[i])
		b, _ := band.ByName(names[j])
		return a.LowerKHz < b.LowerKHz
	})
}

// OperatorBands is one operator's counted QSOs per band (operator
// statistics).
type OperatorBands struct {
	Operator string
	Bands    map[string]int
	Total    int
}

// ByOperatorBand counts each operator's QSOs per band, busiest first.
func ByOperatorBand(qsos []*qso.QSO) []OperatorBands {
	m := map[string]*OperatorBands{}
	for _, q := range counted(qsos) {
		r := m[q.Operator]
		if r == nil {
			r = &OperatorBands{Operator: q.Operator, Bands: map[string]int{}}
			m[q.Operator] = r
		}
		r.Bands[q.Band]++
		r.Total++
	}
	out := make([]OperatorBands, 0, len(m))
	for _, r := range m {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Operator < out[j].Operator
	})
	return out
}

// AzimuthSectors counts counted QSOs per beam-heading sector of the given
// width in degrees (azimuth statistics); bearing returns a QSO's
// heading, ok false when unknown.
func AzimuthSectors(qsos []*qso.QSO, width int, bearing func(*qso.QSO) (float64, bool)) []int {
	out := make([]int, 360/width)
	for _, q := range counted(qsos) {
		if az, ok := bearing(q); ok {
			i := int(az+0.5) % 360 / width
			out[i]++
		}
	}
	return out
}
