// Package calendar reads the WA7BNM Contest Calendar's RSS feed
// (contestcalendar.com): the contests of the coming days, with their
// times, which the log chooser lists.
package calendar

import (
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Event is one contest in the calendar.
type Event struct {
	Title string
	Link  string // the calendar's page for the contest
	// Start and End are the first and last moment of the contest (UTC);
	// a contest in several parts runs from the first part's start to the
	// last part's end.
	Start, End time.Time
	// Length is the operating time: the parts added up.
	Length time.Duration
}

// Running reports whether the contest is on at t.
func (e Event) Running(t time.Time) bool { return !t.Before(e.Start) && t.Before(e.End) }

type rss struct {
	Channel struct {
		LastBuild string `xml:"lastBuildDate"`
		Items     []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
		} `xml:"item"`
	} `xml:"channel"`
}

// Parse reads the feed. Its dates have no year: it is taken from the
// feed's build date (ref when the feed has none), so a January contest in
// a December feed falls in the next year. Items whose times cannot be
// read are left out.
func Parse(r io.Reader, ref time.Time) ([]Event, error) {
	var doc rss
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return nil, fmt.Errorf("contest calendar: %w", err)
	}
	if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(doc.Channel.LastBuild)); err == nil {
		ref = t
	}
	var out []Event
	for _, it := range doc.Channel.Items {
		e, ok := parseTimes(strings.TrimSpace(it.Description), ref)
		if !ok {
			continue
		}
		e.Title, e.Link = strings.TrimSpace(it.Title), strings.TrimSpace(it.Link)
		out = append(out, e)
	}
	return out, nil
}

// The calendar writes a contest's times as "0100Z-0300Z, Dec 8" (one
// day; the end may be after midnight) or "1200Z, Dec 12 to 2400Z, Dec 13",
// several parts joined by "and" or ";".
var (
	sameDay  = regexp.MustCompile(`^(\d{4})Z\s*-\s*(\d{4})Z,\s*([A-Za-z]{3})[a-z]*\.?\s+(\d{1,2})$`)
	twoDays  = regexp.MustCompile(`^(\d{4})Z,\s*([A-Za-z]{3})[a-z]*\.?\s+(\d{1,2})\s+to\s+(\d{4})Z,\s*([A-Za-z]{3})[a-z]*\.?\s+(\d{1,2})$`)
	partsSep = regexp.MustCompile(`\s*(?:;|\band\b)\s*`)
)

func parseTimes(s string, ref time.Time) (Event, bool) {
	var e Event
	parts := partsSep.Split(s, -1)
	for _, p := range parts {
		var start, end time.Time
		var ok bool
		if m := sameDay.FindStringSubmatch(p); m != nil {
			day, dok := date(m[3], m[4], ref)
			s, ok1 := at(day, m[1])
			t, ok2 := at(day, m[2])
			start, end, ok = s, t, dok && ok1 && ok2
			if ok && !end.After(start) {
				end = end.AddDate(0, 0, 1) // past midnight
			}
		} else if m := twoDays.FindStringSubmatch(p); m != nil {
			d1, ok1 := date(m[2], m[3], ref)
			d2, ok2 := date(m[5], m[6], ref)
			s, ok3 := at(d1, m[1])
			t, ok4 := at(d2, m[4])
			start, end, ok = s, t, ok1 && ok2 && ok3 && ok4 && t.After(s)
		}
		if !ok {
			return Event{}, false
		}
		if e.Start.IsZero() || start.Before(e.Start) {
			e.Start = start
		}
		if end.After(e.End) {
			e.End = end
		}
		e.Length += end.Sub(start)
	}
	return e, len(parts) > 0
}

// date is month and day in the year that puts it nearest ref.
func date(month, day string, ref time.Time) (time.Time, bool) {
	m, err := time.Parse("Jan", strings.ToUpper(month[:1])+strings.ToLower(month[1:3]))
	d, derr := strconv.Atoi(day)
	if err != nil || derr != nil || d < 1 || d > 31 {
		return time.Time{}, false
	}
	t := time.Date(ref.Year(), m.Month(), d, 0, 0, 0, 0, time.UTC)
	switch half := 183 * 24 * time.Hour; {
	case t.Sub(ref) > half:
		t = t.AddDate(-1, 0, 0)
	case ref.Sub(t) > half:
		t = t.AddDate(1, 0, 0)
	}
	return t, true
}

// at is hhmm on day; 2400 is the end of the day.
func at(day time.Time, hhmm string) (time.Time, bool) {
	h, _ := strconv.Atoi(hhmm[:2])
	m, _ := strconv.Atoi(hhmm[2:])
	if h > 24 || m > 59 || (h == 24 && m != 0) {
		return time.Time{}, false
	}
	return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute), true
}

// Upcoming are the events longer than min that have not ended at now,
// by start time.
func Upcoming(events []Event, now time.Time, min time.Duration) []Event {
	var out []Event
	for _, e := range events {
		if e.Length > min && e.End.After(now) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}
