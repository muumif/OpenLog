// Package refdata keeps the reference files OpenLog downloads and reads
// from its data folder: the country files by AD1C (country-files.com),
// which give a call's country, zones and position, and the Super Check
// Partial call database (supercheckpartial.com) behind check partials and
// N+1. A file is downloaded when it is missing and refreshed when older
// than MaxAge; a download is checked before it replaces the old file.
package refdata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
	URL         string
	Description string
	check       func([]byte) error // the download is a usable file
}

// File names in the data folder.
const (
	CountryFile     = "cty_wt_mod.dat" // CQ / WAE country list
	ARRLCountryFile = "cty.dat"        // ARRL DXCC list
	SCPFile         = "master.scp"
)

// Files are the reference files, country files first.
var Files = []File{
	{CountryFile, "https://www.country-files.com/cty/cty_wt_mod.dat", "country file (CQ and WAE lists)", checkCTY},
	{ARRLCountryFile, "https://www.country-files.com/cty/cty.dat", "country file (ARRL DXCC list)", checkCTY},
	{SCPFile, "https://www.supercheckpartial.com/MASTER.SCP", "Super Check Partial call database", checkSCP},
}

// MaxAge is how old a file may be before it is downloaded again: the
// country files change every few weeks, the call database more often.
const MaxAge = 7 * 24 * time.Hour

// maxSize bounds a download.
const maxSize = 16 << 20

// Due returns the files in dir that are missing or, with olderThan > 0,
// last downloaded more than olderThan before now.
func Due(dir string, now time.Time, olderThan time.Duration) []File {
	var out []File
	for _, f := range Files {
		st, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || olderThan > 0 && now.Sub(st.ModTime()) > olderThan {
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
}

// Fetch downloads the files, each replacing its old copy only when the
// download is a usable file. It returns the names downloaded and the
// errors of those that failed.
func (d Downloader) Fetch(ctx context.Context, files []File) (done []string, err error) {
	if len(files) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return nil, err
	}
	var errs []error
	for _, f := range files {
		if err := d.fetch(ctx, f); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Name, err))
			continue
		}
		done = append(done, f.Name)
	}
	return done, errors.Join(errs...)
}

func (d Downloader) fetch(ctx context.Context, f File) error {
	data, err := httpx.Request{Client: d.Client, Timeout: 60 * time.Second, UserAgent: d.UserAgent, Limit: maxSize}.Get(ctx, f.URL)
	if err != nil {
		return err
	}
	if f.check != nil {
		if err := f.check(data); err != nil {
			host := f.URL
			if u, perr := url.Parse(f.URL); perr == nil {
				host = u.Host
			}
			return fmt.Errorf("%s sent an unusable file: %w", host, err)
		}
	}
	return fsutil.WriteFile(filepath.Join(d.Dir, f.Name), data, 0o644)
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
