package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/update"
)

// TestCheckUpdate checks the update check: on by default (also for a
// server.json written before the setting), kept for the run, announced
// once, and not asked at start when switched off.
func TestCheckUpdate(t *testing.T) {
	var asked atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		fmt.Fprint(w, `{"tag_name":"v99.0.0","html_url":"https://example.org/r"}`)
	}))
	defer gh.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "server.json")
	if err := os.WriteFile(cfgPath, []byte(`{"name":"Old","listen":":9888"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfgPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.Config().CheckUpdates {
		t.Error("update check is off for a server.json without check_updates")
	}
	s.SetUpdateURL(gh.URL)
	if _, ok := s.NewerRelease(); ok {
		t.Error("newer release before any check")
	}
	ev := s.Events.Subscribe()
	defer s.Events.Unsubscribe(ev)

	s.CheckUpdateAtStart()
	rel, ok := s.NewerRelease()
	if !ok || rel.Version != "99.0.0" || rel.URL != "https://example.org/r" {
		t.Fatalf("newer release %+v, %v", rel, ok)
	}
	if e := <-ev; e.Type != EventUpdate || e.Data.(update.Release).Version != "99.0.0" {
		t.Errorf("event %+v", e)
	}

	ctx := context.Background()
	res, err := s.CheckUpdate(ctx, false) // kept for the run
	if err != nil || !res.Newer || res.Current != export.ProgramVersion || asked.Load() != 1 {
		t.Fatalf("got %+v, %v after %d checks", res, err, asked.Load())
	}
	s.CheckUpdate(ctx, true)
	if asked.Load() != 2 {
		t.Errorf("force: asked %d times, want 2", asked.Load())
	}
	select {
	case e := <-ev:
		t.Errorf("the same release announced again: %+v", e)
	default:
	}

	cfg := s.Config()
	cfg.CheckUpdates = false
	if err := s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	s.updates.result = nil
	s.CheckUpdateAtStart()
	if asked.Load() != 2 {
		t.Error("checked at start with check_updates off")
	}
}
