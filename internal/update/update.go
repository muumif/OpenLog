// Package update asks GitHub for OpenLog's latest release and tells
// whether it is newer than the running version. It only reads the
// release; downloading and installing is left to the operator.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/httpx"
)

// Release pages of the project.
const (
	// LatestURL is the GitHub API answer for the latest published
	// release (drafts and pre-releases are skipped by GitHub).
	LatestURL = "https://api.github.com/repos/muumif/openlog/releases/latest"
	// PageURL is the web page of the latest release, for people.
	PageURL = "https://github.com/muumif/openlog/releases/latest"
)

// ErrNoRelease is the answer when no release is published yet.
var ErrNoRelease = errors.New("update check: no OpenLog release is published yet")

// Release is a published release.
type Release struct {
	Version   string    // without the leading v, e.g. 1.2.0
	URL       string    // the release's web page
	Notes     string    // release notes (Markdown)
	Published time.Time // zero when not given
}

// Result is the answer of one check.
type Result struct {
	Current string  // the running version
	Latest  Release // the latest release
	Newer   bool    // Latest is newer than Current
}

// Checker asks for the latest release.
type Checker struct {
	// URL is the releases API address; "" is LatestURL.
	URL string
	// Request sends it (user agent, timeout, client).
	Request httpx.Request
}

// Check fetches the latest release and compares it with current.
func (c Checker) Check(ctx context.Context, current string) (Result, error) {
	u := c.URL
	if u == "" {
		u = LatestURL
	}
	body, err := c.Request.Get(ctx, u)
	var se *httpx.StatusError
	if errors.As(err, &se) && strings.HasPrefix(se.Status, "404") {
		return Result{}, ErrNoRelease
	}
	if err != nil {
		return Result{}, fmt.Errorf("update check: %w", err)
	}
	var a struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		Body        string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return Result{}, fmt.Errorf("update check: %w", err)
	}
	if _, ok := parse(a.TagName); !ok {
		return Result{}, fmt.Errorf("update check: release tag %q is not a version", a.TagName)
	}
	rel := Release{Version: strings.TrimPrefix(a.TagName, "v"), URL: a.HTMLURL, Notes: a.Body, Published: a.PublishedAt}
	if !strings.HasPrefix(rel.URL, "https://") {
		rel.URL = PageURL // only a web page is opened in the browser
	}
	return Result{Current: current, Latest: rel, Newer: Newer(rel.Version, current)}, nil
}

// Newer reports whether version a is newer than b. Both are
// MAJOR.MINOR.PATCH with an optional leading v; a pre-release
// (1.2.0-rc1) is older than its release. An unreadable a is never newer;
// an unreadable b (a development build) is older than any version.
func Newer(a, b string) bool {
	va, ok := parse(a)
	if !ok {
		return false
	}
	vb, ok := parse(b)
	if !ok {
		return true
	}
	for i := range 3 {
		if va.n[i] != vb.n[i] {
			return va.n[i] > vb.n[i]
		}
	}
	// Same numbers: a release beats a pre-release; pre-releases compare as text.
	switch {
	case va.pre == vb.pre:
		return false
	case va.pre == "":
		return true
	case vb.pre == "":
		return false
	}
	return va.pre > vb.pre
}

type semver struct {
	n   [3]int
	pre string
}

// parse reads [v]MAJOR.MINOR.PATCH[-pre][+build].
func parse(s string) (semver, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "+")
	s, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var v semver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, false
		}
		v.n[i] = n
	}
	v.pre = pre
	return v, true
}
