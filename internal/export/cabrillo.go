// Package export writes and reads log interchange formats: Cabrillo,
// ADIF, tab-delimited text, CSV and EDI (REG1TEST).
package export

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/version"
)

// Program identification written into exported files.
const (
	ProgramName    = "OpenLog"
	ProgramVersion = version.Number
	// UserAgent identifies OpenLog to online services.
	UserAgent = ProgramName + "/" + ProgramVersion
)

// Copyright and licence notice shown by every user interface (About
// dialog, browser footer, command-line help), as the GPL asks of
// interactive programs.
const (
	Copyright     = "Copyright (C) 2026 muumif"
	License       = "GPL-3.0-or-later"
	LicenseNotice = ProgramName + " is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. It comes with ABSOLUTELY NO WARRANTY. See the LICENSE file or https://www.gnu.org/licenses/gpl-3.0.html."
)

// Context bundles what exporters need: the contest, the scoring engine
// (which knows the station) and the evaluated QSOs.
type Context struct {
	Def    *contest.Definition
	Engine *scoring.Engine
	QSOs   []*qso.QSO
	Now    func() time.Time
}

func (c *Context) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().UTC()
}

// sorted returns QSOs in time order.
func (c *Context) sorted() []*qso.QSO {
	out := append([]*qso.QSO(nil), c.QSOs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// CabrilloOptions are the category choices from the export dialog.
type CabrilloOptions struct {
	ClaimedScore bool
	Soapbox      []string
	Mode         string // for CABRILLO_EXPORT_TYPE=PER_MODE: export only this contest mode
}

// WriteCabrillo writes a Cabrillo 3.0 log.
func WriteCabrillo(w io.Writer, c *Context, opt CabrilloOptions) error {
	d, st := c.Def, c.Engine.Station()
	spec := d.Get("CABRILLO_LINE")
	if spec == "" {
		return errors.New("this contest has no Cabrillo QSO line format")
	}
	terms := parseCabLine(spec)
	var qtcTerms []*cabTerm
	if s := d.Get("CABRILLO_QTC_LINE"); s != "" {
		qtcTerms = parseCabLine(s)
	}
	_ = qtcTerms
	p := &linePrinter{w: w}
	p.kv("START-OF-LOG", "3.0")
	p.kv("CREATED-BY", fmt.Sprintf("%s v%s", ProgramName, ProgramVersion))
	name := d.Get("CABRILLO_CONTEST_NAME")
	mode := opt.Mode
	if mode == "" {
		mode = categoryMode(c)
	}
	name = strings.ReplaceAll(name, "{MODE}", mode)
	p.kv("CONTEST", name)
	p.kv("CALLSIGN", strings.ToUpper(st.Call))
	if loc := cabLocation(c); loc != "" {
		p.kv("LOCATION", loc)
	}
	p.kv("CATEGORY-OPERATOR", cmp.Or(st.Category, "SINGLE-OP"))
	if !d.Bool("CABRILLO_ASSISTED_DISABLED", false) {
		p.kv("CATEGORY-ASSISTED", cmp.Or(st.Assisted, "NON-ASSISTED"))
	}
	p.kv("CATEGORY-BAND", cmp.Or(st.Band, categoryBand(c)))
	p.kv("CATEGORY-MODE", mode)
	p.kv("CATEGORY-POWER", cmp.Or(st.Power, "HIGH"))
	if st.StationCat != "" {
		p.kv("CATEGORY-STATION", st.StationCat)
	}
	p.kv("CATEGORY-TRANSMITTER", cmp.Or(st.Transmitter, "ONE"))
	if st.Overlay != "" {
		p.kv("CATEGORY-OVERLAY", st.Overlay)
	}
	if st.TimeCat != "" {
		p.kv("CATEGORY-TIME", st.TimeCat)
	}
	if st.Grid != "" {
		p.kv("GRID-LOCATOR", strings.ToUpper(st.Grid))
	}
	if opt.ClaimedScore {
		p.kv("CLAIMED-SCORE", fmt.Sprintf("%.0f", c.Engine.Summary().Score))
	}
	p.opt("CLUB", st.Club)
	p.opt("NAME", st.Name)
	for _, a := range st.Address {
		p.opt("ADDRESS", a)
	}
	p.opt("ADDRESS-CITY", st.City)
	p.opt("ADDRESS-STATE-PROVINCE", st.AddrState)
	p.opt("ADDRESS-POSTALCODE", st.Zip)
	p.opt("ADDRESS-COUNTRY", st.Country)
	p.opt("OPERATORS", strings.ToUpper(cmp.Or(st.Operators, st.Call)))
	p.opt("EMAIL", st.Email)
	for _, s := range opt.Soapbox {
		p.kv("SOAPBOX", s)
	}
	if best, call := bestQRB(c); best > 0 {
		p.kv("SOAPBOX", fmt.Sprintf("Best QRB is %.0fkm for %s", best, call))
	}
	lastByCall := map[string]*qso.QSO{}
	for _, q := range c.sorted() {
		if opt.Mode != "" && CabrilloMode(q.Mode) != opt.Mode && c.Engine.ContestMode(q.Mode) != opt.Mode {
			continue
		}
		cv := cabValues{ctx: c, q: q, prev: lastByCall[q.Call]}
		tag := "QSO"
		if q.XQSO {
			tag = "X-QSO"
		}
		p.kv(tag, cv.render(terms))
		lastByCall[q.Call] = q
	}
	p.line("END-OF-LOG:")
	return p.err
}

func cabLocation(c *Context) string {
	st := c.Engine.Station()
	if st.Location != "" {
		return st.Location
	}
	switch strings.ToUpper(c.Def.Get("CABRILLO_LOCATION_FIELD")) {
	case "STATE":
		return cabState(c.Engine)
	case "EXCHANGE":
		return strings.ToUpper(st.Exchange)
	}
	return c.Def.Get("CABRILLO_LOCATION")
}

// cabState is the station's state or province. A station outside the
// USA and Canada that has none writes DX, as the CQ contests' Cabrillo
// templates ask; one whose country is unknown writes nothing.
func cabState(e *scoring.Engine) string {
	vars := e.Vars(nil)
	if s, _ := vars("state"); s != "" {
		return s
	}
	if c, _ := vars("country"); c != "" && c != "K" && c != "VE" {
		return "DX"
	}
	return ""
}

// categoryMode derives CATEGORY-MODE from the QSOs.
func categoryMode(c *Context) string {
	modes := map[string]bool{}
	for _, q := range c.QSOs {
		modes[CabrilloMode(q.Mode)] = true
	}
	if len(modes) == 1 {
		for m := range modes {
			if m == "PH" {
				return "SSB"
			}
			if m == "RY" {
				return "RTTY"
			}
			if m == "DG" {
				return "DIGI"
			}
			return m
		}
	}
	return "MIXED"
}

func categoryBand(c *Context) string {
	bands := map[string]bool{}
	for _, q := range c.QSOs {
		bands[q.Band] = true
	}
	if len(bands) == 1 {
		for b := range bands {
			if strings.ContainsAny(b, "0123456789") && !strings.HasSuffix(b, "G") && !strings.HasSuffix(b, "CM") {
				return b + "M"
			}
			return b
		}
	}
	return "ALL"
}

func bestQRB(c *Context) (float64, string) {
	if !strings.HasPrefix(c.Engine.Rules.Points.Type, "QRB") {
		return 0, ""
	}
	var best float64
	call := ""
	for _, q := range c.QSOs {
		if q.Counted() && q.Calc.Points > best {
			best, call = q.Calc.Points, q.Call
		}
	}
	return best, call
}

type linePrinter struct {
	w   io.Writer
	err error
}

func (p *linePrinter) line(s string) {
	if p.err == nil {
		_, p.err = io.WriteString(p.w, s+"\r\n")
	}
}

func (p *linePrinter) kv(k, v string) { p.line(k + ": " + v) }

func (p *linePrinter) opt(k, v string) {
	if strings.TrimSpace(v) != "" {
		p.kv(k, v)
	}
}
