package stats

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// Rate is the Rate window: recent QSO rates, the run / S&P split and what
// the next QSO or multiplier adds to the score.
type Rate struct {
	Last60     int     // QSOs in the 60 minutes up to now
	Last10Min  int     // QSOs in the 10 minutes up to now
	Over10     float64 // QSO/h over the last 10 QSOs
	Over100    float64 // QSO/h over the last 100 QSOs
	Has10      bool    // Over10 is known: 10 QSOs spread over some time
	Has100     bool    // the same for Over100
	HourStart  int     // current UTC hour
	ThisHour   int     // QSOs since HourStart:00
	Run        int     // QSOs in run streaks (see runStreaks)
	SP         int     // the other QSOs
	HasValue   bool    // NextQSO / NextMult / MultInQSOs are known
	NextQSO    float64 // score added by a QSO with average points, no new multiplier
	NextMult   float64 // score added by such a QSO that is also a new multiplier
	MultInQSOs float64 // NextMult / NextQSO: QSOs a new multiplier equals
	Total      int     // QSOs in the log
}

// RateTotals are the log totals the score rows are computed from.
type RateTotals struct {
	Valid    int     // QSOs that score (no dupes or invalid QSOs)
	Points   float64 // QSO points
	Mults    float64 // all multipliers
	HasMults bool    // the contest has multipliers
}

// Run streak rule: QSOs logged by one station on one band, each within
// runSpanKHz of the streak's first QSO and at most runGap after the
// previous one, form a streak; streaks of runMinQSOs or more are runs.
const (
	runSpanKHz = 1.0
	runGap     = 15 * time.Minute
	runMinQSOs = 3
)

// ComputeRate fills the Rate window at time now.
//
// The QSO rates are QSOs per hour: the 60- and 10-minute counts scaled to
// an hour, and for the last 10 / 100 QSOs the 9 / 99 intervals between
// them divided by the time they span. The score rows assume a score of
// points × multipliers with p = average points per scoring QSO and M
// multipliers: a QSO adds p·M, a QSO with a new multiplier adds
// (P+p)(M+1) − P·M = P + p(M+1).
func ComputeRate(qsos []*qso.QSO, now time.Time, tot RateTotals) Rate {
	qs := append([]*qso.QSO(nil), qsos...)
	sort.SliceStable(qs, func(i, j int) bool { return qs[i].Time.Before(qs[j].Time) })
	now = now.UTC()
	r := Rate{Total: len(qs)}

	r.Over10, r.Has10 = spanRate(qs, 10)
	r.Over100, r.Has100 = spanRate(qs, 100)

	hour := now.Truncate(time.Hour)
	r.HourStart = hour.Hour()
	for _, q := range qs {
		if q.Time.After(now) {
			continue
		}
		age := now.Sub(q.Time)
		if age < time.Hour {
			r.Last60++
		}
		if age < 10*time.Minute {
			r.Last10Min++
		}
		if !q.Time.Before(hour) {
			r.ThisHour++
		}
	}

	r.Run = runStreaks(qs)
	r.SP = len(qs) - r.Run

	if tot.HasMults && tot.Valid > 0 && tot.Mults > 0 {
		p, m := tot.Points/float64(tot.Valid), tot.Mults
		r.NextQSO = p * m
		r.NextMult = tot.Points + p*(m+1)
		if r.NextQSO > 0 {
			r.HasValue = true
			r.MultInQSOs = r.NextMult / r.NextQSO
		}
	}
	return r
}

// spanRate is the hourly rate over the last n QSOs: the n−1 intervals
// between them over the time from the first to the last.
func spanRate(qs []*qso.QSO, n int) (float64, bool) {
	if len(qs) < n {
		return 0, false
	}
	span := qs[len(qs)-1].Time.Sub(qs[len(qs)-n].Time)
	if span <= 0 {
		return 0, false
	}
	return float64(n-1) * float64(time.Hour) / float64(span), true
}

// runStreaks counts the QSOs that are part of a run streak. Streaks are
// followed per logging station (network station and Stn), so stations
// of a multi-op do not break each other's runs.
func runStreaks(qs []*qso.QSO) int {
	type streak struct {
		band  string
		khz   float64
		last  time.Time
		count int
	}
	cur := map[string]*streak{}
	run := 0
	end := func(s *streak) {
		if s != nil && s.count >= runMinQSOs {
			run += s.count
		}
	}
	for _, q := range qs {
		key := q.OriginStnID + "\x00" + q.Stn
		s := cur[key]
		if s == nil || s.band != q.Band || math.Abs(q.FreqKHz-s.khz) > runSpanKHz || q.Time.Sub(s.last) > runGap {
			end(s)
			s = &streak{band: q.Band, khz: q.FreqKHz}
			cur[key] = s
		}
		s.count++
		s.last = q.Time
	}
	for _, s := range cur {
		end(s)
	}
	return run
}

// RateRow is one caption and value of the Rate window. Group starts a new
// block, drawn with a separator above it.
type RateRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Group bool   `json:"group,omitempty"`
}

// Rows returns the window's lines with their captions and formats.
func (r Rate) Rows() []RateRow {
	perHour := func(v float64, ok bool) string {
		if !ok {
			return "--"
		}
		return fmt.Sprintf("%.0f/h", v)
	}
	rows := []RateRow{
		{Label: "Past 60 min", Value: fmt.Sprintf("%d/h", r.Last60)},
		{Label: "Past 10 min", Value: fmt.Sprintf("%d/h", r.Last10Min*6)},
		{Label: "Over 10 QSOs", Value: perHour(r.Over10, r.Has10)},
		{Label: "Over 100 QSOs", Value: perHour(r.Over100, r.Has100)},
		{Label: fmt.Sprintf("Hour %02dz", r.HourStart), Value: strconv.Itoa(r.ThisHour)},
		{Label: "Running", Value: strconv.Itoa(r.Run), Group: true},
		{Label: "Search & pounce", Value: strconv.Itoa(r.SP)},
	}
	if r.HasValue {
		rows = append(rows,
			RateRow{Label: "Next QSO", Value: fmt.Sprintf("+%.0f", r.NextQSO), Group: true},
			RateRow{Label: "Next new mult", Value: fmt.Sprintf("+%.0f", r.NextMult)},
			RateRow{Label: "Mult equals", Value: fmt.Sprintf("%.1f QSOs", r.MultInQSOs)},
		)
	}
	return rows
}
