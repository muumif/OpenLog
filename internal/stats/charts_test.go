package stats

import (
	"reflect"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

func TestHourlyChart(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 10, 28, h, m, 0, 0, time.UTC) }
	qsos := []*qso.QSO{
		{Call: "A", Band: "20", Mode: "CW", Time: at(10, 5), Calc: qso.Calc{Points: 3, MultKey: 3}},
		{Call: "B", Band: "40", Mode: "CW", Time: at(10, 30), Calc: qso.Calc{Points: 1}},
		{Call: "A", Band: "20", Mode: "CW", Time: at(10, 40), Calc: qso.Calc{Dupe: true}},
		{Call: "C", Band: "20", Mode: "SSB", Time: at(12, 1), Calc: qso.Calc{Points: 2, MultKey: 1}},
	}
	c := HourlyChart(qsos, QSOsWithDupes, Filter{}, true, false, Sources{})
	if len(c.Hours) != 3 || !reflect.DeepEqual(c.Series, []string{"40", "20"}) {
		t.Fatalf("hours %v series %v", c.Hours, c.Series)
	}
	if want := [][]float64{{1, 2}, {0, 0}, {0, 1}}; !reflect.DeepEqual(c.Values, want) {
		t.Errorf("QSOs by band %v, want %v", c.Values, want)
	}
	c = HourlyChart(qsos, Multipliers, Filter{}, false, true, Sources{})
	if want := [][]float64{{2}, {2}, {3}}; !reflect.DeepEqual(c.Values, want) {
		t.Errorf("cumulative mults %v, want %v", c.Values, want)
	}
	c = HourlyChart(qsos, QSOsWithoutDupes, Filter{Mode: "CW"}, false, false, Sources{})
	if want := [][]float64{{2}, {0}, {0}}; !reflect.DeepEqual(c.Values, want) {
		t.Errorf("CW QSOs without dupes %v, want %v", c.Values, want)
	}
	score := func(t time.Time) float64 { return float64(t.Hour()) } // 1 point per hour
	c = HourlyChart(qsos, Score, Filter{}, true, false, Sources{ScoreAt: score})
	if want := [][]float64{{1}, {1}, {1}}; len(c.Series) != 1 || !reflect.DeepEqual(c.Values, want) {
		t.Errorf("score per hour %v, want %v", c.Values, want)
	}

	ops := ByOperatorBand([]*qso.QSO{{Operator: "ES2MU", Band: "80"}, {Operator: "ES2MU", Band: "40"}, {Operator: "ES1TP", Band: "80"}})
	if len(ops) != 2 || ops[0].Operator != "ES2MU" || ops[0].Total != 2 || ops[0].Bands["80"] != 1 {
		t.Errorf("operators %+v", ops)
	}
	az := AzimuthSectors(qsos, 30, func(q *qso.QSO) (float64, bool) {
		return map[string]float64{"A": 359.8, "B": 95, "C": 31}[q.Call], true
	})
	if az[0] != 1 || az[3] != 1 || az[1] != 1 {
		t.Errorf("azimuth sectors %v", az)
	}
}
