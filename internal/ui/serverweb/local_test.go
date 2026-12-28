package serverweb

import (
	"net/http/httptest"
	"testing"
)

// TestLocalRequest: the admin page answers its own origin addressed by IP
// or localhost, and nothing else.
func TestLocalRequest(t *testing.T) {
	for _, c := range []struct {
		host, origin string
		want         bool
	}{
		{"127.0.0.1:8074", "", true},
		{"localhost:8074", "", true},
		{"[::1]:8074", "", true},
		{"192.168.1.20:8074", "http://192.168.1.20:8074", true},
		{"localhost", "", true},
		{"evil.example:8074", "", false},                 // DNS rebinding
		{"127.0.0.1:8074", "http://evil.example", false}, // cross-site
		{"127.0.0.1:8074", "http://127.0.0.1:9999", false},
	} {
		r := httptest.NewRequest("GET", "/api/state", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := localRequest(r); got != c.want {
			t.Errorf("host %q origin %q: got %v, want %v", c.host, c.origin, got, c.want)
		}
	}
}
