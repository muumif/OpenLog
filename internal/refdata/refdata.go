// Package refdata keeps the reference files OpenLog downloads and reads
// from its data folder: the country files by AD1C (country-files.com),
// which give a call's country, zones and position, and the Super Check
// Partial call database (supercheckpartial.com) behind check partials and
// N+1. A file is downloaded when it is missing and checked for a newer
// copy when older than MaxAge; a download is checked before it replaces
// the old file.
//
// The files are asked for politely: a conditional request with the
// ETag and Last-Modified of the copy on disk (304 keeps it), never again
// while the server's Cache-Control says the copy is fresh, the call
// database at most once a day, and found through supercheckpartial.com's
// file list (/api/v1/files), whose ETag tells whether it changed before
// anything is downloaded. What each file was sent with is kept in
// StateFile beside the files.
package refdata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/scp"
)

// File is one reference file: its name in the data folder and where it
// is downloaded from.
type File struct {
	Name        string
	URL         string // where it is downloaded from when the list (ListURL) can't be read
	Description string
	// ListURL, when set, is a file list in the form of
	// supercheckpartial.com's /api/v1/files: a JSON array of
	// {"name", "etag"}. The file is the entry named ListName, served
	// beside the list at the site's root, and is not asked for when its
	// ETag is the one of the copy on disk.
	ListURL, ListName string
	// MinInterval is the least time between two checks for a newer copy,
	// also when one is asked for at once (openlog update).
	MinInterval time.Duration
	check       func([]byte) error // the download is a usable file
}

// File names in the data folder.
const (
	CountryFile     = "cty_wt_mod.dat" // CQ / WAE country list
	ARRLCountryFile = "cty.dat"        // ARRL DXCC list
	SCPFile         = "master.scp"
	// StateFile keeps, for each file, what it was sent with
	// (ETag, Last-Modified, freshness) and when it was last checked.
	StateFile = "refdata.json"
)

// Files are the reference files, country files first. Only MASTER.SCP is
// taken from supercheckpartial.com, none of its other variants.
var Files = []File{
	{Name: CountryFile, URL: "https://www.country-files.com/cty/cty_wt_mod.dat", Description: "country file (CQ and WAE lists)", check: checkCTY},
	{Name: ARRLCountryFile, URL: "https://www.country-files.com/cty/cty.dat", Description: "country file (ARRL DXCC list)", check: checkCTY},
	{Name: SCPFile, URL: "https://www.supercheckpartial.com/MASTER.SCP", Description: "Super Check Partial call database",
		ListURL: "https://www.supercheckpartial.com/api/v1/files", ListName: "MASTER.SCP", MinInterval: 24 * time.Hour, check: checkSCP},
}

// MaxAge is how old a file may be before OpenLog asks for a newer copy:
// the country files change every few weeks, the call database twice a
// week.
const MaxAge = 7 * 24 * time.Hour

// maxSize bounds a download.
const maxSize = 16 << 20

// fileState is what a file was last sent with, and when it was checked.
type fileState struct {
	httpx.Validators
	URL        string    `json:"url,omitempty"`
	Checked    time.Time `json:"checked"`
	FreshUntil time.Time `json:"fresh_until,omitzero"` // the server's Cache-Control max-age
}

func readState(dir string) map[string]fileState {
	st := map[string]fileState{}
	if b, err := os.ReadFile(filepath.Join(dir, StateFile)); err == nil {
		if err := json.Unmarshal(b, &st); err != nil {
			log.Printf("%s: %v", StateFile, err)
		}
	}
	return st
}

func writeState(dir string, st map[string]fileState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(filepath.Join(dir, StateFile), b, 0o644)
}

// Due returns the files in dir that are missing or, with olderThan > 0,
// last checked more than olderThan before now. A file whose server said
// it stays fresh until later, or checked within its MinInterval, is not
// due however small olderThan is.
func Due(dir string, now time.Time, olderThan time.Duration) []File {
	states := readState(dir)
	var out []File
	for _, f := range Files {
		fi, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil {
			out = append(out, f)
			continue
		}
		if olderThan <= 0 {
			continue
		}
		st := states[f.Name]
		checked := st.Checked
		if checked.IsZero() {
			checked = fi.ModTime() // downloaded before the state was kept
		}
		if now.Sub(checked) > olderThan && !now.Before(st.FreshUntil) && now.Sub(checked) >= f.MinInterval {
			out = append(out, f)
		}
	}
	return out
}

// Downloader fetches reference files into Dir.
type Downloader struct {
	Dir       string
	Client    *http.Client // default: 60 s timeout
	UserAgent string
	// Now is the clock (tests); nil is time.Now.
	Now func() time.Time
}

