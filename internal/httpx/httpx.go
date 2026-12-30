// Package httpx holds the HTTP requests OpenLog's online services
// (reference data, solar data, callsign lookup, live score) share, and
// Cache, the cached feed the solar data and contest calendar are.
package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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

// Validators identify a cached copy of a file for a conditional
// request: the ETag and Last-Modified the server sent with it.
type Validators struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

// Fetched is the answer of GetIfChanged.
type Fetched struct {
	// NotModified: the server answered 304, the cached copy is current
	// and Data is empty.
	NotModified bool
	Data        []byte
	// Validators of the answer, for the next request (on a 304 those
	// the server repeated, else the ones asked with).
	Validators Validators
	// MaxAge is the answer's Cache-Control max-age (0 when not given).
	MaxAge time.Duration
}

// GetIfChanged fetches rawURL unless the copy identified by have is
// still current: it sends If-None-Match and If-Modified-Since and treats
// 304 Not Modified as an answer, not an error.
func (r Request) GetIfChanged(ctx context.Context, rawURL string, have Validators) (Fetched, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Fetched{}, err
	}
	if have.ETag != "" {
		req.Header.Set("If-None-Match", have.ETag)
	}
	if have.LastModified != "" {
		req.Header.Set("If-Modified-Since", have.LastModified)
	}
	var f Fetched
	f.Data, err = r.send(req, func(code int) bool { return code == http.StatusOK || code == http.StatusNotModified }, func(res *http.Response) {
		f.NotModified = res.StatusCode == http.StatusNotModified
		f.Validators = Validators{ETag: res.Header.Get("ETag"), LastModified: res.Header.Get("Last-Modified")}
		if f.NotModified {
			f.Validators.ETag = cmpOr(f.Validators.ETag, have.ETag)
			f.Validators.LastModified = cmpOr(f.Validators.LastModified, have.LastModified)
		}
		f.MaxAge = MaxAge(res.Header)
	})
	if f.NotModified {
		f.Data = nil
	}
	return f, err
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// MaxAge is the max-age of a Cache-Control header: how long the answer
// stays fresh (0 when not given, or no-cache / no-store).
func MaxAge(h http.Header) time.Duration {
	var age time.Duration
	for _, d := range strings.Split(h.Get("Cache-Control"), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(strings.ToLower(d)), "=")
		switch k {
		case "no-cache", "no-store":
			return 0
		case "max-age":
			if n, err := strconv.Atoi(strings.Trim(v, `"`)); err == nil && n > 0 {
				age = time.Duration(n) * time.Second
			}
		}
	}
	return age
}

func (r Request) do(req *http.Request, ok func(int) bool) ([]byte, error) {
	return r.send(req, ok, nil)
}

// send sends req and reads the body of an answer ok accepts; seen, when
// set, is shown the response first.
func (r Request) send(req *http.Request, ok func(int) bool, seen func(*http.Response)) ([]byte, error) {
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
	if seen != nil {
		seen(res)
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
