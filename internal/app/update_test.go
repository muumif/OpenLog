package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/muumif/openlog/internal/export"
)

func TestCheckUpdate(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		fmt.Fprintf(w, `{"tag_name":"v99.0.0","html_url":"https://example.org/r"}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	m, err := NewManager(filepath.Join(dir, "settings.json"), filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.Settings().CheckUpdates {
		t.Error("update check is off by default")
	}
	m.updateURL = srv.URL
	ctx := context.Background()
	res, err := m.CheckUpdate(ctx, false)
	if err != nil || !res.Newer || res.Latest.Version != "99.0.0" || res.Current != export.ProgramVersion {
		t.Fatalf("got %+v, %v", res, err)
	}
	m.CheckUpdate(ctx, false) // kept for the run
	if asked != 1 {
		t.Errorf("asked %d times, want 1", asked)
	}
	m.CheckUpdate(ctx, true)
	if asked != 2 {
		t.Errorf("force: asked %d times, want 2", asked)
	}
}
