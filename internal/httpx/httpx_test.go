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
