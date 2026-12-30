package calendar

import (
	"bytes"
	"cmp"
	"context"
	"net/http"
	"sync"
	"time"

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

	once  sync.Once
	cache httpx.Cache[[]Event]
	now   func() time.Time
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
	f.once.Do(func() {
		f.cache = httpx.Cache[[]Event]{Name: "contest calendar", URL: cmp.Or(f.URL, URL),
			Request:   httpx.Request{Client: f.Client, UserAgent: f.UserAgent, Limit: maxBody},
			CachePath: f.CachePath, MaxAge: MaxAge, RetryAfter: RetryAfter, Now: f.now,
			Parse: func(data []byte, now time.Time) ([]Event, error) { return Parse(bytes.NewReader(data), now) }}
	})
	evs, fetched, err := f.cache.Get(ctx)
	return Status{Events: append([]Event(nil), evs...), OK: !fetched.IsZero(), Fetched: fetched, Err: err}
}
