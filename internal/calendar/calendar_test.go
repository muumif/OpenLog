package calendar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// feedXML is a made-up feed in the calendar's format.
const feedXML = `<?xml version="1.0" encoding="utf-8" ?>
<rss version="2.0">
<channel>
<title>Contest Calendar</title>
<lastBuildDate>Mon, 28 Dec 2026 00:00:00 +0000</lastBuildDate>
<item><title>Short Sprint</title><link>https://example.org/1</link><description>0100Z-0300Z, Dec 29</description></item>
<item><title>Evening Test</title><link>https://example.org/2</link><description>2300Z-0200Z, Dec 29</description></item>
<item><title>Weekend DX Contest</title><link>https://example.org/3</link><description>1200Z, Jan 2 to 2400Z, Jan 3</description></item>
<item><title>Two Part Contest</title><link>https://example.org/4</link><description>1800Z-1959Z, Dec 30 and 0600Z-0759Z, Dec 31</description></item>
<item><title>Earlier Contest</title><link>https://example.org/5</link><description>0000Z-0500Z, Dec 27</description></item>
<item><title>No Times</title><link>https://example.org/6</link><description>See rules</description></item>
</channel>
</rss>`

func utc(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.UTC)
}

func TestParse(t *testing.T) {
	evs, err := Parse(strings.NewReader(feedXML), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		title      string
		start, end time.Time
		length     time.Duration
	}{
		{"Short Sprint", utc(2026, 12, 29, 1, 0), utc(2026, 12, 29, 3, 0), 2 * time.Hour},
		{"Evening Test", utc(2026, 12, 29, 23, 0), utc(2026, 12, 30, 2, 0), 3 * time.Hour},                     // past midnight
		{"Weekend DX Contest", utc(2027, 1, 2, 12, 0), utc(2027, 1, 4, 0, 0), 36 * time.Hour},                  // next year; 2400Z
		{"Two Part Contest", utc(2026, 12, 30, 18, 0), utc(2026, 12, 31, 7, 59), 3*time.Hour + 58*time.Minute}, // parts added up
		{"Earlier Contest", utc(2026, 12, 27, 0, 0), utc(2026, 12, 27, 5, 0), 5 * time.Hour},
	}
	if len(evs) != len(want) {
		t.Fatalf("%d events, want %d (the one without times left out): %+v", len(evs), len(want), evs)
	}
	for i, w := range want {
		e := evs[i]
		if e.Title != w.title || !e.Start.Equal(w.start) || !e.End.Equal(w.end) || e.Length != w.length {
			t.Errorf("%d: %s %v–%v %v; want %s %v–%v %v", i, e.Title, e.Start, e.End, e.Length, w.title, w.start, w.end, w.length)
		}
	}
	if evs[0].Link != "https://example.org/1" {
		t.Errorf("link %q", evs[0].Link)
	}
}

func TestUpcoming(t *testing.T) {
	evs, _ := Parse(strings.NewReader(feedXML), time.Time{})
	now := utc(2026, 12, 29, 0, 30)
	var got []string
	for _, e := range Upcoming(evs, now, 2*time.Hour) {
		got = append(got, e.Title)
	}
	// Short Sprint is exactly 2 hours, Earlier Contest is over.
	if want := "Evening Test,Two Part Contest,Weekend DX Contest"; strings.Join(got, ",") != want {
		t.Errorf("upcoming %v, want %s", got, want)
	}
	if !evs[1].Running(utc(2026, 12, 30, 1, 0)) || evs[1].Running(utc(2026, 12, 30, 2, 0)) {
		t.Error("Running wrong at the end of the contest")
	}
}

func TestFeedCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte(feedXML))
	}))
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "calendar.rss")
	now := utc(2026, 12, 28, 12, 0)
	f := &Feed{URL: srv.URL, CachePath: cache, now: func() time.Time { return now }}
	if st := f.Get(context.Background()); !st.OK || st.Err != nil || len(st.Events) != 5 {
		t.Fatalf("first get: %+v", st)
	}
	f.Get(context.Background())
	if hits != 1 {
		t.Errorf("%d fetches, want 1 (kept for MaxAge)", hits)
	}
	// A new run reads the saved answer without asking the site.
	g := &Feed{URL: srv.URL, CachePath: cache, now: func() time.Time { return now }}
	srv.Close()
	if st := g.Get(context.Background()); !st.OK || len(st.Events) != 5 {
		t.Errorf("from cache: %+v", st)
	}
}
