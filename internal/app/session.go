package app

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/prefill"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/scp"
)

// Session is an open log with its contest rules.
type Session struct {
	Data    *Data
	Store   *logstore.Store
	Def     *contest.Definition
	Rules   *scoring.Rules
	Engine  *scoring.Engine
	CTY     *cty.Database
	Prefill *prefill.Set
	SCP     *scp.Database // master.scp or the exchange database calls
	Events  Bus

	// StationID identifies this computer in multi-op ("" in single-op).
	StationID string
	// ReadOnly prevents edits.
	ReadOnly bool

	mu       sync.Mutex
	operator string     // current operator callsign (OP)
	qsos     []*qso.QSO // in id order
	byID     map[int]*qso.QSO
	byGUID   map[string]*qso.QSO
}

// ErrReadOnly is returned for edits of a read-only log.
var ErrReadOnly = errors.New("log is read-only")

// ErrNoBand is returned when a QSO has no frequency to take the band from;
// such a QSO could not score.
var ErrNoBand = errors.New("no frequency: enter it in kHz (in the Freq field, or in the call field followed by Enter) or connect a radio")

// NewLog creates a log file for a contest and station.
func NewLog(data *Data, path, contestID string, st scoring.Station) (*Session, error) {
	def := data.Contests.Find(contestID)
	if def == nil {
		return nil, fmt.Errorf("unknown contest %q", contestID)
	}
	store, err := logstore.Open(path)
	if err != nil {
		return nil, err
	}
	if err := store.SetHeader(headerFromStation(def, st)); err != nil {
		store.Close()
		return nil, err
	}
	return open(data, store)
}

// OpenLog opens an existing log file.
func OpenLog(data *Data, path string) (*Session, error) {
	store, err := logstore.Open(path)
	if err != nil {
		return nil, err
	}
	return open(data, store)
}

func open(data *Data, store *logstore.Store) (*Session, error) {
	h, err := store.Header()
	if err != nil {
		store.Close()
		return nil, err
	}
	def := data.Contests.Find(h[logstore.HdrContestName])
	if def == nil {
		store.Close()
		return nil, fmt.Errorf("log contest %q is not defined", h[logstore.HdrContestName])
	}
	// Earlier OpenLog versions stored the file ID; the format needs the name.
	if h[logstore.HdrContestName] != def.Name() {
		if err := store.SetHeader(map[string]string{logstore.HdrContestName: def.Name()}); err != nil {
			store.Close()
			return nil, err
		}
	}
	s := &Session{Data: data, Store: store, Def: def, byID: map[int]*qso.QSO{}, byGUID: map[string]*qso.QSO{}}
	if err := s.configure(stationFromHeader(h)); err != nil {
		store.Close()
		return nil, err
	}
	qsos, err := store.QSOs()
	if err != nil {
		store.Close()
		return nil, err
	}
	s.qsos = qsos
	for _, q := range qsos {
		s.index(q)
	}
	if err := s.fixPeriodsLocked(); err != nil {
		store.Close()
		return nil, err
	}
	s.Engine.EvaluateAll(qsos)
	return s, nil
}

// configure (re)builds rules, engine and prefill for the station.
func (s *Session) configure(st scoring.Station) error {
	rules, err := scoring.Compile(s.Def)
	if err != nil {
		return err
	}
	ctyDB := s.Data.CountryFile(s.Def)
	s.Rules, s.CTY = rules, ctyDB
	s.Engine = scoring.NewEngine(rules, ctyDB, st)
	s.Prefill = &prefill.Set{} // exchanges come from the log's own history
	s.SCP = s.Data.SCP
	if s.Def.Bool("SCP_DATABASE_DISABLE", false) {
		s.SCP = scp.New(nil)
	}
	return nil
}

// Close closes the log file.
func (s *Session) Close() error { return s.Store.Close() }

// Station returns the configured station.
func (s *Session) Station() scoring.Station { return s.Engine.Station() }

// SetStation updates the contest configuration and re-scores the log.
func (s *Session) SetStation(st scoring.Station) error {
	if err := s.Store.SetHeader(headerFromStation(s.Def, st)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.configure(st); err != nil {
		return err
	}
	return s.rescoreLocked()
}

// Operator is the current operator callsign (OP).
func (s *Session) Operator() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.operator
}

