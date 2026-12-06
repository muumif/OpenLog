package stats

import (
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

func TestRateAndOffTime(t *testing.T) {
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	var qs []*qso.QSO
	for i := 0; i < 60; i++ { // one QSO per minute for an hour
		qs = append(qs, &qso.QSO{Time: start.Add(time.Duration(i) * time.Minute), Band: "20", Operator: "A"})
	}
	qs = append(qs, &qso.QSO{Time: start.Add(3 * time.Hour), Band: "40", Operator: "B"})
	off := ComputeOffTime(qs, time.Time{}, time.Time{}, time.Hour)
	if len(off.Breaks) != 1 || off.Off != 3*time.Hour-59*time.Minute {
		t.Errorf("offtime %+v", off)
	}
	if bc := BandChanges(qs)[""]; len(bc) != 1 {
		t.Errorf("band changes %v", bc)
	}
	ops := ByOperator(qs)
	if ops[0].Operator != "A" || ops[0].Best60 != 60 {
		t.Errorf("ops %+v", ops)
	}
}
