package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/calendar"
)

// TestCalendarEntries checks that the chooser gets the contests longer
// than two hours that have not ended, matched to their definitions.
func TestCalendarEntries(t *testing.T) {
	data := loadData(t)
	m, err := NewManager(filepath.Join(t.TempDir(), "settings.json"), data.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.Settings().ContestCalendar {
		t.Error("contest_calendar should default to on")
	}
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	ev := func(title string, start time.Time, hours int) calendar.Event {
		d := time.Duration(hours) * time.Hour
		return calendar.Event{Title: title, Start: start, End: start.Add(d), Length: d}
	}
	now := at(19, 15)
	got := m.calendarEntries([]calendar.Event{
		ev("SP DX Contest", at(20, 12), 24),
		ev("Weekly Sprint", at(19, 20), 1),  // too short
		ev("Two Hour Test", at(19, 20), 2),  // not longer than 2 hours
		ev("Past Contest", at(18, 0), 12),   // over
		ev("9A DX Contest", at(19, 14), 24), // on now
		ev("Club Party", at(21, 8), 6),      // no definition
	}, now)
	want := []struct {
		title, id string
		running   bool
	}{{"9A DX Contest", "9adx", true}, {"SP DX Contest", "spdx", false}, {"Club Party", "", false}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].Title != w.title || got[i].ContestID != w.id || got[i].Running != w.running {
			t.Errorf("%d: %s %q running %v; want %s %q %v", i, got[i].Title, got[i].ContestID, got[i].Running, w.title, w.id, w.running)
		}
	}
}
