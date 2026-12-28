package app

import (
	"path/filepath"
	"testing"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/keyer"
	"github.com/muumif/openlog/internal/scoring"
)

// trackingKeyer is a keyer.Tracker whose progress the test reports.
type trackingKeyer struct {
	sent   []string
	onSent func(int)
}

func (k *trackingKeyer) Send(text string) error { k.sent = append(k.sent, text); return nil }
func (k *trackingKeyer) Abort() error           { return nil }
func (k *trackingKeyer) SetSpeed(int) error     { return nil }
func (k *trackingKeyer) Speed() int             { return 28 }
func (k *trackingKeyer) Busy() bool             { return false }
func (k *trackingKeyer) Close() error           { return nil }
func (k *trackingKeyer) OnSent(fn func(int))    { k.onSent = fn }

// cwEvents collects the "cw" events published so far.
func cwEvents(ch chan Event) []CWSent {
	var out []CWSent
	for {
		select {
		case ev := <-ch:
			if c, ok := ev.Data.(CWSent); ok && ev.Type == EventCW {
				out = append(out, c)
			}
		default:
			return out
		}
	}
}

// TestCWSent: function key messages are published as the CW line as the
// keyer reports them keyed; a message queued while one is being sent is
// added to the line, one queued after all are keyed starts a new line.
// Esc clears the line, and without ShowSent or with CAT keying there is
// none.
func TestCWSent(t *testing.T) {
	data := loadData(t)
	s, err := NewLog(data, filepath.Join(t.TempDir(), "cw.opl"), "CQWW", scoring.Station{Call: "ES2MU"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := StartStation(s, config.Defaults())
	defer st.Close()
	k := &trackingKeyer{}
	st.Keyer = k
	st.trackKeyer(config.Defaults().Keyer)
	ch := s.Events.Subscribe()
	defer s.Events.Unsubscribe(ch)

	e := Entry{Call: "DL1ABC", FreqKHz: 14025, Mode: "CW"}
	if _, err := st.SendMessage("1", e); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendMessage("2", e); err != nil {
		t.Fatal(err)
	}
	first, second := keyer.Plain(k.sent[0]), keyer.Plain(k.sent[1])
	line := first + " " + second
	got := cwEvents(ch)
	if len(got) != 2 || got[0] != (CWSent{Text: first}) || got[1] != (CWSent{Text: line}) {
		t.Fatalf("after sending: %+v, want %q, then %q, from the start", got, first, line)
	}
	k.onSent(2)
	k.onSent(len(first)) // the rest of the first and 2 of the second
	want := []CWSent{{line, 2}, {line, len(first) + 1 + 2}}
	if got := cwEvents(ch); len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("progress %+v, want %+v", got, want)
	}
	k.onSent(len(second) - 2) // all keyed
	if got := cwEvents(ch); len(got) != 1 || got[0] != (CWSent{line, len([]rune(line))}) {
		t.Errorf("all keyed: %+v", got)
	}
	st.SendMessage("4", e) // after the line is done: a new one
	if got := cwEvents(ch); len(got) != 1 || got[0] != (CWSent{Text: keyer.Plain(k.sent[2])}) {
		t.Errorf("a message after the line was keyed: %+v, want a new line", got)
	}
	st.Abort()
	if got := cwEvents(ch); len(got) != 1 || got[0] != (CWSent{}) {
		t.Errorf("Esc: %+v, want the line cleared", got)
	}
	k.onSent(1) // a late report after Esc changes nothing
	if got := cwEvents(ch); len(got) != 0 {
		t.Errorf("after Esc: %+v", got)
	}

	off := StartStation(s, config.Defaults())
	defer off.Close()
	off.Keyer = &trackingKeyer{}
	cfg := config.Defaults().Keyer
	cfg.ShowSent = false
	off.trackKeyer(cfg)
	off.SendMessage("1", e)
	if got := cwEvents(ch); len(got) != 0 {
		t.Errorf("ShowSent off: %+v", got)
	}
	if _, ok := any(keyer.NewCATKeyer(nil, 28)).(keyer.Tracker); ok {
		t.Error("the CAT keyer cannot know what the radio has sent")
	}
}
