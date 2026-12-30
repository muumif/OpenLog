package audio

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

// TestDVKOverlap checks PTT around voice messages: keyed for a message,
// kept keyed when the next one starts before it ends (the first one's end
// must not unkey the second), and unkeyed once, after the last.
func TestDVKOverlap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in player is a shell script")
	}
	dir := t.TempDir()
	player := filepath.Join(dir, "play.sh")
	if err := os.WriteFile(player, []byte("#!/bin/sh\nsleep 0.3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"F1", "F2"} {
		if err := os.WriteFile(filepath.Join(dir, k+".wav"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var ptt []bool
	d := &DVK{Dir: dir, Player: player, PTT: func(on bool) error {
		mu.Lock()
		ptt = append(ptt, on)
		mu.Unlock()
		return nil
	}}
	got := func() []bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(ptt)
	}
	if err := d.Play("F1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := d.Play("F2"); err != nil { // F1 is cut off
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if p := got(); !slices.Equal(p, []bool{true, true}) {
		t.Fatalf("while F2 plays: PTT %v, want keyed twice and not unkeyed", p)
	}
	for deadline := time.Now().Add(3 * time.Second); len(got()) < 3; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("PTT not unkeyed after the last message")
		}
	}
	time.Sleep(50 * time.Millisecond)
	if p := got(); !slices.Equal(p, []bool{true, true, false}) {
		t.Errorf("PTT %v, want on, on, off", p)
	}

	d.Play("F1")
	d.Stop() // Esc
	for deadline := time.Now().Add(3 * time.Second); len(got()) < 5; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("Stop did not unkey: %v", got())
		}
	}
}
