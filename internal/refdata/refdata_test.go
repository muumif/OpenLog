package refdata

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeCTY is a country file with n made-up countries.
func fakeCTY(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "Country %d:  14:  27:  EU:   50.00:   -10.00:    -1.0:  X%d:\n    X%d;\n", i, i, i)
	}
	return b.String()
}

// fakeSCP is a call database of n made-up calls.
func fakeSCP(n int) string {
	var b strings.Builder
	b.WriteString("# Super Check Partial\n")
	for i := range n {
		fmt.Fprintf(&b, "K%dABC\n", i)
	}
	return b.String()
}

func TestFetch(t *testing.T) {
	bodies := map[string]string{"/cty": fakeCTY(300), "/scp": fakeSCP(2000), "/page": "<html>Service unavailable</html>"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "OpenLog test" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		b, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(b))
	}))
	defer srv.Close()
	dir := t.TempDir()
	d := Downloader{Dir: dir, UserAgent: "OpenLog test"}
	ctx := context.Background()
	file := func(name, path string, check func([]byte) error) File {
		return File{Name: name, URL: srv.URL + path, check: check}
	}

	done, err := d.Fetch(ctx, []File{file("a.dat", "/cty", checkCTY), file("b.scp", "/scp", checkSCP)})
	if err != nil || len(done) != 2 {
		t.Fatalf("fetch: %v %v", done, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "a.dat")); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("a.dat: %v %v", st, err)
	}

	// An error page, a missing file or a too small file keeps the old copy.
	for _, f := range []File{file("a.dat", "/page", checkCTY), file("a.dat", "/nothing", checkCTY), file("b.scp", "/cty", checkSCP)} {
		if done, err := d.Fetch(ctx, []File{f}); err == nil || len(done) != 0 {
			t.Errorf("%s from %s: %v %v", f.Name, f.URL, done, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.dat")); string(b) != bodies["/cty"] {
		t.Error("a.dat replaced by a bad download")
	}
	if names, _ := filepath.Glob(filepath.Join(dir, ".download-*")); len(names) > 0 {
		t.Errorf("left behind %v", names)
	}
}

func TestDue(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	names := func(fs []File) string {
		var n []string
		for _, f := range fs {
			n = append(n, f.Name)
		}
		return strings.Join(n, " ")
	}
	if got := names(Due(dir, now, 0)); got != "cty_wt_mod.dat cty.dat master.scp" {
		t.Errorf("empty folder: %s", got)
	}
	for _, f := range Files {
		os.WriteFile(filepath.Join(dir, f.Name), []byte("x"), 0o644)
	}
	old := now.Add(-MaxAge - time.Hour)
	os.Chtimes(filepath.Join(dir, SCPFile), old, old)
	if got := names(Due(dir, now, 0)); got != "" {
		t.Errorf("all there: %s", got)
	}
	if got := names(Due(dir, now, MaxAge)); got != "master.scp" {
		t.Errorf("stale: %s", got)
	}
}

// TestPoliteFetch checks the rules of supercheckpartial.com: the file is
// found through the file list and not asked for while its ETag is the
// one on disk, conditional requests (304 keeps the copy), Cache-Control
// freshness and at most one check a day.
func TestPoliteFetch(t *testing.T) {
	listETag := "abc123" // the file's current version
	var listAsked, fileAsked, notModified int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/files":
			listAsked++
			fmt.Fprintf(w, `[{"name":"MASTERDX.SCP","etag":"x"},{"name":"MASTER.SCP","size":1,"etag":%q,"modified":"2026-12-09T00:05:04Z"}]`, listETag)
		case "/MASTER.SCP":
			fileAsked++
			etag := `"` + listETag + `"`
			if r.Header.Get("If-None-Match") == etag {
				notModified++
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
			w.Header().Set("Last-Modified", "Wed, 09 Dec 2026 00:05:04 GMT")
			w.Header().Set("Cache-Control", "public, max-age=21600")
			io.WriteString(w, fakeSCP(2000))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d := Downloader{Dir: dir, UserAgent: "OpenLog test", Now: func() time.Time { return now }}
	f := File{Name: "master.scp", URL: srv.URL + "/fallback", ListURL: srv.URL + "/api/v1/files", ListName: "MASTER.SCP", MinInterval: 24 * time.Hour, check: checkSCP}
	ctx := context.Background()

	if done, err := d.Fetch(ctx, []File{f}); err != nil || len(done) != 1 {
		t.Fatalf("first fetch: %v %v", done, err)
	}
	st := readState(dir)["master.scp"]
	if st.ETag != `"abc123"` || st.URL != srv.URL+"/MASTER.SCP" || !st.FreshUntil.Equal(now.Add(6*time.Hour)) {
		t.Errorf("state %+v", st)
	}

	// Same ETag in the list: the file itself is not asked for.
	now = now.Add(48 * time.Hour)
	if done, err := d.Fetch(ctx, []File{f}); err != nil || len(done) != 0 || fileAsked != 1 || listAsked != 2 {
		t.Fatalf("unchanged: %v %v, file asked %d, list %d", done, err, fileAsked, listAsked)
	}

	// The list can't be read: a conditional request for the fallback.
	f2 := f
	f2.ListURL, f2.URL = srv.URL+"/gone", srv.URL+"/MASTER.SCP"
	if done, err := d.Fetch(ctx, []File{f2}); err != nil || len(done) != 0 || notModified != 1 {
		t.Fatalf("fallback: %v %v, 304s %d", done, err, notModified)
	}

	// A new ETag in the list: downloaded again.
	listETag = "def456"
	if done, err := d.Fetch(ctx, []File{f}); err != nil || len(done) != 1 || fileAsked != 3 {
		t.Fatalf("changed: %v %v, file asked %d", done, err, fileAsked)
	}
}

// TestDueRespectsFreshness: a file is not due again while its server
// said it is fresh, nor within its MinInterval, even when asked for at
// once; a missing one always is.
func TestDueRespectsFreshness(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, f := range Files {
		os.WriteFile(filepath.Join(dir, f.Name), []byte("x"), 0o644)
	}
	states := map[string]fileState{
		CountryFile:     {Checked: now.Add(-time.Hour), FreshUntil: now.Add(time.Hour)},
		ARRLCountryFile: {Checked: now.Add(-time.Hour)},
		SCPFile:         {Checked: now.Add(-12 * time.Hour)},
	}
	if err := writeState(dir, states); err != nil {
		t.Fatal(err)
	}
	names := func(fs []File) (out []string) {
		for _, f := range fs {
			out = append(out, f.Name)
		}
		return out
	}
	if got := names(Due(dir, now, time.Nanosecond)); len(got) != 1 || got[0] != ARRLCountryFile {
		t.Errorf("due at once: %v, want only %s", got, ARRLCountryFile)
	}
	if got := Due(dir, now, MaxAge); len(got) != 0 {
		t.Errorf("due after a week: %v", names(got))
	}
	if got := names(Due(dir, now.Add(13*time.Hour), time.Nanosecond)); len(got) != 3 {
		t.Errorf("due next day: %v", got)
	}
	os.Remove(filepath.Join(dir, SCPFile))
	if got := names(Due(dir, now, MaxAge)); len(got) != 1 || got[0] != SCPFile {
		t.Errorf("missing: %v", got)
	}
}
