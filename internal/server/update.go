package server

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/update"
)

// EventUpdate tells the front ends that a newer OpenLog release is out
// (Data: update.Release).
const EventUpdate = "update"

// updateTimeout bounds one update check.
const updateTimeout = 20 * time.Second

// updates is the server's update check: the answer is kept for the run.
type updates struct {
	mu     sync.Mutex
	url    string          // releases API address; "" is update.LatestURL (tests)
	result *update.Result  // the last answer, nil before the first
	newer  *update.Release // a newer release found, or nil
}

// CheckUpdate asks GitHub whether a newer OpenLog release is published.
// The answer is kept for the rest of the run; force asks again (the
// Check for updates button). A newer release is published as
// EventUpdate. Whether to check at start is the check_updates setting
// (CheckUpdateAtStart); this method checks whenever it is called.
func (s *Server) CheckUpdate(ctx context.Context, force bool) (update.Result, error) {
	u := &s.updates
	u.mu.Lock()
	if u.result != nil && !force {
		res := *u.result
		u.mu.Unlock()
		return res, nil
	}
	c := update.Checker{URL: u.url, Request: httpx.Request{UserAgent: export.UserAgent}}
	u.mu.Unlock()
	res, err := c.Check(ctx, export.ProgramVersion)
	if err != nil {
		return res, err
	}
	u.mu.Lock()
	u.result = &res
	announce := res.Newer && (u.newer == nil || u.newer.Version != res.Latest.Version)
	if res.Newer {
		rel := res.Latest
		u.newer = &rel
	}
	u.mu.Unlock()
	if announce {
		s.Events.Publish(EventUpdate, res.Latest)
	}
	return res, nil
}

// CheckUpdateAtStart checks for a newer release when the check_updates
// setting is on, and writes it to the program's log. Both server
// programs call it in the background at start; a failure (offline) is
// only logged.
func (s *Server) CheckUpdateAtStart() {
	if !s.Config().CheckUpdates {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	res, err := s.CheckUpdate(ctx, false)
	switch {
	case err != nil:
		log.Print("openlog-server: ", err)
	case res.Newer:
		log.Printf("openlog-server: %s %s is available (this is %s): %s", export.ProgramName, res.Latest.Version, res.Current, res.Latest.URL)
	}
}

// NewerRelease is the newer release the update check found, if any.
func (s *Server) NewerRelease() (update.Release, bool) {
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	if s.updates.newer == nil {
		return update.Release{}, false
	}
	return *s.updates.newer, true
}

// SetUpdateURL sets the releases API address the update check asks
// instead of GitHub's (tests).
func (s *Server) SetUpdateURL(u string) {
	s.updates.mu.Lock()
	s.updates.url = u
	s.updates.mu.Unlock()
}