// SetOperator changes the current operator; the call is upper-cased.
func (s *Session) SetOperator(call string) {
	s.mu.Lock()
	s.operator = strings.ToUpper(strings.TrimSpace(call))
	s.mu.Unlock()
}

// QSOs returns a copy of the log in id order.
func (s *Session) QSOs() []*qso.QSO {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.qsos)
}

// index adds q to the lookup maps.
func (s *Session) index(q *qso.QSO) {
	s.byID[q.ID] = q
	if q.GUID != "" {
		s.byGUID[q.GUID] = q
	}
}

// QSO returns one QSO by id.
func (s *Session) QSO(id int) (*qso.QSO, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.byID[id]
	return q, ok
}

// Summary returns the current score summary.
func (s *Session) Summary() scoring.Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Engine.Summary()
}

// ScoreAt returns the score of the QSOs logged before t (statistics).
func (s *Session) ScoreAt(t time.Time) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var before []*qso.QSO
	for _, q := range s.qsos {
		if q.Time.Before(t) {
			before = append(before, q)
		}
	}
	return s.Engine.SummaryOf(before).Score
}

// Rescore re-evaluates every QSO and stores the calc data.
func (s *Session) Rescore() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rescoreLocked()
}

// rescoreLocked re-evaluates the log and stores the calc data when any
// QSO's changed.
func (s *Session) rescoreLocked() error {
	if err := s.fixPeriodsLocked(); err != nil {
		return err
	}
	before := make([]qso.Calc, len(s.qsos))
	for i, q := range s.qsos {
		before[i] = q.Calc
	}
	s.Engine.EvaluateAll(s.qsos)
	changed := false
	for i, q := range s.qsos {
		if q.Calc != before[i] {
			changed = true
			break
		}
	}
	if changed {
		if err := s.Store.SaveCalc(s.qsos); err != nil {
			return err
		}
	}
	s.Events.Publish(EventRescore, nil)
	return nil
}

// Entry is what the operator typed in the QSO entry line.
type Entry struct {
	Call     string    `json:"call"`
	RST      string    `json:"rst"`
	Rcvd     string    `json:"rcvd"`
	RecInfo  string    `json:"recinfo"`
	RecInfo2 string    `json:"recinfo2"`
	RecInfo3 string    `json:"recinfo3"`
	RSTRcvd  string    `json:"rst_rcvd"`
	FreqKHz  float64   `json:"freq"`
	Mode     string    `json:"mode"`
	Band     string    `json:"band"`
	Stn      string    `json:"stn"`
	Period   int       `json:"period"`
	Time     time.Time `json:"time"` // zero = now
	Nr       int       `json:"nr"`   // zero = next serial
}

// toQSO builds a QSO from an entry, filling band/time defaults.
func (s *Session) toQSO(e Entry) *qso.QSO {
	q := &qso.QSO{
		Call: strings.ToUpper(strings.TrimSpace(e.Call)), RST: e.RST, Rcvd: strings.ToUpper(strings.TrimSpace(e.Rcvd)),
		RecInfo: strings.ToUpper(strings.TrimSpace(e.RecInfo)), RecInfo2: strings.ToUpper(strings.TrimSpace(e.RecInfo2)),
		RecInfo3: strings.ToUpper(strings.TrimSpace(e.RecInfo3)), FreqKHz: e.FreqKHz, Mode: strings.ToUpper(e.Mode),
		Band: e.Band, Stn: e.Stn, Period: e.Period, Time: e.Time, Nr: e.Nr, RSTRcvd: strings.TrimSpace(e.RSTRcvd),
		Operator: s.Operator(), OriginStnID: s.StationID,
	}
	if q.Time.IsZero() {
		q.Time = time.Now().UTC().Truncate(time.Second)
	}
	if q.Band == "" {
		if b, ok := band.FromKHz(q.FreqKHz); ok {
			q.Band = b.Name
		}
	}
	if q.Mode == "" && q.FreqKHz > 0 {
		if m, ok := s.Data.Plan.ModeAt(q.FreqKHz); ok {
			q.Mode = m
		}
	}
	if q.RST == "" {
		q.RST = scoring.DefaultRST(q.Mode)
	}
	if q.RSTRcvd == "" {
		q.RSTRcvd = scoring.DefaultRST(q.Mode)
	}
	if q.Period == 0 {
		q.Period = s.period(q.Time)
	}
	for _, name := range qso.ExchangeFields {
		p := q.ExchangeRef(name)
		*p = s.formatField(name, *p)
	}
	return q
}

