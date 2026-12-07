package calendar

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/httpx"
)

// URL is the WA7BNM Contest Calendar's RSS feed (the coming week).
const URL = "https://www.contestcalendar.com/calendar.rss"

// The calendar changes a few times a day: the feed is kept for MaxAge,
// and after a failed fetch not asked again for RetryAfter.
const (
	MaxAge     = 6 * time.Hour
	RetryAfter = 10 * time.Minute
)

// maxBody bounds the feed's answer.
const maxBody = 2 << 20

// Feed fetches the calendar and keeps the last answer, in memory and in
// CachePath, so the list shows at once and when the site cannot be
// reached. It asks the site only when asked for the events. It is safe
// for concurrent use.
type Feed struct {
	URL       string       // default URL
	Client    *http.Client // default: 10 s timeout
	UserAgent string
	CachePath string // the last answer; "" keeps it in memory only

	mu      sync.Mutex
	loaded  bool
	events  []Event
	fetched time.Time // when events were fetched
	tried   time.Time // last fetch attempt
	err     error     // of the last attempt
	now     func() time.Time
}

// Status is the calendar on hand: OK when there is one, Fetched when it
// was read from the site, Err when the last attempt to refresh it failed
// (the older calendar, if any, is still given).
type Status struct {
	Events  []Event
	OK      bool
	Fetched time.Time
	Err     error
}

// Get returns the calendar, asking the site when the one on hand is
// older than MaxAge (not more often than every RetryAfter after a
// failure).
func (f *Feed) Get(ctx context.Context) Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clock()
	f.loadLocked(now)
	stale := f.fetched.IsZero() || now.Sub(f.fetched) >= MaxAge
	if stale && (f.err == nil || now.Sub(f.tried) >= RetryAfter) {
		f.tried = now
		f.err = f.fetchLocked(ctx, now)
	}
	return Status{Events: append([]Event(nil), f.events...), OK: !f.fetched.IsZero(), Fetched: f.fetched, Err: f.err}
}

func (f *Feed) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// loadLocked reads the saved answer once; its file time is when it was
// fetched.
func (f *Feed) loadLocked(now time.Time) {
	if f.loaded || f.CachePath == "" {
		return
	}
	f.loaded = true
	data, err := os.ReadFile(f.CachePath)
	if err != nil {
		return
	}
	evs, err := Parse(bytes.NewReader(data), now)
	if st, serr := os.Stat(f.CachePath); err == nil && serr == nil {
		f.events, f.fetched = evs, st.ModTime()
	}
}

func (f *Feed) fetchLocked(ctx context.Context, now time.Time) error {
	url := f.URL
	if url == "" {
		url = URL
	}
	data, err := httpx.Request{Client: f.Client, UserAgent: f.UserAgent, Limit: maxBody}.Get(ctx, url)
	if err != nil {
		return fmt.Errorf("contest calendar: %w", err)
	}
	evs, err := Parse(bytes.NewReader(data), now)
	if err != nil {
		return err
	}
	f.events, f.fetched = evs, now
	if f.CachePath != "" {
		fsutil.WriteFileAt(f.CachePath, data, 0o644, now) // a failure only loses it for the next start
	}
	return nil
}
