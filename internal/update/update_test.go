package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/muumif/openlog/internal/httpx"
)

func TestNewer(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"1.0.1", "1.0.0", true},
		{"v1.1.0", "1.0.9", true},
		{"2.0.0", "1.99.99", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.1", false},
		{"1.10.0", "1.9.0", true}, // numeric, not text
		{"1.0.0", "1.0.0-rc1", true},
		{"1.0.0-rc1", "1.0.0", false},
		{"1.0.0-rc2", "1.0.0-rc1", true},
		{"1.0.0+build5", "1.0.0", false},
		{"nightly", "1.0.0", false},
		{"1.0.0", "dev", true},
		{"1.0", "0.9.0", false},
	}
	for _, tt := range tests {
		if got := Newer(tt.a, tt.b); got != tt.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestCheck(t *testing.T) {
	answer := `{"tag_name":"v1.2.0","html_url":"https://example.org/r/1.2.0","body":"Fixes","published_at":"2026-12-01T10:00:00Z"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "OpenLog/1.0.0" {
			t.Errorf("user agent %q", r.UserAgent())
		}
		switch r.URL.Path {
		case "/latest":
			io.WriteString(w, answer)
		case "/bad":
			io.WriteString(w, `{"tag_name":"latest"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Checker{URL: srv.URL + "/latest", Request: httpx.Request{UserAgent: "OpenLog/1.0.0"}}

	res, err := c.Check(context.Background(), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Newer || res.Latest.Version != "1.2.0" || res.Latest.URL != "https://example.org/r/1.2.0" ||
		res.Latest.Notes != "Fixes" || res.Latest.Published.IsZero() || res.Current != "1.0.0" {
		t.Errorf("got %+v", res)
	}
	if res, err := c.Check(context.Background(), "1.2.0"); err != nil || res.Newer {
		t.Errorf("same version: %+v, %v", res, err)
	}

	c.URL = srv.URL + "/bad"
	if _, err := c.Check(context.Background(), "1.0.0"); err == nil {
		t.Error("tag that is not a version: no error")
	}
	c.URL = srv.URL + "/missing"
	if _, err := c.Check(context.Background(), "1.0.0"); !errors.Is(err, ErrNoRelease) {
		t.Errorf("no release: %v", err)
	}
}
