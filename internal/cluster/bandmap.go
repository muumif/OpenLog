package cluster

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/band"
)

// Status of a spotted station relative to the log.
type Status int

// Spot statuses shown with different colours in the band map.
const (
	StatusNew     Status = iota // needed QSO
	StatusMult                  // needed QSO and new multiplier
	StatusDupe                  // already worked
	StatusInvalid               // cannot be worked in this contest
)

// Evaluator classifies a spot (dupe / mult / new) using the scoring engine.
type Evaluator func(call string, freqKHz float64) Status

// Entry is a spot in the band map.
type Entry struct {
	Spot
	Band   string
	Status Status
	Count  int // number of times spotted
}

// BandMap keeps the current spots per band, merging repeats and aging out old ones.
type BandMap struct {
	mu      sync.Mutex
	entries map[string]*Entry // key band|call
	MaxAge  time.Duration
	Eval    Evaluator
	OwnCall string
	Merge   float64 // kHz tolerance for "same frequency"
}

// NewBandMap creates a band map with the given spot lifetime.
func NewBandMap(maxAge time.Duration, eval Evaluator) *BandMap {
	return &BandMap{entries: map[string]*Entry{}, MaxAge: maxAge, Eval: eval, Merge: 0.3}
}

// Add inserts or refreshes a spot; it returns the resulting entry.
func (m *BandMap) Add(s Spot) *Entry {
	b, ok := band.FromKHz(s.FreqKHz)
	if !ok {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := b.Name + "|" + strings.ToUpper(s.Call)
	e := m.entries[key]
	if e == nil {
		e = &Entry{Band: b.Name}
		m.entries[key] = e
	}
	e.Spot = s
	e.Count++
	if m.Eval != nil {
		e.Status = m.Eval(s.Call, s.FreqKHz)
	}
	return e
}

// Remove deletes a call from a band (e.g. after it is worked or busted).
func (m *BandMap) Remove(bandName, call string) {
	m.mu.Lock()
	delete(m.entries, bandName+"|"+strings.ToUpper(call))
	m.mu.Unlock()
}

// Refresh re-evaluates statuses (after QSOs are logged) and drops aged
// spots. The spots are evaluated without holding the lock, so readers of
// the band map do not wait for the scoring engine.
func (m *BandMap) Refresh(now time.Time) {
	type item struct {
		key, call string
		khz       float64
		status    Status
	}
	m.mu.Lock()
	items := make([]item, 0, len(m.entries))
	for k, e := range m.entries {
		if m.MaxAge > 0 && now.Sub(e.Time) > m.MaxAge {
			delete(m.entries, k)
			continue
		}
		items = append(items, item{key: k, call: e.Call, khz: e.FreqKHz})
	}
	eval := m.Eval
	m.mu.Unlock()
	if eval == nil {
		return
	}
	for i := range items {
		items[i].status = eval(items[i].call, items[i].khz)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range items {
		// Skip entries removed or re-spotted elsewhere meanwhile.
		if e := m.entries[it.key]; e != nil && e.Call == it.call && e.FreqKHz == it.khz {
			e.Status = it.status
		}
	}
}

// SortBy selects band map list ordering.
type SortBy int

// Sort orders.
const (
	ByFrequency SortBy = iota
	ByAge
	ByCall
)

// Band returns entries on a band.
func (m *BandMap) Band(name string, order SortBy) []Entry {
	m.mu.Lock()
	var out []Entry
	for _, e := range m.entries {
		if e.Band == name {
			out = append(out, *e)
		}
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		switch order {
		case ByAge:
			return out[i].Time.After(out[j].Time)
		case ByCall:
			return out[i].Call < out[j].Call
		}
		return out[i].FreqKHz < out[j].FreqKHz
	})
	return out
}

// All returns every entry ordered by frequency.
func (m *BandMap) All() []Entry {
	m.mu.Lock()
	out := make([]Entry, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, *e)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].FreqKHz < out[j].FreqKHz })
	return out
}

// Nearest returns the spot closest to freqKHz on its band within tol kHz.
func (m *BandMap) Nearest(freqKHz, tol float64) (Entry, bool) {
	best, dist := Entry{}, math.Inf(1)
	for _, e := range m.All() {
		if d := math.Abs(e.FreqKHz - freqKHz); d < dist && d <= tol {
			best, dist = e, d
		}
	}
	return best, !math.IsInf(dist, 1)
}

// Next returns the next spot above (up=true) or below freqKHz with the given minimum status priority.
func (m *BandMap) Next(freqKHz float64, up bool, onlyNeeded bool) (Entry, bool) {
	b, ok := band.FromKHz(freqKHz)
	if !ok {
		return Entry{}, false
	}
	list := m.Band(b.Name, ByFrequency)
	if !up {
		for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
			list[i], list[j] = list[j], list[i]
		}
	}
	for _, e := range list {
		if onlyNeeded && e.Status >= StatusDupe {
			continue
		}
		if (up && e.FreqKHz > freqKHz+m.Merge) || (!up && e.FreqKHz < freqKHz-m.Merge) {
			return e, true
		}
	}
	return Entry{}, false
}
