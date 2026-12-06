package prefill

import (
	"testing"

	"github.com/muumif/openlog/internal/contest"
)

func TestWarnings(t *testing.T) {
	ws := []Warning{{Mode: contest.MustPattern("CW"), From: 3560, To: 4000, Message: "outside"}}
	if _, ok := Check(ws, "CW", 3700); !ok {
		t.Error("expected warning")
	}
	if _, ok := Check(ws, "SSB", 3700); ok {
		t.Error("unexpected warning")
	}
}
