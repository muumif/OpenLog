package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/calendar"
	"github.com/muumif/openlog/internal/config"
)

// TestChooserCalendar lists coming contests on the chooser; one OpenLog
// has a definition for picks it in the New log card.
func TestChooserCalendar(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.UpdateSettings(func(s *config.Settings) { s.LogDir = dir })

	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))

	start := time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC)
	ev := func(title string, s time.Time, h int) calendar.Event {
		d := time.Duration(h) * time.Hour
		return calendar.Event{Title: title, Link: "https://example.org/" + title, Start: s, End: s.Add(d), Length: d}
	}
	entries := []app.CalendarEntry{
		{Event: ev("9A DX Contest", start, 24), ContestID: "9adx", Running: true},
		{Event: ev("Club Party", start.Add(30*time.Hour), 6)},
	}
	u.upcoming = func(context.Context) ([]app.CalendarEntry, error) { return entries, nil }

	u.showChooser()
	cc := u.chooser.calendar
	if cc == nil {
		t.Fatal("no calendar card")
	}
	var rows []*widget.Button
	for _, o := range cc.list.Objects {
		b := o.(*fyne.Container).Objects[0].(*widget.Button)
		rows = append(rows, b)
	}
	if len(rows) != 2 || !strings.HasPrefix(rows[0].Text, "On now until Sun 1400Z   24 h   9A DX Contest") ||
		rows[1].Text != "Sun 20 Dec 2000Z   6 h   Club Party" {
		var texts []string
		for _, b := range rows {
			texts = append(texts, b.Text)
		}
		t.Fatalf("rows %q", texts)
	}
	screenshot(t, u, "chooser-calendar.png")
	n := u.chooser.newLog
	test.Tap(rows[0])
	if n.Selected() != "9adx" || n.dialog == nil {
		t.Errorf("tapping the 9A DX Contest started %q (dialog %v)", n.Selected(), n.dialog != nil)
	}
	screenshot(t, u, "newlog-contest.png")
	n.closeDialog()

	// A failure without a calendar on hand says so.
	u.upcoming = func(context.Context) ([]app.CalendarEntry, error) { return nil, errors.New("no network") }
	u.showChooser()
	if l, ok := u.chooser.calendar.list.Objects[0].(*widget.Label); !ok || !strings.Contains(l.Text, "no network") {
		t.Errorf("error not shown: %v", u.chooser.calendar.list.Objects)
	}

	// The setting turns it off.
	m.UpdateSettings(func(s *config.Settings) { s.ContestCalendar = false })
	u.showChooser()
	if u.chooser.calendar != nil {
		t.Error("calendar shown with the setting off")
	}
}
