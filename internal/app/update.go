package app

import (
	"context"

	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/update"
)

// CheckUpdate asks whether a newer OpenLog release is published. The
// answer is kept for the rest of the run, so front ends can ask at start
// and again when shown; force asks GitHub again (Help → Check for
// updates). Whether to check at start is the CheckUpdates setting; this
// method checks whenever it is called.
func (m *Manager) CheckUpdate(ctx context.Context, force bool) (update.Result, error) {
	m.mu.Lock()
	if m.update != nil && !force {
		res := *m.update
		m.mu.Unlock()
		return res, nil
	}
	c := update.Checker{URL: m.updateURL, Request: httpx.Request{UserAgent: export.UserAgent}}
	m.mu.Unlock()
	res, err := c.Check(ctx, export.ProgramVersion)
	if err != nil {
		return res, err
	}
	m.mu.Lock()
	m.update = &res
	m.mu.Unlock()
	return res, nil
}
