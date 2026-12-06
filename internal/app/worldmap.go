package app

import (
	"cmp"
	"context"
	"image"
	"slices"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/worldmap"
)

// OwnSpot is a cluster or skimmer spot of the station's own call: who
// heard us, where and on which band (the world map shows them as
// "spotters").
type OwnSpot struct {
	Spotter string     `json:"spotter"`
	Band    string     `json:"band"`
	FreqKHz float64    `json:"freq_khz"`
	Time    time.Time  `json:"time"`
	Pos     geo.LatLon `json:"pos"` // the spotter's country
}

// maxOwnSpots bounds the own spot list.
const maxOwnSpots = 200

// defaultOwnSpotAge is the cluster spot lifetime used when the band
// map age is not set.
const defaultOwnSpotAge = 30 * time.Minute

// addOwnSpot keeps sp if it spots the station's call from a spotter whose
// country is known, replacing that spotter's earlier spot. It reports
// whether the spot was kept.
func (st *Station) addOwnSpot(sp cluster.Spot) bool {
	if !strings.EqualFold(sp.Call, st.Session.Station().Call) {
		return false
	}
	b, ok := band.FromKHz(sp.FreqKHz)
	if !ok {
		return false
	}
	spotter, _, _ := strings.Cut(sp.Spotter, "-") // skimmers: DK8NE-#, nodes: OH6BG-1
	m, ok := st.Session.CTY.Lookup(spotter)
	if !ok {
		return false
	}
	os := OwnSpot{Spotter: sp.Spotter, Band: b.Name, FreqKHz: sp.FreqKHz, Time: sp.Time, Pos: geo.LatLon{Lat: m.Lat, Lon: m.Lon}}
	if os.Time.IsZero() {
		os.Time = time.Now().UTC()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	kept := st.ownSpots[:0]
	for _, o := range st.ownSpots {
		if !strings.EqualFold(o.Spotter, sp.Spotter) {
			kept = append(kept, o)
		}
	}
	if len(kept) >= maxOwnSpots {
		kept = kept[len(kept)-maxOwnSpots+1:]
	}
	st.ownSpots = append(kept, os)
	return true
}

// OwnSpots returns the spots of our call that are not older than the band
// map's spot age, oldest first.
func (st *Station) OwnSpots(now time.Time) []OwnSpot {
	age := time.Duration(st.Settings.Cluster.SpotAgeMin) * time.Minute
	if age <= 0 {
		age = defaultOwnSpotAge
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []OwnSpot
	for _, o := range st.ownSpots {
		if now.Sub(o.Time) <= age {
			out = append(out, o)
		}
	}
	return out
}

// Location is where a station is, as far as known, with its bearing and
// distance from the home station (the world map's info bar).
type Location struct {
	Call    string     `json:"call"`
	OK      bool       `json:"ok"` // Pos is known
	Pos     geo.LatLon `json:"pos"`
	Grid    string     `json:"grid,omitempty"`
	Source  string     `json:"source,omitempty"` // exchange, station, QRZ.com, HamQTH or country
	Country string     `json:"country,omitempty"`
	Bearing float64    `json:"bearing"` // from home, degrees
	Km      float64    `json:"km"`
}

// lookupTimeout bounds a QRZ.com / HamQTH query for the map.
const lookupTimeout = 5 * time.Second

// Locate finds a station: the grid given (from the exchange), else the
// grid on QRZ.com / HamQTH when a lookup service is set up, else the
// centre of its country from the country file.
func (st *Station) Locate(ctx context.Context, call, grid string) Location {
	l := st.locate(ctx, call, grid, "exchange")
	if home := st.Home(ctx); l.OK && home.OK {
		l.Bearing = geo.Bearing(home.Pos.Lat, home.Pos.Lon, l.Pos.Lat, l.Pos.Lon)
		l.Km = geo.DistanceKm(home.Pos.Lat, home.Pos.Lon, l.Pos.Lat, l.Pos.Lon)
	}
	return l
}

// Home is the station's own location: its grid setting, else its grid
// on QRZ.com / HamQTH, else its country.
func (st *Station) Home(ctx context.Context) Location {
	me := st.Session.Station()
	return st.locate(ctx, me.Call, me.Grid, "station")
}

func (st *Station) locate(ctx context.Context, call, grid, gridSource string) Location {
	call = strings.ToUpper(strings.TrimSpace(call))
	l := Location{Call: call}
	if m, ok := st.Session.CTY.Lookup(call); ok && len(call) > 1 {
		l.Country, l.OK, l.Pos, l.Source = m.Entity.Name, true, geo.LatLon{Lat: m.Lat, Lon: m.Lon}, "country"
	}
	source := gridSource
	if !geo.ValidLocator(grid) || len(grid) < 4 {
		grid, source = st.lookupGrid(ctx, call)
	}
	if lat, lon, err := geo.LocatorToLatLon(grid); err == nil && len(grid) >= 4 {
		l.OK, l.Pos, l.Grid, l.Source = true, geo.LatLon{Lat: lat, Lon: lon}, strings.ToUpper(grid[:4])+strings.ToLower(grid[4:]), source
	}
	return l
}

// lookupGrid asks QRZ.com / HamQTH for a call's grid; a saved answer is
// used without asking. Answers, including "not found", are remembered for
// the session.
func (st *Station) lookupGrid(ctx context.Context, call string) (grid, source string) {
	if st.Lookup == nil || len(call) < 3 {
		return "", ""
	}
	st.mu.Lock()
	g, seen := st.grids[call]
	st.mu.Unlock()
	if seen {
		return g.grid, g.source
	}
	var (
		r   lookup.Result
		err = lookup.ErrNotFound
	)
	if e, ok := st.Lookup.Cached(call); ok {
		if !e.NotFound {
			r, err = e.Result, nil
		}
	} else {
		ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		r, err = st.Lookup.Lookup(ctx, call)
		if err != nil && ctx.Err() != nil {
			return "", "" // timed out: try again next time
		}
	}
	g = gridAnswer{}
	if err == nil && geo.ValidLocator(r.Grid) {
		g = gridAnswer{r.Grid, r.Source}
	}
	st.mu.Lock()
	if st.grids == nil {
		st.grids = map[string]gridAnswer{}
	}
	st.grids[call] = g
	st.mu.Unlock()
	return g.grid, g.source
}

// gridAnswer is a remembered grid lookup.
type gridAnswer struct{ grid, source string }

// ExchangeGrid returns a locator typed in the entry's exchange fields
// (VHF and field day contests), or "".
func ExchangeGrid(e Entry) string {
	for _, f := range []string{e.Rcvd, e.RecInfo, e.RecInfo2, e.RecInfo3} {
		for _, w := range strings.Fields(f) {
			if (len(w) == 4 || len(w) == 6) && geo.ValidLocator(w) {
				return w
			}
		}
	}
	return ""
}

// WorldMap draws the world map at size pixels
// for the time now, centred on the home station and marking it and the
// station being worked (partner, may be nil); with cfg.FitStation the map
// zooms to show both; with cfg.Prefixes each country's prefix is written
// at its centre. bands are radio 1's and
// radio 2's bands: with "spotters on the station's bands" only spots
// there are shown, in radio 1's or radio 2's colour.
func (st *Station) WorldMap(ctx context.Context, size image.Point, now time.Time, cfg config.WorldMap, bands [2]string, partner *Location) worldmap.Picture {
	o := worldmap.Options{
		GrayLine:       cfg.GrayLine,
		TerminatorOnly: cfg.TerminatorOnly,
		Twilight:       worldmap.Twilight(cfg.Twilight),
		DFLayer:        cfg.DFLayer,
		Projection:     worldmap.Projection(cfg.Projection),
		Zoom:           cfg.Zoom,
		Fit:            cfg.FitStation,
	}
	if cfg.Prefixes {
		o.Labels = st.prefixLabels()
	}
	if home := st.Home(ctx); home.OK {
		o.Center, o.Home = home.Pos, &home.Pos
	}
	if partner != nil && partner.OK {
		o.Partner = &partner.Pos
	}
	for _, s := range st.OwnSpots(now) {
		switch {
		case cfg.Spotters == config.SpottersAll || cfg.Spotters == config.SpottersBand && s.Band == bands[0]:
			o.Spots = append(o.Spots, worldmap.Spot{LatLon: s.Pos})
		case cfg.Spotters == config.SpottersBand && s.Band == bands[1]:
			o.Spots = append(o.Spots, worldmap.Spot{LatLon: s.Pos, Second: true})
		}
	}
	return st.worldMap.Draw(size, now, o)
}

// prefixLabels are the country file's entities as map labels: their
// primary prefix at their centre. The map writes them in order and leaves
// out those that would overlap, so DXCC entities come before WAE/CQ-only
// ones and shorter prefixes (the larger countries, mostly: K, UA, VK)
// before longer ones; a prefix shared by several entities is written once.
func (st *Station) prefixLabels() []worldmap.Label {
	if st.Session.CTY == nil {
		return nil
	}
	ents := slices.Clone(st.Session.CTY.Entities)
	slices.SortStableFunc(ents, func(a, b *cty.Entity) int {
		if a.WAEOnly != b.WAEOnly {
			if a.WAEOnly {
				return 1
			}
			return -1
		}
		return cmp.Compare(len(a.Prefix), len(b.Prefix))
	})
	seen := map[string]bool{}
	out := make([]worldmap.Label, 0, len(ents))
	for _, e := range ents {
		if e.Prefix == "" || seen[e.Prefix] {
			continue
		}
		seen[e.Prefix] = true
		out = append(out, worldmap.Label{Text: e.Prefix, Pos: geo.LatLon{Lat: e.Lat, Lon: e.Lon}})
	}
	return out
}
