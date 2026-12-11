package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/stats"
)

// ContestClock is where a station stands in the contest period: the
// time to the start or the end, and its operating time against the
// contest's limit.
type ContestClock struct {
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Now          time.Time     `json:"now"`
	MaxOperating time.Duration `json:"max_operating"` // for the station's category; 0 for no limit
	Operated     time.Duration `json:"operated"`      // since the start, less breaks of MIN_OFF_TIME or more
	Off          time.Duration `json:"off"`
}

// Started reports whether the contest has begun at Now.
func (c ContestClock) Started() bool { return !c.Now.Before(c.Start) }

// Over reports whether the contest has ended at Now.
func (c ContestClock) Over() bool { return !c.Now.Before(c.End) }

// clockStart is one CONTEST_START entry: a weekday (-1 for any day) and
// minutes after midnight UTC.
type clockStart struct {
	day time.Weekday
	min int
}

var dayNames = map[string]time.Weekday{"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6}

// parseStarts reads CONTEST_START ("SAT 00:00;10:00").
func parseStarts(list []string) []clockStart {
	var out []clockStart
	for _, v := range list {
		f := strings.Fields(strings.ToUpper(v))
		day := time.Weekday(-1)
		if len(f) == 2 {
			d, ok := dayNames[f[0]]
			if !ok {
				continue
			}
			day, f = d, f[1:]
		}
		if len(f) != 1 {
			continue
		}
		t, err := time.Parse("15:04", f[0])
		if err != nil {
			continue
		}
		out = append(out, clockStart{day, t.Hour()*60 + t.Minute()})
	}
	return out
}

// lastStart is the latest start at or before t; ok is false without one
// in the week before.
func lastStart(starts []clockStart, t time.Time) (best time.Time, ok bool) {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	for back := 0; back <= 7; back++ {
		d := day.AddDate(0, 0, -back)
		for _, s := range starts {
			at := d.Add(time.Duration(s.min) * time.Minute)
			if (s.day < 0 || d.Weekday() == s.day) && !at.After(t) && (!ok || at.After(best)) {
				best, ok = at, true
			}
		}
	}
	return best, ok
}

// nextStart is the earliest start after t.
func nextStart(starts []clockStart, t time.Time) (best time.Time, ok bool) {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	for ahead := 0; ahead <= 7; ahead++ {
		d := day.AddDate(0, 0, ahead)
		for _, s := range starts {
			at := d.Add(time.Duration(s.min) * time.Minute)
			if (s.day < 0 || d.Weekday() == s.day) && at.After(t) && (!ok || at.Before(best)) {
				best, ok = at, true
			}
		}
	}
	return best, ok
}

// HasClock reports whether the contest's start and length are known
// (schedule, or periods), so a contest clock can be shown.
func (s *Session) HasClock() bool {
	return s.contestLength() > 0 && (len(s.Def.List("CONTEST_START")) > 0 || s.Rules.Periods.Auto)
}

// contestLength is CONTEST_LENGTH, or for period contests without it
// the periods together.
func (s *Session) contestLength() time.Duration {
	if m := s.Def.Int("CONTEST_LENGTH", 0); m > 0 {
		return time.Duration(m) * time.Minute
	}
	if p := s.Rules.Periods; p.Auto && p.Number > 0 {
		return time.Duration(p.Number*p.LengthMin) * time.Minute
	}
	return 0
}

// maxOperating is OPERATING_TIME_MAX for the station's operator category
// ("SINGLE-OP:2160;MULTI-OP:2400", or ALL for everyone); 0 for none.
func (s *Session) maxOperating() time.Duration {
	cat := strings.ToUpper(s.Station().Category)
	if cat == "" {
		cat = "SINGLE-OP"
	}
	limit := time.Duration(0)
	for _, v := range s.Def.List("OPERATING_TIME_MAX") {
		c, m, _ := strings.Cut(v, ":")
		n, err := strconv.Atoi(m)
		if err != nil {
			continue
		}
		if c == cat {
			return time.Duration(n) * time.Minute
		}
		if c == "ALL" {
			limit = time.Duration(n) * time.Minute
		}
	}
	return limit
}

// Clock is the contest clock at now. The contest is the one the log's
// first QSO falls in; before the first QSO, the one under way at now or
// starting within a day. ok is false when the contest's start or length
// is not known, or before the first QSO with no contest near.
func (s *Session) Clock(now time.Time) (ContestClock, bool) {
	length := s.contestLength()
	if length <= 0 {
		return ContestClock{}, false
	}
	now = now.UTC()
	s.mu.Lock()
	earliest := s.earliestLocked()
	starts := parseStarts(s.Def.List("CONTEST_START"))
	p := s.Rules.Periods
	var start time.Time
	switch {
	case len(starts) == 0 && !p.Auto:
		s.mu.Unlock()
		return ContestClock{}, false
	case len(starts) == 0 && p.FirstHour < 0: // a local-time start: from the first QSO
		if earliest.IsZero() {
			s.mu.Unlock()
			return ContestClock{}, false
		}
		start = s.contestStart(earliest, earliest)
	default:
		if len(starts) == 0 {
			starts = []clockStart{{-1, p.FirstHour * 60}}
		}
		ref := earliest
		if ref.IsZero() {
			ref = now
		}
		var ok bool
		start, ok = lastStart(starts, ref)
		if earliest.IsZero() && (!ok || !now.Before(start.Add(length))) {
			start, ok = nextStart(starts, now)
			ok = ok && start.Sub(now) <= 24*time.Hour
		}
		if !ok {
			s.mu.Unlock()
			return ContestClock{}, false
		}
	}
	end := start.Add(length)
	until := now
	if until.After(end) {
		until = end
	}
	var in []*qso.QSO
	for _, q := range s.qsos {
		if !q.XQSO && !q.Time.Before(start) && !q.Time.After(until) {
			in = append(in, q)
		}
	}
	s.mu.Unlock()

	c := ContestClock{Start: start, End: end, Now: now, MaxOperating: s.maxOperating()}
	if until.After(start) {
		minOff := time.Duration(s.Def.Int("MIN_OFF_TIME", 60)) * time.Minute
		if off := stats.ComputeOffTime(in, start, until, minOff); len(in) > 0 {
			c.Operated, c.Off = off.Operating, off.Off
		} else if gap := until.Sub(start); gap >= minOff {
			c.Off = gap // nothing logged yet: off time once it is long enough
		} else {
			c.Operated = gap
		}
	}
	return c, true
}

// Clock is the contest clock now.
func (st *Station) Clock(now time.Time) (ContestClock, bool) { return st.Session.Clock(now) }
