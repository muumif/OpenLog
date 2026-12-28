package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
)

// Spotted is a spot of the station's own call, the data of EventOwnSpot:
// the spot and what to tell the operator of it.
type Spotted struct {
	Spot cluster.Spot `json:"spot"`
	// Note is the status line for it, "" when it is not worth telling:
	// our own self-spot, an old spot (a server's backlog on joining), or a
	// skimmer's soon after another skimmer's on the band.
	Note string `json:"note,omitempty"`
}

const (
	// spottedFresh is how old a spot may be and still be told.
	spottedFresh = 15 * time.Minute
	// skimmerNoteGap is how long after a skimmer spot of us on a band
	// further skimmer spots there are not told: a CQ brings dozens.
	skimmerNoteGap = 10 * time.Minute
)

// ownSpot handles a spot from a cluster or the network server: a spot of
// our call is kept for the world map and published as EventOwnSpot.
func (st *Station) ownSpot(sp cluster.Spot, now time.Time) {
	call := st.Session.Station().Call
	if call == "" || !strings.EqualFold(sp.Call, call) {
		return
	}
	st.addOwnSpot(sp)
	st.Session.Events.Publish(EventOwnSpot, st.spotted(sp, call, now))
}

// spotted works out what to tell of a spot of our call.
func (st *Station) spotted(sp cluster.Spot, call string, now time.Time) Spotted {
	out := Spotted{Spot: sp}
	spotter, _, _ := strings.Cut(sp.Spotter, "-") // skimmers: DK8NE-#, nodes: OH6BG-1
	at := sp.Time
	if at.IsZero() {
		at = now
	}
	if strings.EqualFold(spotter, call) || now.Sub(at) > spottedFresh {
		return out
	}
	if sp.Skimmer {
		b, _ := band.FromKHz(sp.FreqKHz)
		st.mu.Lock()
		last, seen := st.skimmerNoted[b.Name]
		if seen && now.Sub(last) < skimmerNoteGap {
			st.mu.Unlock()
			return out
		}
		if st.skimmerNoted == nil {
			st.skimmerNoted = map[string]time.Time{}
		}
		st.skimmerNoted[b.Name] = now
		st.mu.Unlock()
		out.Note = fmt.Sprintf("Spotted by skimmer %s on %.1f", sp.Spotter, sp.FreqKHz)
		if sp.SNR > 0 {
			out.Note += fmt.Sprintf(", %d dB", sp.SNR)
		}
		return out
	}
	out.Note = fmt.Sprintf("Spotted by %s on %.1f at %s", sp.Spotter, sp.FreqKHz, at.UTC().Format("15:04Z"))
	if c := strings.TrimSpace(sp.Comment); c != "" {
		out.Note += ": " + c
	}
	return out
}
