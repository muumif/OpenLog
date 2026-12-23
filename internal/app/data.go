// Package app is the logging session: it ties the log store, contest
// rules, scoring engine, reference data and station hardware together and
// publishes events to the user interface.
package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/muumif/openlog/contests"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/refdata"
	"github.com/muumif/openlog/internal/scp"
)

// Data is the shared reference data loaded once at start-up: the contest
// definitions, the downloaded country files and call database, and the
// built-in band plan.
type Data struct {
	Dir        string // the downloaded reference files (refdata)
	ContestDir string // the operator's own YAML contest definitions
	Contests   *contest.Library
	CTY        *cty.Database // CQ / WAE country list (cty_wt_mod.dat)
	CTYARRL    *cty.Database // ARRL DXCC list (cty.dat), for DXCC_DB_USE_ARRL_LIST
	SCP        *scp.Database
	Plan       *band.Plan
	Missing    []string // reference files not downloaded yet: countries are then unknown
}

// LoadData reads the reference files in dir and the contest definitions:
// OpenLog's built-in ones and the YAML files in contestDir, which add to
// and replace them. A missing reference file is not an error: its
// database is empty and its name is in Missing.
func LoadData(dir, contestDir string) (*Data, error) {
	d := &Data{Dir: dir, ContestDir: contestDir, Plan: band.DefaultPlan}
	var err error
	if d.Contests, err = contest.LoadLibraries(contests.FS, contestDir); err != nil {
		return nil, fmt.Errorf("contest definitions: %w", err)
	}
	loadCTY := func(name string) *cty.Database {
		c, err := cty.LoadFile(filepath.Join(dir, name))
		if err != nil {
			d.Missing = append(d.Missing, name)
			c, _ = cty.Parse(strings.NewReader(""))
		}
		return c
	}
	d.CTY = loadCTY(refdata.CountryFile)
	d.CTYARRL = loadCTY(refdata.ARRLCountryFile)
	if d.SCP, err = scp.LoadFile(filepath.Join(dir, refdata.SCPFile)); err != nil {
		d.Missing = append(d.Missing, refdata.SCPFile)
		d.SCP = scp.New(nil)
	}
	go d.SCP.Prepare() // index the calls before the first check needs them
	return d, nil
}

// MissingNote explains which reference files are not downloaded yet and
// what that means, or is "" when all are there.
func (d *Data) MissingNote() string {
	if len(d.Missing) == 0 {
		return ""
	}
	return "Not downloaded yet: " + strings.Join(d.Missing, ", ") + ". OpenLog downloads the country files " +
		"from country-files.com and the call database from supercheckpartial.com when it starts; until then " +
		"countries, zones and check partials are unknown. Check the internet connection and start OpenLog again."
}

// CountryFile returns the country database a contest uses: the ARRL DXCC
// list when it asks for it, else the CQ / WAE list.
func (d *Data) CountryFile(def *contest.Definition) *cty.Database {
	if def.Bool("DXCC_DB_USE_ARRL_LIST", false) {
		return d.CTYARRL
	}
	return d.CTY
}

// FetchReferenceData downloads into dir the reference files that are
// missing or, with olderThan > 0, older than that. It returns the names
// downloaded; a file that could not be downloaded keeps its old copy.
func FetchReferenceData(ctx context.Context, dir string, olderThan time.Duration) ([]string, error) {
	dl := refdata.Downloader{Dir: dir, UserAgent: export.UserAgent}
	return dl.Fetch(ctx, refdata.Due(dir, time.Now(), olderThan))
}
