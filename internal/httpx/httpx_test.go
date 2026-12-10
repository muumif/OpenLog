package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			io.WriteString(w, r.UserAgent()+strings.Repeat("x", 100))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	data, err := Request{UserAgent: "OpenLog/1", Limit: 12}.Get(context.Background(), srv.URL+"/ok")
	if err != nil || string(data) != "OpenLog/1xxx" {
		t.Errorf("got %q, %v", data, err)
	}
	_, err = Request{}.Get(context.Background(), srv.URL+"/missing")
	var se *StatusError
	if !errors.As(err, &se) || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing page: %v", err)
	}
}

func TestPostForm(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Method != http.MethodPost || r.PostForm.Get("xml") != "<a/>" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	if _, err := (Request{}).PostForm(context.Background(), srv.URL, url.Values{"xml": {"<a/>"}}); err != nil {
		t.Error(err)
	}
	if _, err := (Request{}).PostForm(context.Background(), srv.URL, url.Values{}); err == nil {
		t.Error("400 answer accepted")
	}
}

func TestGetIfChanged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` || r.Header.Get("If-Modified-Since") == "Wed, 09 Dec 2026 00:05:04 GMT" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Wed, 09 Dec 2026 00:05:04 GMT")
		w.Header().Set("Cache-Control", "public, max-age=21600, stale-while-revalidate=21600")
		io.WriteString(w, "body")
	}))
	defer srv.Close()
	ctx := context.Background()
	f, err := Request{}.GetIfChanged(ctx, srv.URL, Validators{})
	if err != nil || f.NotModified || string(f.Data) != "body" || f.Validators.ETag != `"v1"` || f.MaxAge != 6*time.Hour {
		t.Fatalf("first: %+v %v", f, err)
	}
	for _, have := range []Validators{{ETag: `"v1"`}, {LastModified: "Wed, 09 Dec 2026 00:05:04 GMT"}} {
		f, err = Request{}.GetIfChanged(ctx, srv.URL, have)
		if err != nil || !f.NotModified || f.Data != nil || f.Validators != have {
			t.Errorf("with %+v: %+v %v", have, f, err)
		}
	}
}

func TestMaxAge(t *testing.T) {
	for cc, want := range map[string]time.Duration{
		"":                            0,
		"public, max-age=3600":        time.Hour,
		"max-age=60, no-cache":        0,
		`Max-Age="120"`:               2 * time.Minute,
		"no-store":                    0,
		"stale-while-revalidate=3600": 0,
	} {
		if got := MaxAge(http.Header{"Cache-Control": {cc}}); got != want {
			t.Errorf("%q: %v, want %v", cc, got, want)
		}
	}
}
