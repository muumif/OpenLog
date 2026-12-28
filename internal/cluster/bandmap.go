package cluster

import (
	"math"
	"slices"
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
	StatusOwn                   // our own call: a spot of us
)

// Evaluator classifies a spot (dupe / mult / new) using the scoring engine.
type Evaluator func(call string, freqKHz float64) Status

// Entry is a spot in the band map.
type Entry struct {
	Spot
	Band   string
	Mode   string // mode group (SpotMode), "" if unknown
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
	Merge   float64    // kHz tolerance for "same frequency"
	hide    ModeFilter // modes left out of Band, All, Nearest and Next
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
	e.Mode = SpotMode(s)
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

// SetFilter sets the mode groups the band map leaves out. Their spots
// are kept, so they come back when the filter lets them through again.
func (m *BandMap) SetFilter(hide ModeFilter) {
	m.mu.Lock()
	m.hide = CleanModes(hide)
	m.mu.Unlock()
}

// Filter is the mode groups the band map leaves out.
func (m *BandMap) Filter() ModeFilter {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append(ModeFilter{}, m.hide...)
}

// SortBy selects band map list ordering.
type SortBy int

// Sort orders. Ties go by frequency.
const (
	ByFrequency SortBy = iota // lowest first
	ByAge                     // newest spot first
	ByCall                    // alphabetical
	ByValue                   // new multipliers, needed, dupes, then invalid
	ByMode                    // CW, phone, RTTY, digital, unknown
	BySpots                   // most often spotted first
)

// SortOrders are the orders a band map offers, in menu order.
var SortOrders = []SortBy{ByFrequency, ByAge, ByValue, ByCall, ByMode, BySpots}

// String is the order's name as settings keep it.
func (o SortBy) String() string {
	switch o {
	case ByAge:
		return "time"
	case ByCall:
		return "call"
	case ByValue:
		return "mult"
	case ByMode:
		return "mode"
	case BySpots:
		return "spots"
	}
	return "freq"
}

// Label is the order's name in a menu.
func (o SortBy) Label() string {
	switch o {
	case ByAge:
		return "Time (newest first)"
	case ByCall:
		return "Callsign"
	case ByValue:
		return "Multipliers first"
	case ByMode:
		return "Mode"
	case BySpots:
		return "Times spotted"
	}
	return "Frequency"
}

// ParseSort is the order with the name s (SortBy.String); anything else
// is ByFrequency.
func ParseSort(s string) SortBy {
	for _, o := range SortOrders {
		if o.String() == s {
			return o
		}
	}
	return ByFrequency
}

// valueRank orders statuses for ByValue.
var valueRank = map[Status]int{StatusMult: 0, StatusNew: 1, StatusDupe: 2, StatusInvalid: 3, StatusOwn: 4}

// modeRank orders mode groups for ByMode; unknown last.
func modeRank(mode string) int {
	if i := slices.Index(Modes, mode); i >= 0 {
		return i
	}
	return len(Modes)
}

// Sort orders entries in place.
func Sort(es []Entry, order SortBy) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		switch order {
		case ByAge:
			if !a.Time.Equal(b.Time) {
				return a.Time.After(b.Time)
			}
		case ByCall:
			if a.Call != b.Call {
				return a.Call < b.Call
			}
		case ByValue:
			if ra, rb := valueRank[a.Status], valueRank[b.Status]; ra != rb {
				return ra < rb
			}
		case ByMode:
			if ra, rb := modeRank(a.Mode), modeRank(b.Mode); ra != rb {
				return ra < rb
			}
		case BySpots:
			if a.Count != b.Count {
				return a.Count > b.Count
			}
		}
		return a.FreqKHz < b.FreqKHz
	})
}

// GroupByMode puts sorted entries in the band map's mode sections (Modes'
// order, unknown last), keeping their order within each.
func GroupByMode(es []Entry) {
	slices.SortStableFunc(es, func(a, b Entry) int { return modeRank(a.Mode) - modeRank(b.Mode) })
}

// SectionTitle is the heading of a mode group's section in the band map.
func SectionTitle(mode string) string {
	switch mode {
	case ModeCW:
		return "CW"
	case ModePhone:
		return "SSB"
	case ModeRTTY:
		return "RTTY"
	case ModeDigital:
		return "Digital"
	}
	return "Other"
}

// Band returns the entries on a band that the filter lets through.
func (m *BandMap) Band(name string, order SortBy) []Entry {
	m.mu.Lock()
	var out []Entry
	for _, e := range m.entries {
		if e.Band == name && m.hide.Pass(e.Mode) {
			out = append(out, *e)
		}
	}
	m.mu.Unlock()
	Sort(out, order)
	return out
}

// All returns every entry the filter lets through, ordered by frequency.
func (m *BandMap) All() []Entry {
	m.mu.Lock()
	out := make([]Entry, 0, len(m.entries))
	for _, e := range m.entries {
		if m.hide.Pass(e.Mode) {
			out = append(out, *e)
		}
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
