package stats

import (
	"slices"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// TestComputeRate checks the rates, streaks and score rows on a made-up
// log: an hour running on 14025 at one QSO a minute, then a few S&P QSOs.
func TestComputeRate(t *testing.T) {
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	var qs []*qso.QSO
	add := func(min int, khz float64, band string) {
		qs = append(qs, &qso.QSO{Time: start.Add(time.Duration(min) * time.Minute), FreqKHz: khz, Band: band})
	}
	for i := 0; i < 60; i++ {
		add(i, 14025+float64(i%3)*0.2, "20") // drifting a little stays one run
	}
	add(60, 14031, "20") // S&P: each one a new frequency
	add(62, 14040, "20")
	add(64, 7010, "40")
	add(66, 7012.5, "40")

	tot := RateTotals{Valid: 64, Points: 128, Mults: 40, HasMults: true}
	now := start.Add(66*time.Minute + 30*time.Second)
	r := ComputeRate(qs, now, tot)

	if r.Run != 60 || r.SP != 4 {
		t.Errorf("run %d, S&P %d; want 60, 4", r.Run, r.SP)
	}
	// 00:06:30–01:06:30 holds the QSOs from 00:07 on: 53 run + 4 S&P
	if r.Last60 != 57 || r.Last10Min != 7 || r.HourStart != 1 || r.ThisHour != 4 {
		t.Errorf("60 min %d, 10 min %d, hour %02dz %d", r.Last60, r.Last10Min, r.HourStart, r.ThisHour)
	}
	// last 10 QSOs: 00:54 … 01:06, 9 intervals in 12 minutes
	if !r.Has10 || r.Over10 != 45 || r.Has100 {
		t.Errorf("over 10 %v %.2f, over 100 %v", r.Has10, r.Over10, r.Has100)
	}
	// p = 2, M = 40: a QSO adds 80, a new mult 128 + 2·41 = 210
	if !r.HasValue || r.NextQSO != 80 || r.NextMult != 210 || r.MultInQSOs != 2.625 {
		t.Errorf("next QSO %v, next mult %v, mult = %v QSOs", r.NextQSO, r.NextMult, r.MultInQSOs)
	}

	want := []RateRow{
		{Label: "Past 60 min", Value: "57/h"},
		{Label: "Past 10 min", Value: "42/h"},
		{Label: "Over 10 QSOs", Value: "45/h"},
		{Label: "Over 100 QSOs", Value: "--"},
		{Label: "Hour 01z", Value: "4"},
		{Label: "Running", Value: "60", Group: true},
		{Label: "Search & pounce", Value: "4"},
		{Label: "Next QSO", Value: "+80", Group: true},
		{Label: "Next new mult", Value: "+210"},
		{Label: "Mult equals", Value: "2.6 QSOs"},
	}
	if got := r.Rows(); !slices.Equal(got, want) {
		t.Errorf("rows\n got %v\nwant %v", got, want)
	}
}

// TestRunStreaksPerStation checks that two stations logging in turn keep
// their own streaks, and that a long pause ends a run.
func TestRunStreaksPerStation(t *testing.T) {
	start := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var qs []*qso.QSO
	for i := 0; i < 4; i++ {
		at := start.Add(time.Duration(2*i) * time.Minute)
		qs = append(qs,
			&qso.QSO{Time: at, FreqKHz: 3510, Band: "80", OriginStnID: "RUN"},
			&qso.QSO{Time: at.Add(time.Minute), FreqKHz: 7000 + float64(10*i), Band: "40", OriginStnID: "MULT"})
	}
	// back on 3510 after 30 minutes: a new streak of 2, not a run
	qs = append(qs,
		&qso.QSO{Time: start.Add(36 * time.Minute), FreqKHz: 3510, Band: "80", OriginStnID: "RUN"},
		&qso.QSO{Time: start.Add(37 * time.Minute), FreqKHz: 3510, Band: "80", OriginStnID: "RUN"})
	if n := runStreaks(qs); n != 4 {
		t.Errorf("run QSOs %d, want 4", n)
	}
}

// TestComputeRateEdges covers an empty log, QSOs at the same second and
// a contest without multipliers.
func TestComputeRateEdges(t *testing.T) {
	start := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var qs []*qso.QSO
	for i := 0; i < 10; i++ {
		qs = append(qs, &qso.QSO{Time: start, FreqKHz: 14025, Band: "20"})
	}
	r := ComputeRate(qs, start.Add(time.Minute), RateTotals{Valid: 10, Points: 10})
	if r.Has10 || r.HasValue || len(r.Rows()) != 7 {
		t.Errorf("same-second QSOs: %+v", r)
	}
	if e := ComputeRate(nil, start, RateTotals{}); e.Last60 != 0 || e.Has10 || e.Rows()[4].Label != "Hour 12z" {
		t.Errorf("empty log: %+v", e)
	}
}
