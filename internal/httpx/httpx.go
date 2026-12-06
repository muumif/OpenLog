// Package httpx holds the HTTP requests OpenLog's online services
// (reference data, solar data, callsign lookup, live score) share.
package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Request describes a request to a service.
type Request struct {
	// Client sends the request; nil means a client with Timeout.
	Client *http.Client
	// Timeout bounds a request sent with the default client (default 10 s).
	Timeout time.Duration
	// UserAgent is sent when set.
	UserAgent string
	// Limit is the most bytes of the answer read (default 1 MiB).
	Limit int64
}

// StatusError is an answer other than 200 OK (Get) or 2xx (PostForm).
type StatusError struct {
	Host   string
	Status string
}

func (e *StatusError) Error() string { return e.Host + " answered " + e.Status }

// Get fetches rawURL and returns the answer's body.
func (r Request) Get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return r.do(req, func(code int) bool { return code == http.StatusOK })
}

// PostForm posts form values to rawURL and returns the answer's body.
func (r Request) PostForm(ctx context.Context, rawURL string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r.do(req, func(code int) bool { return code >= 200 && code < 300 })
}

func (r Request) do(req *http.Request, ok func(int) bool) ([]byte, error) {
	client := r.Client
	if client == nil {
		timeout := r.Timeout
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	}
	if r.UserAgent != "" {
		req.Header.Set("User-Agent", r.UserAgent)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if !ok(res.StatusCode) {
		return nil, &StatusError{Host: req.URL.Host, Status: res.Status}
	}
	limit := r.Limit
	if limit <= 0 {
		limit = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", req.URL.Host, err)
	}
	return data, nil
}
