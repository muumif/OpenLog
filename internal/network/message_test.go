package network

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// TestWireNote checks that a QSO's note travels, counts as a change of the
// contact, and is left out of the message when empty.
func TestWireNote(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 15, 30, 0, time.UTC)
	q := &qso.QSO{GUID: "g1", Call: "W1AW", Band: "20", FreqKHz: 14025, Mode: "CW", Note: "QSL via bureau", NoteBy: "RUN1", NoteTime: at}
	w := ToWire(q)
	if got := w.QSO(); got.Note != q.Note || got.NoteBy != "RUN1" || !got.NoteTime.Equal(at) {
		t.Errorf("note after the wire %q by %q at %v", got.Note, got.NoteBy, got.NoteTime)
	}
	later := *q
	later.NoteTime = at.Add(time.Second)
	if w.SameContact(ToWire(&later)) {
		t.Error("a note written at another time is the same contact")
	}
	plain := *q
	plain.Note, plain.NoteBy, plain.NoteTime = "", "", time.Time{}
	if w.SameContact(ToWire(&plain)) {
		t.Error("a QSO with a note is the same contact as one without")
	}
	b, err := json.Marshal(ToWire(&plain))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"note`) {
		t.Errorf("empty note sent: %s", b)
	}
}

// TestPartners checks who sees a station's typing: the station whose
// radio it follows and those following its radio, nobody else.
func TestPartners(t *testing.T) {
	list := []StationInfo{
		{ID: "RUN1"},
		{ID: "RUN2", RadioFrom: "RUN1"},
		{ID: "MULT", RadioFrom: "RUN1"},
		{ID: "SPOT", RadioFrom: "MULT"},
		{ID: "ALONE"},
	}
	for _, tc := range []struct {
		self string
		want string
	}{
		{"RUN1", "MULT RUN2"},
		{"RUN2", "RUN1"},
		{"MULT", "RUN1 SPOT"},
		{"SPOT", "MULT"},
		{"ALONE", ""},
		{"GONE", ""},
	} {
		if got := strings.Join(Partners(tc.self, list), " "); got != tc.want {
			t.Errorf("Partners(%s) = %q, want %q", tc.self, got, tc.want)
		}
	}
}

// TestChatText checks the chat lines the station and server windows show.
func TestChatText(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 15, 30, 0, time.FixedZone("CET", 3600))
	got := ChatText([]ChatMsg{{Time: at, From: "RUN1", Text: "QRV 20m"}, {Time: at, From: "MULT", To: "RUN1", Text: "ok"}})
	if want := "09:15 RUN1: QRV 20m\n09:15 MULT→RUN1: ok"; got != want {
		t.Errorf("chat text %q, want %q", got, want)
	}
	if ChatText(nil) != "" {
		t.Error("no messages gave text")
	}
}
