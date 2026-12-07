package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/muumif/openlog/internal/calendar"
	"github.com/muumif/openlog/internal/export"
)

// CalendarCacheName is the last contest calendar answer, beside the
// settings file.
const CalendarCacheName = "calendar.rss"

// CalendarMinLength: the chooser lists only contests longer than this,
// leaving out the hour-long weekly sprints.
const CalendarMinLength = 2 * time.Hour

// CalendarEntry is a coming contest from the contest calendar.
type CalendarEntry struct {
	calendar.Event
	// ContestID is the definition the title names ("" when there is
	// none), for starting a log for it.
	ContestID string
	Running   bool // on now
}

// Calendar is the contest calendar feed (WA7BNM Contest Calendar),
// shared by all logs. It asks the site only when the chooser lists the
// contests, at most every calendar.MaxAge, and keeps the last answer in
// CalendarCacheName.
func (m *Manager) Calendar() *calendar.Feed {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cal == nil {
		m.cal = &calendar.Feed{
			UserAgent: export.UserAgent,
			CachePath: filepath.Join(filepath.Dir(m.SettingsPath), CalendarCacheName),
		}
	}
	return m.cal
}

// UpcomingContests are the calendar's contests longer than
// CalendarMinLength that have not ended, by start time, each with the
// definition it names. The error is the last failed refresh; the older
// calendar, if any, is still given.
func (m *Manager) UpcomingContests(ctx context.Context) ([]CalendarEntry, error) {
	st := m.Calendar().Get(ctx)
	return m.calendarEntries(st.Events, time.Now()), st.Err
}

// calendarEntries filters events and matches them to definitions.
func (m *Manager) calendarEntries(events []calendar.Event, now time.Time) []CalendarEntry {
	data, _ := m.Data()
	var out []CalendarEntry
	for _, e := range calendar.Upcoming(events, now, CalendarMinLength) {
		c := CalendarEntry{Event: e, Running: e.Running(now)}
		if data != nil && data.Contests != nil {
			if d := data.Contests.MatchTitle(e.Title); d != nil {
				c.ContestID = d.ID
			}
		}
		out = append(out, c)
	}
	return out
}