// formatField applies FIELD_x_FORMAT_FX and default zone/number padding.
func (s *Session) formatField(name, v string) string {
	fr := s.Rules.Fields[name]
	if fr == nil || v == "" {
		return v
	}
	v = scoring.DefaultFormat(fr.Type, v)
	if fr.FormatFX != nil {
		env := s.Engine.Env().With(map[string]expr.Value{"$FIELDVALUE": v})
		if out, err := fr.FormatFX.EvalString(env); err == nil {
			return strings.ToUpper(out)
		}
	}
	return v
}

// period returns the contest period number for t (PERIOD contests).
func (s *Session) period(t time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.periodFrom(t, s.earliestLocked())
}

// PeriodAt is the contest period a QSO at t falls in; 0 without periods.
func (s *Session) PeriodAt(t time.Time) int { return s.period(t) }

// PeriodBounds returns the period at t with its start and end; n is 0 for
// contests without automatic periods.
func (s *Session) PeriodBounds(t time.Time) (n int, start, end time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	earliest := s.earliestLocked()
	n = s.periodFrom(t, earliest)
	if n == 0 {
		return 0, time.Time{}, time.Time{}
	}
	length := time.Duration(s.Rules.Periods.LengthMin) * time.Minute
	start = s.contestStart(t, earliest).Add(time.Duration(n-1) * length)
	return n, start, start.Add(length)
}

// earliestLocked is the time of the first QSO in the log (zero when it
// is empty), the start of contests without a fixed start hour.
func (s *Session) earliestLocked() time.Time {
	var first time.Time
	for _, q := range s.qsos {
		if first.IsZero() || q.Time.Before(first) {
			first = q.Time
		}
	}
	return first
}

// periodFrom numbers periods from 1 at the contest start, up to
// PERIOD_NUMBER or, for CALC_FROM_TIME, CONTEST_LENGTH / PERIOD_LENGTH.
// earliest is earliestLocked.
func (s *Session) periodFrom(t, earliest time.Time) int {
	p := s.Rules.Periods
	if p.LengthMin <= 0 || !p.Auto {
		return 0
	}
	n := int(t.Sub(s.contestStart(t, earliest)).Minutes())/p.LengthMin + 1
	last := p.Number
	if last == 0 && p.ContestMin > 0 {
		last = (p.ContestMin + p.LengthMin - 1) / p.LengthMin
	}
	if last > 0 && n > last {
		n = last
	}
	return max(n, 1)
}

// contestStart is when the contest containing t began:
// CONTEST_FIRST_HOUR UTC on t's day (or the day before), or for contests
// without a fixed start (CONTEST_FIRST_HOUR=-1, e.g. local evening
// contests) the full hour of the first QSO (earliest, or t when that is
// earlier), or with PERIOD_ALIGN the period boundary before it.
func (s *Session) contestStart(t, earliest time.Time) time.Time {
	t = t.UTC()
	p := s.Rules.Periods
	if p.FirstHour < 0 {
		first := t
		if !earliest.IsZero() && earliest.Before(first) {
			first = earliest
		}
		if p.Align && p.LengthMin > 0 {
			return first.UTC().Truncate(time.Duration(p.LengthMin) * time.Minute)
		}
		return first.UTC().Truncate(time.Hour)
	}
	start := time.Date(t.Year(), t.Month(), t.Day(), p.FirstHour, 0, 0, 0, time.UTC)
	if t.Before(start) {
		start = start.Add(-24 * time.Hour)
	}
	return start
}

