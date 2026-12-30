package solar

import (
	"bytes"
	"cmp"
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/httpx"
)

// URL is N0NBH's solar-terrestrial XML feed.
const URL = "https://www.hamqsl.com/solarxml.php"

// The source updates every few hours: a reading is kept for MaxAge, and
// after a failed fetch the feed is not asked again for RetryAfter.
const (
	MaxAge     = time.Hour
	RetryAfter = 10 * time.Minute
)

// maxBody bounds the feed's answer.
const maxBody = 1 << 20

// Feed fetches readings and keeps the last one, in memory and in
// CachePath, so a window shows it at once and when the service cannot be
// reached. It asks the service only when asked for a reading. It is safe
// for concurrent use.
type Feed struct {
	URL       string       // default URL
	Client    *http.Client // default: 10 s timeout
	UserAgent string
	CachePath string // the last answer; "" keeps it in memory only

	once  sync.Once
	cache httpx.Cache[Report]
	now   func() time.Time
}

// Status is the reading on hand: OK when there is one, Fetched when it
// was read from the service, Err when the last attempt to refresh it
// failed (the older reading, if any, is still given).
type Status struct {
	Report  Report
	OK      bool
	Fetched time.Time
	Err     error
}

// Get returns the reading, asking the service when the one on hand is
// older than MaxAge (not more often than every RetryAfter after a
// failure).
func (f *Feed) Get(ctx context.Context) Status {
	f.once.Do(func() {
		f.cache = httpx.Cache[Report]{Name: "solar data", URL: cmp.Or(f.URL, URL),
			Request:   httpx.Request{Client: f.Client, UserAgent: f.UserAgent, Limit: maxBody},
			CachePath: f.CachePath, MaxAge: MaxAge, RetryAfter: RetryAfter, Now: f.now,
			Parse: func(data []byte, _ time.Time) (Report, error) { return Parse(bytes.NewReader(data)) }}
	})
	r, fetched, err := f.cache.Get(ctx)
	return Status{Report: r, OK: !fetched.IsZero(), Fetched: fetched, Err: err}
}
