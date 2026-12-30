package app

import "sync"

// Event types published on a session's Bus, in Event.Type.
const (
	EventQSO         = "qso"          // a QSO was logged (Data: *qso.QSO)
	EventDelete      = "delete"       // a QSO was deleted (Data: its id)
	EventRescore     = "rescore"      // the log was re-scored
	EventRadio       = "radio"        // radio state (Data: RadioStatus)
	EventSpot        = "spot"         // a band map spot (Data: *cluster.Entry)
	EventOwnSpot     = "ownspot"      // a spot of our own call (Data: cluster.Spot)
	EventClusterLine = "cluster_line" // a line from the cluster node (Data: string)
	EventNetwork     = "network"      // a network message (Data: network.Message)
	EventWarning     = "warning"      // a device or service problem (Data: string)
	EventRecorder    = "recorder"     // the recorder started, stopped or failed (Data: audio.RecorderState)
	EventCW          = "cw"           // the CW being sent and how much of it is keyed (Data: CWSent)
	EventFocus       = "focus"        // the keyboard, transmit or receive focus moved (Data: so2r.Focus)
)

// Event is published to UI subscribers.
type Event struct {
	Type string `json:"type"` // one of the Event* constants
	Data any    `json:"data"`
}

// Bus fans events out to subscribers; slow subscribers drop events.
type Bus struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// Subscribe registers a new subscriber.
func (b *Bus) Subscribe() chan Event {
	ch := make(chan Event, 256)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[chan Event]struct{}{}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

// Unsubscribe removes and closes a subscriber.
func (b *Bus) Unsubscribe(ch chan Event) {
	b.mu.Lock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
	b.mu.Unlock()
}

// Publish sends an event to all subscribers.
func (b *Bus) Publish(typ string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- Event{Type: typ, Data: data}:
		default:
		}
	}
}