func (d Downloader) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Fetch asks for the files, each replacing its old copy only when the
// server sent a newer one that is a usable file. It returns the names
// downloaded (not those that were current) and the errors of those that
// failed.
func (d Downloader) Fetch(ctx context.Context, files []File) (done []string, err error) {
	if len(files) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return nil, err
	}
	states := readState(d.Dir)
	var errs []error
	for _, f := range files {
		got, err := d.fetch(ctx, f, states)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Name, err))
			continue
		}
		if got {
			done = append(done, f.Name)
		}
	}
	if err := writeState(d.Dir, states); err != nil {
		errs = append(errs, err)
	}
	return done, errors.Join(errs...)
}

// fetch asks for one file; got tells whether a new copy was saved.
func (d Downloader) fetch(ctx context.Context, f File, states map[string]fileState) (got bool, err error) {
	path := filepath.Join(d.Dir, f.Name)
	fi, statErr := os.Stat(path)
	have := statErr == nil
	st := states[f.Name]
	switch {
	case !have:
		st.Validators = httpx.Validators{} // nothing to compare with
	case st.Validators == httpx.Validators{}:
		// Downloaded before the state was kept: it is at least as new
		// as the day it was saved.
		st.LastModified = fi.ModTime().UTC().Format(http.TimeFormat)
	}
	req := httpx.Request{Client: d.Client, Timeout: 60 * time.Second, UserAgent: d.UserAgent, Limit: maxSize}
	link := f.URL
	if f.ListURL != "" {
		u, etag, err := d.lookup(ctx, req, f)
		switch {
		case err != nil:
			log.Printf("%s: %v; asking %s", f.Name, err, f.URL)
		case have && etag != "" && sameETag(etag, st.ETag):
			st.URL, st.Checked = u, d.now()
			states[f.Name] = st
			return false, nil
		default:
			link = u
		}
	}
	res, err := req.GetIfChanged(ctx, link, st.Validators)
	if err != nil {
		return false, err
	}
	now := d.now()
	st.URL, st.Checked, st.FreshUntil = link, now, time.Time{}
	if res.MaxAge > 0 {
		st.FreshUntil = now.Add(res.MaxAge)
	}
	if res.NotModified {
		if !have {
			return false, fmt.Errorf("%s answered 304 Not Modified to an unconditional request", hostOf(link))
		}
		st.Validators = res.Validators
		states[f.Name] = st
		return false, nil
	}
	if f.check != nil {
		if err := f.check(res.Data); err != nil {
			return false, fmt.Errorf("%s sent an unusable file: %w", hostOf(link), err)
		}
	}
	if err := fsutil.WriteFile(path, res.Data, 0o644); err != nil {
		return false, err
	}
	st.Validators = res.Validators
	states[f.Name] = st
	return true, nil
}

// lookup finds f in its file list: the address it is served at and its
// current ETag.
func (d Downloader) lookup(ctx context.Context, req httpx.Request, f File) (link, etag string, err error) {
	req.Timeout, req.Limit = 30*time.Second, 1<<20
	body, err := req.Get(ctx, f.ListURL)
	if err != nil {
		return "", "", err
	}
	var list []struct {
		Name string `json:"name"`
		ETag string `json:"etag"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return "", "", fmt.Errorf("file list %s: %w", f.ListURL, err)
	}
	for _, e := range list {
		if e.Name == f.ListName {
			base, err := url.Parse(f.ListURL)
			if err != nil {
				return "", "", err
			}
			return base.ResolveReference(&url.URL{Path: "/" + url.PathEscape(e.Name)}).String(), e.ETag, nil
		}
	}
	return "", "", fmt.Errorf("file list %s has no %s", f.ListURL, f.ListName)
}

// sameETag compares two ETags, ignoring quotes and the weak marker.
func sameETag(a, b string) bool {
	norm := func(s string) string { return strings.Trim(strings.TrimPrefix(strings.TrimSpace(s), "W/"), `"`) }
	return norm(a) != "" && norm(a) == norm(b)
}

func hostOf(link string) string {
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		return u.Host
	}
	return link
}

// checkCTY accepts a country file with a plausible number of countries
// (about 340), so an error page is never saved in its place.
func checkCTY(data []byte) error {
	db, err := cty.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if len(db.Entities) < 200 {
		return fmt.Errorf("only %d countries", len(db.Entities))
	}
	return nil
}

// checkSCP accepts a call database with a plausible number of calls.
func checkSCP(data []byte) error {
	db, err := scp.Parse(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if db.Len() < 1000 {
		return fmt.Errorf("only %d calls", db.Len())
	}
	return nil
}

// LogResult logs the reference files a fetch downloaded and, when some
// could not be, why; each line starts with prefix.
func LogResult(prefix string, done []string, err error) {
	for _, name := range done {
		log.Printf("%sdownloaded %s", prefix, name)
	}
	if err != nil {
		log.Printf("%sreference data: %v", prefix, err)
	}
}