// fixPeriodsLocked recomputes automatic periods, after a QSO time was
// edited or for logs written before floating starts were handled, and
// stores the QSOs whose period changed.
func (s *Session) fixPeriodsLocked() error {
	if p := s.Rules.Periods; p.LengthMin <= 0 || !p.Auto {
		return nil
	}
	var changed []*qso.QSO
	earliest := s.earliestLocked()
	for _, q := range s.qsos {
		if n := s.periodFrom(q.Time, earliest); n != q.Period {
			q.Period = n
			changed = append(changed, q)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return s.Store.SaveAll(changed)
}

// DefaultFreqKHz is the frequency to log on without a radio: the last
// QSO's, else the band plan's start of the contest's first band for its
// first mode.
func (s *Session) DefaultFreqKHz() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.qsos) - 1; i >= 0; i-- {
		if s.qsos[i].FreqKHz > 0 {
			return s.qsos[i].FreqKHz
		}
	}
	mode := ""
	if ms := s.Def.Modes(); len(ms) > 0 {
		mode = ms[0]
	}
	for _, name := range s.Def.Bands() {
		if f, ok := s.Data.Plan.DefaultKHz(name, mode); ok {
			return f
		}
	}
	return 0
}

// OwnLocation is the station's position for headings, distances and the
// world map: its grid square, else the country of its callsign.
func (s *Session) OwnLocation() (lat, lon float64, ok bool) {
	st := s.Station()
	if lat, lon, err := geo.LocatorToLatLon(st.Grid); err == nil {
		return lat, lon, true
	}
	if m, found := s.CTY.Lookup(st.Call); found {
		return m.Lat, m.Lon, true
	}
	return 0, 0, false
}

// CheckResult is shown while a call is being typed.
type CheckResult struct {
	Call       string            `json:"call"`
	Dupe       bool              `json:"dupe"`
	NewMults   []string          `json:"new_mults"`
	Invalid    string            `json:"invalid,omitempty"`
	Points     float64           `json:"points"`
	Country    string            `json:"country"`
	DXCC       string            `json:"dxcc"`
	Continent  string            `json:"continent"`
	CQZone     int               `json:"cq_zone"`
	ITUZone    int               `json:"itu_zone"`
	Bearing    float64           `json:"bearing"`
	DistanceKm float64           `json:"distance_km"`
	Partials   []string          `json:"partials"`
	NPlusOne   []string          `json:"n_plus_one"`
	InLog      []string          `json:"in_log"` // log partials
	Prefill    map[string]string `json:"prefill"`
	Warning    string            `json:"warning,omitempty"`
	WorkedOn   []string          `json:"worked_on"` // bands already worked (check window)
	// CallStatus classifies every call in Partials, NPlusOne and InLog for
	// colouring, relative to the band and mode of the entry.
	CallStatus map[string]CallStatus `json:"call_status"`
}

// CallStatus is how the check windows colour a call.
type CallStatus int

const (
	CallNotWorked CallStatus = iota // not in the log
	CallNeeded                      // in the log, but not yet on this band/mode
	CallDupe                        // already worked on this band/mode
)

// callStatusLocked classifies calls against the log, using the contest's
// dupe rule for the entry's band, mode and time.
func (s *Session) callStatusLocked(entry *qso.QSO, lists ...[]string) map[string]CallStatus {
	inLog := map[string]bool{}
	for _, x := range s.qsos {
		inLog[x.Call] = true
	}
	out := map[string]CallStatus{}
	for _, list := range lists {
		for _, call := range list {
			if _, done := out[call]; done {
				continue
			}
			switch {
			case !inLog[call]:
				out[call] = CallNotWorked
			case s.Engine.Preview(&qso.QSO{Call: call, Band: entry.Band, Mode: entry.Mode, Time: entry.Time,
				Period: entry.Period, FreqKHz: entry.FreqKHz}).Dupe:
				out[call] = CallDupe
			default:
				out[call] = CallNeeded
			}
		}
	}
	return out
}

