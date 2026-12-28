package serverweb

import (
	"net"
	"net/http"
	"strings"
)

// localRequest rejects cross-site requests and DNS rebinding: the admin
// page only calls the server from its own origin, addressed by IP or
// localhost.
func localRequest(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "localhost" && net.ParseIP(strings.Trim(host, "[]")) == nil {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "" || origin == "http://"+r.Host
}
