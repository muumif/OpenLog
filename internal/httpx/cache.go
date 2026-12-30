package httpx

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/fsutil"
)

// Cache fetches a service's answer only when asked for it and keeps the
// last one, parsed, in memory and in CachePath, so a window shows it at
// once and when the service cannot be reached. It is safe for concurrent
// use. The solar data and the contest calendar are feeds of this kind.
type Cache[T any] struct {
	Name      string  // the service, for errors ("solar data")
	URL       string  // what is fetched
	Request   Request // client, user agent and size limit of the fetch
	CachePath string  // the last answer; "" keeps it in memory only
	// MaxAge is how long an answer is kept before it is asked for again;
	// after a failed fetch the service is not asked again for RetryAfter.
	MaxAge, RetryAfter time.Duration
	// Parse reads an answer; now is the time it is read at.
	Parse func(data []byte, now time.Time) (T, error)
	// Now is the clock (default time.Now; tests set it).
	Now func() time.Time

	mu      sync.Mutex
	loaded  bool
	value   T
	fetched time.Time // when value was fetched; zero when there is none
	tried   time.Time // last fetch attempt
	err     error     // of the last attempt
}

// Get returns the answer on hand, asking the service when it is older
// than MaxAge (not more often than every RetryAfter after a failure).
// fetched is when the answer was fetched, zero when there is none; err is
// the last failed attempt to refresh it (the older answer, if any, is
// still given).
func (c *Cache[T]) Get(ctx context.Context) (value T, fetched time.Time, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	c.loadLocked(now)
	stale := c.fetched.IsZero() || now.Sub(c.fetched) >= c.MaxAge
	if stale && (c.err == nil || now.Sub(c.tried) >= c.RetryAfter) {
		c.tried = now
		c.err = c.fetchLocked(ctx, now)
	}
	return c.value, c.fetched, c.err
}

// loadLocked reads the saved answer once; its file time is when it was
// fetched.
func (c *Cache[T]) loadLocked(now time.Time) {
	if c.loaded || c.CachePath == "" {
		return
	}
	c.loaded = true
	data, err := os.ReadFile(c.CachePath)
	if err != nil {
		return
	}
	v, err := c.Parse(data, now)
	if st, serr := os.Stat(c.CachePath); err == nil && serr == nil {
		c.value, c.fetched = v, st.ModTime()
	}
}

func (c *Cache[T]) fetchLocked(ctx context.Context, now time.Time) error {
	data, err := c.Request.Get(ctx, c.URL)
	if err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	v, err := c.Parse(data, now)
	if err != nil {
		return err
	}
	c.value, c.fetched = v, now
	if c.CachePath != "" {
		fsutil.WriteFileAt(c.CachePath, data, 0o644, now) // a failure only loses it for the next start
	}
	return nil
}
