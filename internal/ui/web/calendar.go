package web

import (
	"context"
	"math"
	"net/http"
	"time"
)

// calendarEntry is one coming contest for the chooser.
type calendarEntry struct {
	Title   string    `json:"title"`
	Link    string    `json:"link"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Hours   int       `json:"hours"`
	Running bool      `json:"running"`
	Contest string    `json:"contest,omitempty"` // definition ID to start a log with
}

// calendarAnswer is the contest calendar for the chooser.
type calendarAnswer struct {
	Enabled bool            `json:"enabled"` // the contest_calendar setting
	Entries []calendarEntry `json:"entries"`
	Error   string          `json:"error,omitempty"`
}

// calendarList lists the coming contests (Manager.UpcomingContests)
// when the contest_calendar setting is on.
func (sh *Shell) calendarList(w http.ResponseWriter, r *http.Request) {
	a := calendarAnswer{Entries: []calendarEntry{}}
	if !sh.Manager.Settings().ContestCalendar {
		writeJSON(w, a)
		return
	}
	a.Enabled = true
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	entries, err := sh.Manager.UpcomingContests(ctx)
	if err != nil {
		a.Error = err.Error()
	}
	for _, e := range entries {
		a.Entries = append(a.Entries, calendarEntry{Title: e.Title, Link: e.Link, Start: e.Start, End: e.End,
			Hours: int(math.Round(e.Length.Hours())), Running: e.Running, Contest: e.ContestID})
	}
	writeJSON(w, a)
}
