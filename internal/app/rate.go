package app

import (
	"time"

	"github.com/muumif/openlog/internal/stats"
)

// Rate returns the Rate window at time now: rates over the whole log, the
// run / S&P split and what the next QSO or multiplier adds to the score.
func (s *Session) Rate(now time.Time) stats.Rate {
	s.mu.Lock()
	qs := append(s.qsos[:0:0], s.qsos...)
	s.scoredLocked()
	sum := s.engine().Summary()
	hasMults := len(s.engine().Rules.Mults) > 0
	s.mu.Unlock()
	t := sum.Total
	tot := stats.RateTotals{
		Valid:    t.QSOs,
		Points:   t.Points,
		Mults:    t.MultTotal(),
		HasMults: hasMults,
	}
	return stats.ComputeRate(qs, now, tot)
}
