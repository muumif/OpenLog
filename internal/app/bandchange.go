package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/qso"
)

// BandChangeRule is a contest's limit on a station's band changes
// (band_changes): the 10-minute rule and changes per clock hour.
type BandChangeRule struct {
	MinTime     time.Duration // stay this long on a band, from the first QSO there
	PerHour     int           // changes allowed per clock hour; 0: no limit
	RunningOnly bool          // only while running
	Categories  []string      // the operator categories it is for; all when empty
}

// BandChangeRule returns the contest's band change rule, if it has one.
func (s *Session) BandChangeRule() (BandChangeRule, bool) {
	d := s.Def
	r := BandChangeRule{
		MinTime:     time.Duration(d.Int("BAND_CHANGE_MIN_TIME", 0)) * time.Minute,
		PerHour:     d.Int("BAND_CHANGE_PER_HOUR", 0),
		RunningOnly: d.Bool("BAND_CHANGE_RUNNING_ONLY", false),
		Categories:  d.List("BAND_CHANGE_CATEGORIES"),
	}
	return r, r.MinTime > 0 || r.PerHour > 0
}

// BandChangeState is where a station stands under the band change rule.
type BandChangeState struct {
	MinTime time.Duration `json:"min_time"` // the rule's time on a band (10-minute rule); 0 for none
	PerHour int           `json:"per_hour"` // changes allowed per clock hour; 0 for no limit
	Band    string        `json:"band"`     // the band of the station's last QSO; "" before the first
	Since   time.Time     `json:"since"`    // its first QSO on Band since it changed to it
	Until   time.Time     `json:"until"`    // when the band may change again (Since + MinTime)
	Changes int           `json:"changes"`  // band changes in the clock hour of now
	Now     time.Time     `json:"now"`
}

// Wait is how long the station must stay on its band; 0 when it may change.
func (b BandChangeState) Wait() time.Duration {
	if b.Band == "" || b.MinTime == 0 {
		return 0
	}
	return max(0, b.Until.Sub(b.Now))
}

// Warning says what a QSO on band now would break: "" when it is the same
// band, or the station may change.
func (b BandChangeState) Warning(bandName string) string {
	if bandName == "" || b.Band == "" || bandName == b.Band {
		return ""
	}
	if w := b.Wait(); w > 0 {
		return fmt.Sprintf("%d-minute rule: stay on %s m %s more", int(b.MinTime.Minutes()), b.Band, clockDuration(w))
	}
	if b.PerHour > 0 && b.Changes >= b.PerHour {
		return fmt.Sprintf("band changes: %d this hour already, the most allowed", b.Changes)
	}
	return ""
}

// clockDuration is d as m:ss, rounded up to the second.
func clockDuration(d time.Duration) string {
	sec := int((d + time.Second - 1) / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// BandChanges reports this station's standing under the contest's band
// change rule at now. ok is false when the contest has none or it is not
// for this station: another operator category, or the rule is for run
// stations and running is false. Only the QSOs this station logged count
// (in multi-op, not the other stations'); X-QSOs do not.
func (s *Session) BandChanges(now time.Time, running bool) (BandChangeState, bool) {
	r, ok := s.BandChangeRule()
	if !ok || r.RunningOnly && !running {
		return BandChangeState{}, false
	}
	if len(r.Categories) > 0 && !slices.Contains(r.Categories, strings.ToUpper(s.Station().Category)) {
		return BandChangeState{}, false
	}
	s.mu.Lock()
	own := make([]*qso.QSO, 0, len(s.qsos))
	for _, q := range s.qsos {
		if q.OriginStnID == s.StationID && !q.XQSO && !q.Time.After(now) {
			own = append(own, q)
		}
	}
	s.mu.Unlock()
	slices.SortStableFunc(own, func(a, b *qso.QSO) int { return a.Time.Compare(b.Time) })

	st := BandChangeState{MinTime: r.MinTime, PerHour: r.PerHour, Now: now}
	hour := now.UTC().Truncate(time.Hour)
	for _, q := range own {
		if q.Band == st.Band {
			continue
		}
		if st.Band != "" && q.Time.UTC().Truncate(time.Hour).Equal(hour) {
			st.Changes++
		}
		st.Band, st.Since = q.Band, q.Time
	}
	st.Until = st.Since.Add(r.MinTime)
	return st, true
}

// BandChanges is this station's standing under the band change rule now
// (Session.BandChanges, with radio n's run or S&P mode).
func (st *Station) BandChanges(now time.Time, n int) (BandChangeState, bool) {
	return st.Session.BandChanges(now, st.Running(n))
}

// BandChangeWarning says what logging e now would break under the band
// change rule, or "".
func (st *Station) BandChangeWarning(e Entry) string {
	b, ok := st.BandChanges(time.Now(), e.Radio)
	if !ok {
		return ""
	}
	name := e.Band
	if name == "" {
		if bb, found := band.FromKHz(st.entryFreq(e).FreqKHz); found {
			name = bb.Name
		}
	}
	return b.Warning(name)
}
