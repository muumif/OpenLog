package refdata

import (
	"context"
	"fmt"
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
