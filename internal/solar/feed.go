package solar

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

	mu      sync.Mutex
	loaded  bool
	report  Report
	fetched time.Time // when report was fetched
	tried   time.Time // last fetch attempt
	err     error     // of the last attempt
	now     func() time.Time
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
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clock()
	f.loadLocked()
	stale := f.fetched.IsZero() || now.Sub(f.fetched) >= MaxAge
	if stale && (f.err == nil || now.Sub(f.tried) >= RetryAfter) {
		f.tried = now
		f.err = f.fetchLocked(ctx, now)
	}
	return Status{Report: f.report, OK: !f.fetched.IsZero(), Fetched: f.fetched, Err: f.err}
}

func (f *Feed) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// loadLocked reads the saved answer once; its file time is when it was
// fetched.
func (f *Feed) loadLocked() {
	if f.loaded || f.CachePath == "" {
		return
	}
	f.loaded = true
	data, err := os.ReadFile(f.CachePath)
	if err != nil {
		return
	}
	r, err := Parse(bytes.NewReader(data))
	if st, serr := os.Stat(f.CachePath); err == nil && serr == nil {
		f.report, f.fetched = r, st.ModTime()
	}
}

func (f *Feed) fetchLocked(ctx context.Context, now time.Time) error {
	url := f.URL
	if url == "" {
		url = URL
	}
	data, err := httpx.Request{Client: f.Client, UserAgent: f.UserAgent, Limit: maxBody}.Get(ctx, url)
	if err != nil {
		return fmt.Errorf("solar data: %w", err)
	}
	r, err := Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	f.report, f.fetched = r, now
	f.save(data, now)
	return nil
}

// save writes the answer to CachePath, dated when it was fetched; a
// failure only loses it for the next start.
func (f *Feed) save(data []byte, at time.Time) {
	if f.CachePath == "" {
		return
	}
	fsutil.WriteFileAt(f.CachePath, data, 0o644, at)
}