// Check evaluates a partial entry without logging it.
func (s *Session) Check(e Entry) CheckResult {
	q := s.toQSO(e)
	r := CheckResult{Call: q.Call}
	if len(q.Call) >= 2 {
		r.Partials = s.SCP.Partial(q.Call, 40)
		r.NPlusOne = s.SCP.NPlusOne(q.Call, 20)
	}
	s.mu.Lock()
	for _, x := range s.qsos {
		if len(q.Call) >= 2 && strings.Contains(x.Call, q.Call) && !slices.Contains(r.InLog, x.Call) {
			r.InLog = append(r.InLog, x.Call)
		}
		if x.Call == q.Call && !slices.Contains(r.WorkedOn, x.Band+" "+x.Mode) {
			r.WorkedOn = append(r.WorkedOn, x.Band+" "+x.Mode)
		}
	}
	calc := s.Engine.Preview(q)
	r.CallStatus = s.callStatusLocked(q, r.Partials, r.NPlusOne, r.InLog)
	s.mu.Unlock()
	r.Dupe, r.Points = calc.Dupe, calc.Points
	if calc.Invalid {
		r.Invalid = calc.Reason
	}
	for i, m := range calc.Mults {
		if calc.IsNewMult(i + 1) {
			r.NewMults = append(r.NewMults, m)
		}
	}
	if m, ok := s.CTY.Lookup(q.Call); ok {
		r.Country, r.DXCC, r.Continent = m.Entity.Name, m.Entity.Prefix, m.Continent
		r.CQZone, r.ITUZone = m.CQZone, m.ITUZone
		r.Bearing, r.DistanceKm = s.pathTo(m.Lat, m.Lon)
	}
	if s.Def.Bool("PREFILL_ALLOWED", true) {
		r.Prefill = s.Prefill.Fill(q.Call, r.DXCC)
		s.historyPrefill(q.Call, r.Prefill)
	}
	if msg, ok := prefill.Check(s.Prefill.Warnings, q.Mode, q.FreqKHz); ok {
		r.Warning = msg
	}
	return r
}

// pathTo is the beam heading and distance from the own location to a
// point; both are 0 when the own location is unknown.
func (s *Session) pathTo(lat, lon float64) (deg, km float64) {
	ownLat, ownLon, ok := s.OwnLocation()
	if !ok {
		return 0, 0
	}
	return geo.Bearing(ownLat, ownLon, lat, lon), geo.DistanceKm(ownLat, ownLon, lat, lon)
}

// Bearing is the beam heading and distance to a call's country, from the
// country file alone (no check partials, unlike Check). ok is false when
// the country is unknown; deg and km are 0 when the own location is.
func (s *Session) Bearing(call string) (deg, km float64, country string, ok bool) {
	m, found := s.CTY.Lookup(strings.ToUpper(strings.TrimSpace(call)))
	if !found {
		return 0, 0, "", false
	}
	deg, km = s.pathTo(m.Lat, m.Lon)
	return deg, km, m.Entity.Name, true
}

// SpotStatus classifies a spotted call for the band map: invalid on this
// band or mode, a dupe, a new multiplier or a needed QSO. It only runs the
// scoring preview, so it is cheap enough for every spot on each refresh.
func (s *Session) SpotStatus(call string, khz float64) cluster.Status {
	q := s.toQSO(Entry{Call: call, FreqKHz: khz})
	s.mu.Lock()
	calc := s.Engine.Preview(q)
	s.mu.Unlock()
	switch {
	case calc.Invalid && (calc.Reason == scoring.ReasonBand || calc.Reason == scoring.ReasonMode):
		return cluster.StatusInvalid
	case calc.Dupe:
		return cluster.StatusDupe
	case calc.MultKey != 0:
		return cluster.StatusMult
	}
	return cluster.StatusNew
}

// historyPrefill copies exchange fields from an earlier QSO with the same
// call when FIELD_x_COPY is set.
func (s *Session) historyPrefill(call string, out map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.qsos) - 1; i >= 0; i-- {
		q := s.qsos[i]
		if q.Call != call {
			continue
		}
		for name, fr := range s.Rules.Fields {
			if v := q.Exchange(name); fr.Copy && v != "" {
				out[name] = v
			}
		}
		return
	}
}

// NextSerial returns the next sent serial for band/mode under QSO_NUMBER.
func (s *Session) NextSerial(bandName, mode string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextSerialLocked(bandName, mode)
}

func (s *Session) nextSerialLocked(bandName, mode string) int {
	rule := strings.ToUpper(s.Def.GetDefault("QSO_NUMBER", "ALL"))
	n := s.Def.Int("INITIAL_SERIAL_NUMBER", 1) - 1
	for _, q := range s.qsos {
		switch {
		case rule == "PER_BAND" && q.Band != bandName:
			continue
		case rule == "PER_MODE" && s.Engine.ContestMode(q.Mode) != s.Engine.ContestMode(mode):
			continue
		}
		n = max(n, q.Nr)
	}
	return n + 1
}

