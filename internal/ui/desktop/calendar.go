package desktop

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/calendar"
)

// calendarWait bounds the wait for the contest calendar.
const calendarWait = 15 * time.Second

// ---- log chooser: contest calendar ----

// calendarCard lists the coming contests from the contest calendar. A
// contest OpenLog has a definition for starts a log for it; the
// info button opens the calendar's page for the contest.
type calendarCard struct {
	c       *chooser
	list    *fyne.Container
	content fyne.CanvasObject
}

func newCalendarCard(c *chooser) *calendarCard {
	cc := &calendarCard{c: c, list: container.NewVBox()}
	cc.note("Reading the contest calendar…")
	source := widget.NewRichTextFromMarkdown("From the [WA7BNM Contest Calendar](https://www.contestcalendar.com)")
	cc.content = Panel("Contest calendar", fmt.Sprintf("Contests longer than %d hours, coming days (UTC)", int(app.CalendarMinLength.Hours())),
		container.NewBorder(nil, source, nil, nil, container.NewVScroll(cc.list)))
	return cc
}

// load fetches the calendar in the background.
func (cc *calendarCard) load() {
	fetch := cc.c.u.upcoming
	cc.c.u.runTask(func() {
		ctx, cancel := context.WithTimeout(context.Background(), calendarWait)
		defer cancel()
		entries, err := fetch(ctx)
		fyne.Do(func() { cc.set(entries, err) })
	})
}

func (cc *calendarCard) note(text string) {
	l := widget.NewLabel(text)
	l.Importance = widget.LowImportance
	l.Wrapping = fyne.TextWrapWord
	cc.list.Add(l)
}

// set shows the contests; err is shown only when there are none.
func (cc *calendarCard) set(entries []app.CalendarEntry, err error) {
	cc.list.RemoveAll()
	switch {
	case len(entries) == 0 && err != nil:
		cc.note("The contest calendar could not be read: " + err.Error())
	case len(entries) == 0:
		cc.note("No contests in the calendar for the coming days.")
	}
	for _, e := range entries {
		cc.list.Add(cc.row(e))
	}
	cc.list.Refresh()
	cc.content.Refresh()
}

// row is one contest: when, how long, the title.
func (cc *calendarCard) row(e app.CalendarEntry) fyne.CanvasObject {
	text := calendarText(e.Event, e.Running)
	open := func() {
		// Only web pages: the link comes from the feed.
		if u, err := url.Parse(e.Link); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
			_ = cc.c.u.App.OpenURL(u)
		}
	}
	main := widget.NewButtonWithIcon(text, theme.CalendarIcon(), open)
	if e.ContestID != "" {
		id := e.ContestID
		main = widget.NewButtonWithIcon(text, theme.DocumentCreateIcon(), func() { cc.c.newLog.Start(id) })
	}
	main.Alignment = widget.ButtonAlignLeading
	main.Importance = widget.LowImportance
	if e.Running {
		main.Importance = widget.HighImportance
	}
	info := widget.NewButtonWithIcon("", theme.InfoIcon(), open)
	info.Importance = widget.LowImportance
	return container.NewBorder(nil, nil, nil, info, main)
}

// calendarText is a contest's line: "Sat 12 Dec 1200Z  36 h  Title", or
// "On now until Sun 1559Z" while it runs.
func calendarText(e calendar.Event, running bool) string {
	when := e.Start.UTC().Format("Mon 02 Jan 1504Z")
	if running {
		when = "On now until " + e.End.UTC().Format("Mon 1504Z")
	}
	return fmt.Sprintf("%s   %d h   %s", when, int(math.Round(e.Length.Hours())), e.Title)
}