// Log validates and stores a new QSO.
func (s *Session) Log(e Entry) (*qso.QSO, error) {
	if s.ReadOnly {
		return nil, ErrReadOnly
	}
	q := s.toQSO(e)
	if !cty.IsValidCallsign(q.Call) {
		return nil, fmt.Errorf("%s: %s", scoring.ReasonCallsign, q.Call)
	}
	if q.Band == "" {
		return nil, ErrNoBand
	}
	if err := s.checkMandatory(q); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if q.Nr == 0 {
		q.Nr = s.nextSerialLocked(q.Band, q.Mode)
	}
	s.Engine.Add(q)
	if err := s.Store.Save(q); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.qsos = append(s.qsos, q)
	s.index(q)
	s.mu.Unlock()
	s.Events.Publish(EventQSO, q)
	return q, nil
}

func (s *Session) checkMandatory(q *qso.QSO) error {
	f := s.Engine.Fields(q)
	for name, fr := range s.Rules.Fields {
		if fr.Mandatory && q.Exchange(name) == "" && fr.TypeFor(f, s.Engine.Env()) != "" {
			return fmt.Errorf("%s: %s", scoring.ReasonFieldNeed, fr.Label)
		}
	}
	return nil
}

// Update replaces an edited QSO and re-scores.
func (s *Session) Update(q *qso.QSO) error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.byID[q.ID]
	if !ok {
		return fmt.Errorf("no QSO %d", q.ID)
	}
	if q.FreqKHz != old.FreqKHz {
		if b, ok := band.FromKHz(q.FreqKHz); ok {
			q.Band = b.Name
		}
	}
	if old.GUID != q.GUID {
		delete(s.byGUID, old.GUID)
	}
	*old = *q
	if err := s.Store.Save(old); err != nil {
		return err
	}
	s.index(old)
	return s.rescoreLocked()
}

// Delete removes a QSO and re-scores.
func (s *Session) Delete(id int) error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteLocked(id)
}

// DeleteGUID removes the QSO with a GUID (a delete from another network
// station); it does nothing when the log has no such QSO.
func (s *Session) DeleteGUID(guid string) error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.byGUID[guid]
	if !ok || guid == "" {
		return nil
	}
	return s.deleteLocked(q.ID)
}

func (s *Session) deleteLocked(id int) error {
	if err := s.Store.Delete(id); err != nil {
		return err
	}
	if q, ok := s.byID[id]; ok {
		delete(s.byGUID, q.GUID)
	}
	delete(s.byID, id)
	if i := slices.IndexFunc(s.qsos, func(q *qso.QSO) bool { return q.ID == id }); i >= 0 {
		s.qsos = slices.Delete(s.qsos, i, i+1)
	}
	s.Events.Publish(EventDelete, id)
	return s.rescoreLocked()
}

// Merge adds or replaces QSOs received from the network or an import,
// matching by GUID, then re-scores.
func (s *Session) Merge(in []*qso.QSO) (added int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var toSave []*qso.QSO
	for _, q := range in {
		c := *q
		if old, ok := s.byGUID[c.GUID]; ok && c.GUID != "" {
			c.ID = old.ID
			*old = c
			toSave = append(toSave, old)
			continue
		}
		c.ID = 0
		toSave = append(toSave, &c)
		added++
	}
	if err := s.Store.SaveAll(toSave); err != nil {
		return 0, err
	}
	for _, q := range toSave {
		if _, ok := s.byID[q.ID]; !ok {
			s.qsos = append(s.qsos, q) // new ids are above every id in the log
		}
		s.index(q)
	}
	return added, s.rescoreLocked()
}

// DeleteAll clears the log.
func (s *Session) DeleteAll() error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Store.DeleteAll(); err != nil {
		return err
	}
	s.qsos, s.byID, s.byGUID = nil, map[int]*qso.QSO{}, map[string]*qso.QSO{}
	return s.rescoreLocked()
}

// Message expands a function key message (key "1".."7", "INS", "PLUS")
// for run (CQ) or S&P mode. Stored log messages override the contest file.
func (s *Session) Message(key string, sp bool, e Entry) string {
	name := "CW_MESSAGE_" + key
	stored := "CWMessage" + key
	if sp {
		name, stored = "SP_"+name, "SP_"+stored
	}
	tpl := ""
	if msgs, err := s.Store.Messages(); err == nil {
		tpl = msgs[stored]
	}
	if strings.Contains(tpl, "$") {
		tpl = "" // saved in another program's message codes: use the contest's
	}
	if tpl == "" {
		tpl = s.Def.Get(name)
	}
	if tpl == "" && sp {
		tpl = s.Def.Get("CW_MESSAGE_" + key)
	}
	q := s.toQSO(e)
	if q.Nr == 0 {
		q.Nr = s.NextSerial(q.Band, q.Mode)
	}
	return macro.Expand(tpl, macro.Chain(s.Engine.Vars(q), macro.ControlResolver))
}

// MessageKey is a function key message: its key ("1"…"7", "INS",
// "PLUS") and its short name (F1…F7, Ins, +).
type MessageKey struct{ Key, Name string }

// MessageKeys are the function key messages in key order.
var MessageKeys = []MessageKey{
	{"1", "F1"}, {"2", "F2"}, {"3", "F3"}, {"4", "F4"}, {"5", "F5"}, {"6", "F6"}, {"7", "F7"},
	{"INS", "Ins"}, {"PLUS", "+"},
}

// RunID is the name the log stores the run (CQ) message under.
func (k MessageKey) RunID() string { return "CWMessage" + k.Key }

// SPID is the name the log stores the S&P message under.
func (k MessageKey) SPID() string { return "SP_CWMessage" + k.Key }

// Messages returns all message templates (stored overrides merged over the contest file).
func (s *Session) Messages() map[string]string {
	out := map[string]string{}
	for _, mk := range MessageKeys {
		k := mk.Key
		out[mk.RunID()] = s.Def.Get("CW_MESSAGE_" + k)
		out[mk.SPID()] = s.Def.GetDefault("SP_CW_MESSAGE_"+k, s.Def.Get("CW_MESSAGE_"+k))
	}
	if stored, err := s.Store.Messages(); err == nil {
		for k, v := range stored {
			if v != "" {
				out[k] = v
			}
		}
	}
	return out
}

// Export writes the log in a format of export.Formats: cabrillo, adif,
// text, csv, edi or summary.
func (s *Session) Export(w io.Writer, format string) error {
	s.mu.Lock()
	ctx := &export.Context{Def: s.Def, Engine: s.Engine, QSOs: slices.Clone(s.qsos)}
	s.mu.Unlock()
	return export.Write(w, ctx, format)
}

// Import merges QSOs from a file: format "cabrillo" (of this contest) or
// "adif" (also for ""). It returns the QSOs added and the lines that
// could not be read.
func (s *Session) Import(r io.Reader, format string) (int, []string, error) {
	if strings.EqualFold(format, "cabrillo") {
		return s.ImportCabrillo(r)
	}
	return s.ImportADIF(r)
}

// ImportADIF merges QSOs from an ADIF file.
func (s *Session) ImportADIF(r io.Reader) (int, []string, error) {
	qs, problems, err := export.ReadADIF(r)
	if err != nil {
		return 0, problems, err
	}
	n, err := s.Merge(qs)
	return n, problems, err
}

// ImportCabrillo merges QSOs from a Cabrillo file of this contest.
func (s *Session) ImportCabrillo(r io.Reader) (int, []string, error) {
	log, problems, err := export.ReadCabrillo(r, s.Def.Get("CABRILLO_LINE"))
	if err != nil {
		return 0, problems, err
	}
	n, err := s.Merge(log.QSOs)
	return n, problems, err
}

// Backup copies the log file to dir with a timestamped name (auto backup).
func (s *Session) Backup(dir string) (string, error) {
	name := strings.TrimSuffix(filepath.Base(s.Store.Path()), filepath.Ext(s.Store.Path()))
	dst := filepath.Join(dir, name+"_"+time.Now().UTC().Format("20060102_150405")+filepath.Ext(s.Store.Path()))
	out, err := logstore.Open(dst)
	if err != nil {
		return "", err
	}
	defer out.Close()
	h, _ := s.Store.Header()
	if err := out.SetHeader(h); err != nil {
		return "", err
	}
	msgs, _ := s.Store.Messages()
	if err := out.SetMessages(msgs); err != nil {
		return "", err
	}
	return dst, out.SaveAll(s.QSOs())
}

// BandModeOf returns band and mode labels for a QSO (helper for the UI).
func BandModeOf(q *qso.QSO) string { return q.Band + " " + q.Mode + " " + strconv.Itoa(q.Nr) }
