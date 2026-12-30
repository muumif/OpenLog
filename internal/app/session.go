package app

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/contest/expr"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/livescore"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/prefill"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/scp"
	"github.com/muumif/openlog/internal/so2r"
)

// Session is an open log with its contest rules.
type Session struct {
	Data    *Data
	Store   *logstore.Store
	Def     *contest.Definition
	Rules   *scoring.Rules
	CTY     *cty.Database
	Prefill *prefill.Set
	SCP     *scp.Database // master.scp or the exchange database calls
	Events  Bus

	// StationID identifies this computer in multi-op ("" in single-op).
	StationID string
	// ReadOnly prevents edits.
	ReadOnly bool

	// eng is replaced when the station changes, while others may be
	// reading the station from it without mu; its scoring state needs mu.
	eng atomic.Pointer[scoring.Engine]

	mu       sync.Mutex
	onLocal  func(LocalChange) // SetChangeHook
	serials  SerialSource      // SetSerialSource
	operator string            // current operator callsign (OP)
	qsos     []*qso.QSO        // in id order
	byID     map[int]*qso.QSO
	byGUID   map[string]*qso.QSO
	calls    *callIndex       // callsLocked; nil when the log has changed
	summary  *scoring.Summary // Summary; nil when the log has changed

	// scoreDue: ApplyRemote stored changes that are not scored yet;
	// scoreTimer does it (scoreLaterLocked).
	scoreDue   bool
	scoreTimer *time.Timer
	closed     bool

	backedUp *int64 // Store.Changes at the last AutoBackup; nil before the first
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

// NewMirrorLog creates or opens a station's copy of a network server's
// log, with the server's header (contest and station data, as
// Session.Header gives them).
func NewMirrorLog(data *Data, path string, header map[string]string) (*Session, error) {
	if data.Contests.Find(header[logstore.HdrContestName]) == nil {
		return nil, fmt.Errorf("the server's contest %q is not defined here", header[logstore.HdrContestName])
	}
	store, err := logstore.Open(path)
	if err != nil {
		return nil, err
	}
	if err := store.SetHeader(header); err != nil {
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
	if err := s.setup(); err != nil {
		store.Close()
		return nil, err
	}
	s.configure(stationFromHeader(h))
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
	s.engine().EvaluateAll(qsos)
	return s, nil
}

// engine is the scoring engine for the current station.
func (s *Session) engine() *scoring.Engine { return s.eng.Load() }

// setup compiles the contest's rules and finds the reference data. They
// do not depend on the station and stay the same while the log is open.
func (s *Session) setup() error {
	rules, err := scoring.Compile(s.Def)
	if err != nil {
		return err
	}
	ctyDB := s.Data.CountryFile(s.Def)
	s.Rules, s.CTY = rules, ctyDB
	s.Prefill = &prefill.Set{} // exchanges come from the log's own history
	s.SCP = s.Data.SCP
	if s.Def.Bool("SCP_DATABASE_DISABLE", false) {
		s.SCP = scp.New(nil)
	}
	return nil
}

// configure makes a new engine for the station.
func (s *Session) configure(st scoring.Station) {
	s.eng.Store(scoring.NewEngine(s.Rules, s.CTY, st))
}

// Close closes the log file.
func (s *Session) Close() error {
	s.mu.Lock()
	s.scoredLocked()
	s.closed = true
	s.mu.Unlock()
	return s.Store.Close()
}

// Station returns the configured station.
func (s *Session) Station() scoring.Station { return s.engine().Station() }

// SetStation updates the contest configuration and re-scores the log.
func (s *Session) SetStation(st scoring.Station) error {
	if err := s.Store.SetHeader(headerFromStation(s.Def, st)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configure(st)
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

// QSOs returns a copy of the log in id order. The QSOs are copies too:
// the log changes from other goroutines (re-scoring, the network link),
// so callers never share its records.
func (s *Session) QSOs() []*qso.QSO {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copiesLocked()
}

func (s *Session) copiesLocked() []*qso.QSO {
	s.scoredLocked()
	all := make([]qso.QSO, len(s.qsos))
	out := make([]*qso.QSO, len(s.qsos))
	for i, q := range s.qsos {
		all[i] = *q
		out[i] = &all[i]
	}
	return out
}

// index adds q to the lookup maps.
func (s *Session) index(q *qso.QSO) {
	s.staleLocked()
	s.byID[q.ID] = q
	if q.GUID != "" {
		s.byGUID[q.GUID] = q
	}
}

// QSO returns a copy of one QSO by id.
func (s *Session) QSO(id int) (*qso.QSO, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.byID[id]
	if !ok {
		return nil, false
	}
	c := *q
	return &c, true
}

// Summary returns the current score summary, which callers must not
// change: it is kept until the log changes.
func (s *Session) Summary() scoring.Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scoredLocked()
	if s.summary == nil {
		sum := s.engine().Summary()
		s.summary = &sum
	}
	return *s.summary
}

// LiveScore is the score report for the online scoreboards.
func (s *Session) LiveScore(now time.Time) livescore.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scoredLocked()
	return livescore.Build(s.Def, s.engine(), now)
}

// scoreDelay is how long changes from the network wait to be scored
// together. Scoring goes over the whole log, so a station back from
// offline would otherwise have it done for each of its QSOs.
const scoreDelay = 200 * time.Millisecond

// scoreLaterLocked has the log re-scored within scoreDelay, or as soon as
// a score is asked for (scoredLocked).
func (s *Session) scoreLaterLocked() {
	s.staleLocked()
	if s.scoreDue {
		return
	}
	s.scoreDue = true
	s.scoreTimer = time.AfterFunc(scoreDelay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.scoredLocked()
	})
}

// scoredLocked re-scores the log now if that is due.
func (s *Session) scoredLocked() {
	if !s.scoreDue || s.closed {
		return
	}
	s.scoreTimer.Stop()
	s.scoreDue = false
	if err := s.rescoreLocked(); err != nil {
		// Only the stored copy of the scores is behind: they are worked
		// out again whenever the log is opened.
		log.Printf("storing scores: %v", err)
	}
}

// ScoreAt returns the score of the QSOs logged before t (statistics).
func (s *Session) ScoreAt(t time.Time) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scoredLocked()
	var before []*qso.QSO
	for _, q := range s.qsos {
		if q.Time.Before(t) {
			before = append(before, q)
		}
	}
	return s.engine().SummaryOf(before).Score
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
	s.staleLocked() // the multipliers' QSOs change
	if s.scoreDue {
		s.scoreTimer.Stop()
		s.scoreDue = false
	}
	if err := s.fixPeriodsLocked(); err != nil {
		return err
	}
	before := make([]qso.Calc, len(s.qsos))
	for i, q := range s.qsos {
		before[i] = q.Calc
	}
	s.engine().EvaluateAll(s.qsos)
	var changed []*qso.QSO
	for i, q := range s.qsos {
		if q.Calc != before[i] {
			changed = append(changed, q)
		}
	}
	switch {
	case len(changed) == 0:
	case 2*len(changed) > len(s.qsos):
		if err := s.Store.SaveCalc(s.qsos); err != nil {
			return err
		}
	default:
		if err := s.Store.UpdateCalc(changed); err != nil {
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
	// Sent is the serial number a message already gave the other station
	// (SerialFor); Log uses it when Nr is 0.
	Sent *SentSerial `json:"sent,omitempty"`
	// Radio is the radio (1 or 2) the entry line works, which a missing
	// frequency and mode come from; 0 is radio 1.
	Radio   int `json:"radio,omitempty"`
	RecFile int `json:"-"` // the recorder's file and seconds into it, set by Station.LogEntry
	RecPos  int `json:"-"`
}

// SentSerial is a serial number sent on the air, and the sequence it
// counts in (Session.SerialKey).
type SentSerial struct {
	Nr  int    `json:"nr"`
	Key string `json:"key"`
	// Reserved tells that the network server reserved Nr for the entry
	// line, so no other line or station sends it.
	Reserved bool `json:"-"`
}

// SerialFor is the serial number an entry goes out with: the one sent
// before, as long as the entry's band and mode count in its sequence, else
// the next one. Front ends keep it in the entry until the QSO is logged or
// wiped, so that what is logged is what was sent: the next number can
// change in between, when the network link drops or another station's QSO
// arrives.
func (s *Session) SerialFor(e Entry) *SentSerial {
	q := s.toQSO(e)
	return s.serialFor(e, q)
}

func (s *Session) serialFor(e Entry, q *qso.QSO) *SentSerial {
	key := s.SerialKey(q.Band, q.Mode)
	if e.Sent != nil && e.Sent.Nr > 0 && e.Sent.Key == key {
		return e.Sent
	}
	nr, reserved := s.nextSerial(q.Band, q.Mode, e.Radio)
	return &SentSerial{Nr: nr, Key: key, Reserved: reserved}
}

// toQSO builds a QSO from an entry, filling band/time defaults.
func (s *Session) toQSO(e Entry) *qso.QSO {
	q := &qso.QSO{
		Call: strings.ToUpper(strings.TrimSpace(e.Call)), RST: e.RST, Rcvd: s.CleanExchange("RCVD", e.Rcvd),
		RecInfo: s.CleanExchange("RECINFO", e.RecInfo), RecInfo2: s.CleanExchange("RECINFO2", e.RecInfo2),
		RecInfo3: s.CleanExchange("RECINFO3", e.RecInfo3), FreqKHz: e.FreqKHz, Mode: strings.ToUpper(e.Mode),
		Band: e.Band, Stn: e.Stn, Period: e.Period, Time: e.Time, Nr: e.Nr, RSTRcvd: strings.TrimSpace(e.RSTRcvd),
		Operator: s.Operator(), OriginStnID: s.StationID, RecFile: e.RecFile, RecPos: e.RecPos,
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

// IsNote reports whether an exchange field (RCVD, RECINFO …) is free
// text (kind note): spaces, lower case and + = ; are kept as typed.
func (s *Session) IsNote(name string) bool {
	fr := s.Rules.Fields[name]
	return fr != nil && fr.Type == "NOTE"
}

// CleanExchange tidies a typed exchange value: trimmed, and upper case
// unless the field is a note.
func (s *Session) CleanExchange(name, v string) string {
	v = strings.TrimSpace(v)
	if s.IsNote(name) {
		return v
	}
	return strings.ToUpper(v)
}

// formatField applies FIELD_x_FORMAT_FX and default zone/number padding.
func (s *Session) formatField(name, v string) string {
	fr := s.Rules.Fields[name]
	if fr == nil || v == "" {
		return v
	}
	v = scoring.DefaultFormat(fr.Type, v)
	if fr.FormatFX != nil {
		env := s.engine().Env().With(map[string]expr.Value{"$FIELDVALUE": v})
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
func (s *Session) earliestLocked() time.Time { return s.callsLocked().earliest }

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
	// Worked counts the QSOs with this exact call in the log, and Last
	// is the latest of them: a general log shows them instead of dupes.
	Worked int      `json:"worked"`
	Last   *PastQSO `json:"last,omitempty"`
	// CallStatus classifies every call in Partials, NPlusOne and InLog for
	// colouring, relative to the band and mode of the entry.
	CallStatus map[string]CallStatus `json:"call_status"`
}

// PastQSO is an earlier QSO with a call, as the entry line shows it.
type PastQSO struct {
	Time time.Time `json:"time"`
	Band string    `json:"band"`
	Mode string    `json:"mode"`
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
	byCall := s.callsLocked().byCall
	out := map[string]CallStatus{}
	for _, list := range lists {
		for _, call := range list {
			if _, done := out[call]; done {
				continue
			}
			switch {
			case len(byCall[call]) == 0:
				out[call] = CallNotWorked
			case s.engine().Preview(&qso.QSO{Call: call, Band: entry.Band, Mode: entry.Mode, Time: entry.Time,
				Period: entry.Period, FreqKHz: entry.FreqKHz}).Dupe:
				out[call] = CallDupe
			default:
				out[call] = CallNeeded
			}
		}
	}
	return out
}

// InLogLimit is the most log partials Check returns (the check partials
// window shows 60 calls).
const InLogLimit = 60

// Check evaluates a partial entry without logging it.
func (s *Session) Check(e Entry) CheckResult {
	q := s.toQSO(e)
	r := CheckResult{Call: q.Call}
	if len(q.Call) >= 2 {
		r.Partials = s.SCP.Partial(q.Call, 40)
		r.NPlusOne = s.SCP.NPlusOne(q.Call, 20)
	}
	s.mu.Lock()
	idx := s.callsLocked()
	if len(q.Call) >= 2 {
		for _, c := range idx.calls {
			if strings.Contains(c, q.Call) {
				if r.InLog = append(r.InLog, c); len(r.InLog) == InLogLimit {
					break
				}
			}
		}
	}
	for _, x := range idx.byCall[q.Call] {
		if !slices.Contains(r.WorkedOn, x.Band+" "+x.Mode) {
			r.WorkedOn = append(r.WorkedOn, x.Band+" "+x.Mode)
		}
		r.Worked++
		if r.Last == nil || x.Time.After(r.Last.Time) {
			r.Last = &PastQSO{Time: x.Time, Band: x.Band, Mode: x.Mode}
		}
	}
	calc := s.engine().Preview(q)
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

// SpotStatus classifies a spotted call for the band map: our own call,
// invalid on this band or mode, a dupe, a new multiplier or a needed QSO.
// It only runs the scoring preview, so it is cheap enough for every spot
// on each refresh.
func (s *Session) SpotStatus(call string, khz float64) cluster.Status {
	if own := s.Station().Call; own != "" && strings.EqualFold(call, own) {
		return cluster.StatusOwn
	}
	q := s.toQSO(Entry{Call: call, FreqKHz: khz})
	s.mu.Lock()
	calc := s.engine().Preview(q)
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
	list := s.callsLocked().byCall[call]
	for i := len(list) - 1; i >= 0; i-- {
		q := list[i]
		for name, fr := range s.Rules.Fields {
			if v := q.Exchange(name); fr.Copy && v != "" {
				out[name] = v
			}
		}
		return
	}
}

// NextSerial returns the next sent serial for band/mode under QSO_NUMBER:
// on a network, the number the server reserved for this station.
func (s *Session) NextSerial(bandName, mode string) int {
	nr, _ := s.nextSerial(bandName, mode, 1)
	return nr
}

// nextSerial is NextSerial for entry line `line` (0 is line 1), and
// whether the serial source reserved it.
func (s *Session) nextSerial(bandName, mode string, line int) (int, bool) {
	s.mu.Lock()
	src := s.serials
	s.mu.Unlock()
	reserved, ok := 0, false
	if src != nil {
		reserved, ok = src(bandName, mode, max(line, 1)) // without s.mu: the source has its own lock
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok {
		return reserved, true
	}
	return s.nextSerialLocked(bandName, mode), false
}

// SerialSource gives the serial number reserved for band, mode and entry
// line (1 or 2), ok false for none.
type SerialSource func(bandName, mode string, line int) (nr int, ok bool)

// SetSerialSource sets where serial numbers come from before the log's
// own count (nil: the log only). It must not call back into the session.
func (s *Session) SetSerialSource(f SerialSource) {
	s.mu.Lock()
	s.serials = f
	s.mu.Unlock()
}

// NextID is the number the next QSO logged here gets (the QSO column).
func (s *Session) NextID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.qsos) == 0 {
		return 1
	}
	return s.qsos[len(s.qsos)-1].ID + 1
}

// SerialKey names the serial number sequence a band and mode count in
// under QSO_NUMBER: "" for one sequence (ALL), the band (PER_BAND) or
// the contest mode (PER_MODE).
func (s *Session) SerialKey(bandName, mode string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch strings.ToUpper(s.Def.GetDefault("QSO_NUMBER", "ALL")) {
	case "PER_BAND":
		return bandName
	case "PER_MODE":
		return s.engine().ContestMode(mode)
	}
	return ""
}

func (s *Session) nextSerialLocked(bandName, mode string) int {
	rule := strings.ToUpper(s.Def.GetDefault("QSO_NUMBER", "ALL"))
	n := s.Def.Int("INITIAL_SERIAL_NUMBER", 1) - 1
	for _, q := range s.qsos {
		switch {
		case rule == "PER_BAND" && q.Band != bandName:
			continue
		case rule == "PER_MODE" && s.engine().ContestMode(q.Mode) != s.engine().ContestMode(mode):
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
	if q.Nr == 0 {
		q.Nr = s.serialFor(e, q).Nr
	}
	s.mu.Lock()
	if q.Nr == 0 {
		q.Nr = s.nextSerialLocked(q.Band, q.Mode)
	}
	s.engine().Add(q)
	if err := s.Store.Save(q); err != nil {
		s.engine().EvaluateAll(s.qsos) // forget q
		s.mu.Unlock()
		return nil, err
	}
	s.qsos = append(s.qsos, q)
	s.index(q)
	hook, c, ev := s.onLocal, *q, *q
	s.mu.Unlock()
	s.Events.Publish(EventQSO, &ev)
	if hook != nil {
		hook(LocalChange{Put: []*qso.QSO{&c}})
	}
	ret := c
	return &ret, nil
}

func (s *Session) checkMandatory(q *qso.QSO) error {
	f := s.engine().Fields(q)
	for name, fr := range s.Rules.Fields {
		if fr.Mandatory && q.Exchange(name) == "" && fr.TypeFor(f, s.engine().Env()) != "" {
			return fmt.Errorf("%s: %s", scoring.ReasonFieldNeed, fr.Label)
		}
	}
	return nil
}

// EditConflict is returned by UpdateFrom when the QSO changed since the
// edit was opened. Nothing was saved.
type EditConflict struct {
	Now qso.QSO // the QSO as it is in the log now
}

func (e *EditConflict) Error() string {
	q := &e.Now
	return strings.Join(strings.Fields(fmt.Sprintf("Not saved: the QSO was changed meanwhile, to %s %s %s %s %s %s %s. Save again to replace that with yours",
		q.Call, q.RST, q.RSTRcvd, q.Rcvd, q.RecInfo, q.RecInfo2, q.RecInfo3)), " ")
}

// noteStation is the station ID a note written here is signed with: this
// station's in multi-op, else the one made from the computer's name.
func (s *Session) noteStation() string {
	if s.StationID != "" {
		return s.StationID
	}
	return DefaultStationID()
}

// Update replaces a QSO and re-scores.
func (s *Session) Update(q *qso.QSO) error { return s.update(nil, q) }

// UpdateFrom is Update for an edit that was opened when the QSO was base:
// it refuses with an EditConflict when the QSO changed since, at another
// station or in another window.
func (s *Session) UpdateFrom(base, q *qso.QSO) error { return s.update(base, q) }

func (s *Session) update(base, q *qso.QSO) error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	old, ok := s.byID[q.ID]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("no QSO %d", q.ID)
	}
	if base != nil {
		now := *old
		if now.GUID != base.GUID { // another QSO has got its number
			s.mu.Unlock()
			return errors.New("the QSO was deleted meanwhile")
		}
		was := *base
		was.Period = now.Period // follows from the other QSOs' times
		if !network.ToWire(&was).SameContact(network.ToWire(&now)) {
			s.mu.Unlock()
			return &EditConflict{Now: now}
		}
	}
	if q.FreqKHz != old.FreqKHz {
		if b, ok := band.FromKHz(q.FreqKHz); ok {
			q.Band = b.Name
		}
	}
	if q.Note != old.Note { // written here and now; changes from elsewhere keep theirs
		q.NoteBy, q.NoteTime = s.noteStation(), time.Now().UTC().Truncate(time.Second)
	}
	if err := s.Store.Save(q); err != nil {
		s.mu.Unlock()
		return err
	}
	if old.GUID != q.GUID {
		delete(s.byGUID, old.GUID)
	}
	*old = *q
	s.index(old)
	err := s.rescoreLocked()
	hook, c := s.onLocal, *old
	s.mu.Unlock()
	if hook != nil {
		hook(LocalChange{Put: []*qso.QSO{&c}})
	}
	return err
}

// Delete removes a QSO and re-scores.
func (s *Session) Delete(id int) error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	q, ok := s.byID[id]
	guid := ""
	if ok {
		guid = q.GUID
	}
	err := s.deleteLocked(id)
	hook := s.onLocal
	s.mu.Unlock()
	if hook != nil && err == nil && guid != "" {
		hook(LocalChange{Del: []string{guid}})
	}
	return err
}

// DeleteGUID removes the QSO with a GUID; it does nothing when the log
// has no such QSO.
func (s *Session) DeleteGUID(guid string) error {
	s.mu.Lock()
	q, ok := s.byGUID[guid]
	s.mu.Unlock()
	if !ok || guid == "" {
		return nil
	}
	return s.Delete(q.ID)
}

func (s *Session) deleteLocked(id int) error {
	if err := s.Store.Delete(id); err != nil {
		return err
	}
	s.unindexLocked(id)
	s.Events.Publish(EventDelete, id)
	return s.rescoreLocked()
}

// unindexLocked drops a QSO from the in-memory log.
func (s *Session) unindexLocked(id int) {
	s.staleLocked()
	if q, ok := s.byID[id]; ok {
		delete(s.byGUID, q.GUID)
	}
	delete(s.byID, id)
	if i := slices.IndexFunc(s.qsos, func(q *qso.QSO) bool { return q.ID == id }); i >= 0 {
		s.qsos = slices.Delete(s.qsos, i, i+1)
	}
}

// Merge adds or replaces QSOs from an import, matching by GUID, then
// re-scores. On a networked log they are sent to the server like
// QSOs logged here.
func (s *Session) Merge(in []*qso.QSO) (added int, err error) {
	s.mu.Lock()
	added, saved, err := s.mergeLocked(in)
	hook := s.onLocal
	var copies []*qso.QSO
	if hook != nil && err == nil {
		for _, q := range saved {
			c := *q
			copies = append(copies, &c)
		}
	}
	s.mu.Unlock()
	if len(copies) > 0 {
		hook(LocalChange{Put: copies})
	}
	return added, err
}

func (s *Session) mergeLocked(in []*qso.QSO) (added int, saved []*qso.QSO, err error) {
	if added, saved, err = s.storeLocked(in); err != nil {
		return 0, nil, err
	}
	return added, saved, s.rescoreLocked()
}

// storeLocked adds or replaces QSOs, matching by GUID, without scoring
// the log again.
func (s *Session) storeLocked(in []*qso.QSO) (added int, saved []*qso.QSO, err error) {
	var toSave []*qso.QSO
	for _, q := range in {
		c := *q
		if old, ok := s.byGUID[c.GUID]; ok && c.GUID != "" {
			c.ID = old.ID
			if c.RecFile == 0 { // recordings stay on the station that made them
				c.RecFile, c.RecPos = old.RecFile, old.RecPos
			}
			toSave = append(toSave, &c)
			continue
		}
		c.ID = 0
		toSave = append(toSave, &c)
		added++
	}
	if err := s.Store.SaveAll(toSave); err != nil {
		return 0, nil, err
	}
	for i, q := range toSave { // stored: now the log in memory follows
		if old, ok := s.byID[q.ID]; ok {
			*old = *q
			toSave[i] = old
		} else {
			s.qsos = append(s.qsos, q) // new ids are above every id in the log
		}
		s.index(toSave[i])
	}
	return added, toSave, nil
}

// LocalChange is a change made on this computer (logged, edited,
// deleted or imported QSOs), passed to the change hook. The QSOs are
// copies.
type LocalChange struct {
	Put []*qso.QSO
	Del []string // GUIDs
}

// SetChangeHook sets the function told about every local change, after
// it is stored (nil: none). Changes applied with ApplyRemote are not
// passed to it, so nothing is echoed back to the server.
func (s *Session) SetChangeHook(f func(LocalChange)) {
	s.mu.Lock()
	s.onLocal = f
	s.mu.Unlock()
}

// ApplyRemote stores changes decided elsewhere (by the network server):
// put replaces the QSO with the same GUID or adds it, del removes QSOs
// by GUID. It skips the read-only check and the change hook. QSOs that
// follow the log in time are scored at once, anything else within
// scoreDelay, together with what follows. When it fails, applying the same change again is safe.
func (s *Session) ApplyRemote(put []*qso.QSO, del []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range del {
		q, ok := s.byGUID[g]
		if !ok || g == "" {
			continue
		}
		if err := s.Store.Delete(q.ID); err != nil {
			return err
		}
		s.unindexLocked(q.ID)
		s.scoreLaterLocked()
	}
	if len(put) == 0 {
		return nil
	}
	if len(del) == 0 && s.appendsLocked(put) {
		return s.appendLocked(put)
	}
	if _, _, err := s.storeLocked(put); err != nil {
		return err
	}
	s.scoreLaterLocked()
	return nil
}

// appendsLocked reports whether every QSO in put is new to the log and
// no earlier than its last QSO: then scoring them one by one, as Log
// does, gives what a full re-score would, at a fraction of the cost.
func (s *Session) appendsLocked(put []*qso.QSO) bool {
	last := s.callsLocked().latest
	for _, q := range put {
		if _, ok := s.byGUID[q.GUID]; ok || q.GUID == "" || q.Time.Before(last) {
			return false
		}
		last = q.Time
	}
	return true
}

// appendLocked adds new QSOs at the end of the log, scoring each
// against the ones before it.
func (s *Session) appendLocked(put []*qso.QSO) error {
	add := make([]*qso.QSO, len(put))
	earliest := s.earliestLocked()
	for i, q := range put {
		c := *q
		c.ID = 0
		if earliest.IsZero() {
			earliest = c.Time
		}
		if s.Rules.Periods.LengthMin > 0 && s.Rules.Periods.Auto {
			c.Period = s.periodFrom(c.Time, earliest)
		}
		s.engine().Add(&c)
		add[i] = &c
	}
	if err := s.Store.SaveAll(add); err != nil {
		s.engine().EvaluateAll(s.qsos) // forget put
		return err
	}
	for _, q := range add {
		s.qsos = append(s.qsos, q)
		s.index(q)
	}
	s.Events.Publish(EventRescore, nil)
	return nil
}

// AssignGUIDs gives the QSOs that have no GUID one (logs of some other
// programs have none): stations on a network know a QSO by it.
func (s *Session) AssignGUIDs() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var fixed []*qso.QSO
	for _, q := range s.qsos {
		if q.GUID == "" {
			c := *q
			c.GUID = logstore.NewGUID()
			fixed = append(fixed, &c)
		}
	}
	if len(fixed) == 0 {
		return nil
	}
	if err := s.Store.SaveAll(fixed); err != nil {
		return err
	}
	for _, c := range fixed {
		q := s.byID[c.ID]
		q.GUID = c.GUID
		s.index(q)
	}
	return nil
}

// GUIDs lists the GUIDs of the log's QSOs.
func (s *Session) GUIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.qsos))
	for _, q := range s.qsos {
		out = append(out, q.GUID)
	}
	return out
}

// CountBy counts the QSOs logged by a network station.
func (s *Session) CountBy(stationID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, q := range s.qsos {
		if q.OriginStnID == stationID {
			n++
		}
	}
	return n
}

// QSOByGUID returns a copy of the QSO with a GUID.
func (s *Session) QSOByGUID(guid string) (qso.QSO, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q, ok := s.byGUID[guid]
	if !ok {
		return qso.QSO{}, false
	}
	return *q, true
}

// Header is the log's station data as header values, including the
// contest name: what a network server tells its stations.
func (s *Session) Header() map[string]string { return headerFromStation(s.Def, s.Station()) }

// SetHeader takes station data from header values (a network server's)
// and re-scores.
func (s *Session) SetHeader(h map[string]string) error { return s.SetStation(stationFromHeader(h)) }

// DeleteAll clears the log.
func (s *Session) DeleteAll() error {
	if s.ReadOnly {
		return ErrReadOnly
	}
	s.mu.Lock()
	if err := s.Store.DeleteAll(); err != nil {
		s.mu.Unlock()
		return err
	}
	var guids []string
	for _, q := range s.qsos {
		if q.GUID != "" {
			guids = append(guids, q.GUID)
		}
	}
	s.qsos, s.byID, s.byGUID = nil, map[int]*qso.QSO{}, map[string]*qso.QSO{}
	s.staleLocked()
	err := s.rescoreLocked()
	hook := s.onLocal
	s.mu.Unlock()
	if hook != nil && len(guids) > 0 {
		hook(LocalChange{Del: guids})
	}
	return err
}

// Message expands a function key message (key "1".."7", "INS", "PLUS")
// for run (CQ) or S&P mode. Stored log messages override the contest file.
func (s *Session) Message(key string, sp bool, e Entry) string {
	return s.MessageWith(key, sp, e, nil)
}

// MessageWith is Message with extra placeholders, which come first (nil
// for none): Station adds the other radio's.
func (s *Session) MessageWith(key string, sp bool, e Entry, extra macro.Resolver) string {
	return s.message(key, sp, e, extra, 0)
}

// maxMessageDepth bounds {f1} … {f12} inside messages, so messages that
// name each other cannot loop.
const maxMessageDepth = 3

// message expands one function key message; {fN} markers in it are
// replaced by message N's text (its own {log} marker included).
func (s *Session) message(key string, sp bool, e Entry, extra macro.Resolver, depth int) string {
	text := s.messageTemplate(key, sp, e, extra)
	var b strings.Builder
	for _, part := range macro.SplitControls(text) {
		if name := strings.Trim(part, "\x00"); strings.HasPrefix(part, "\x00") && macro.IsFKey(name) {
			if depth < maxMessageDepth {
				b.WriteString(s.message(name[1:], sp, e, extra, depth+1))
			}
			continue
		}
		b.WriteString(part)
	}
	return b.String()
}

// messageTemplate expands one message as stored, markers left in.
func (s *Session) messageTemplate(key string, sp bool, e Entry, extra macro.Resolver) string {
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
		q.Nr = s.serialFor(e, q).Nr
	}
	radio := macro.Map(map[string]string{"radio": strconv.Itoa(so2r.Num(e.Radio)), "otherfreq": ""})
	return macro.Expand(tpl, macro.Chain(extra, radio, s.engine().Vars(q), macro.ControlResolver))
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
	ctx := &export.Context{Def: s.Def, Engine: s.engine(), QSOs: s.copiesLocked()}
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

// ImportADIF merges QSOs from an ADIF file. An extra ADIF field the
// definition writes from one exchange field (adif: NAME: '{dx_name}')
// is read back into it, so a general log takes NAME and COMMENT from
// other loggers' files.
func (s *Session) ImportADIF(r io.Reader) (int, []string, error) {
	fill := map[string]string{}
	for _, k := range s.Def.All("ADIF_KEYS") {
		field, value, _ := strings.Cut(k, ";")
		if m := singlePlaceholder.FindStringSubmatch(value); m != nil && s.Def.Fields[m[1]] != "" {
			fill[strings.ToUpper(field)] = s.Def.Fields[m[1]]
		}
	}
	qs, problems, err := export.ReadADIFFields(r, fill)
	if err != nil {
		return 0, problems, err
	}
	for _, q := range qs {
		for _, name := range qso.ExchangeFields {
			if p := q.ExchangeRef(name); p != nil {
				*p = s.CleanExchange(name, *p)
			}
		}
	}
	n, err := s.Merge(qs)
	return n, problems, err
}

// singlePlaceholder matches a value that is one exchange field: "{dx_name}".
var singlePlaceholder = regexp.MustCompile(`^\{([a-z0-9_]+)\}$`)

// ImportCabrillo merges QSOs from a Cabrillo file of this contest.
func (s *Session) ImportCabrillo(r io.Reader) (int, []string, error) {
	log, problems, err := export.ReadCabrillo(r, s.Def.Get("CABRILLO_LINE"))
	if err != nil {
		return 0, problems, err
	}
	n, err := s.Merge(log.QSOs)
	return n, problems, err
}

// AutoBackup is Backup, unless nothing was written to the log since the
// last AutoBackup: then it does nothing and returns "". tag, when not
// "", goes in the file name (BackupName).
func (s *Session) AutoBackup(dir, tag string) (string, error) {
	s.mu.Lock()
	s.scoredLocked()
	last := s.backedUp
	s.mu.Unlock()
	n, err := s.Store.Changes()
	if err != nil {
		return "", err
	}
	if last != nil && *last == n {
		return "", nil
	}
	path, err := s.backup(dir, tag)
	if err == nil {
		s.mu.Lock()
		s.backedUp = &n // counted before the copy, so nothing is missed
		s.mu.Unlock()
	}
	return path, err
}

// Backup copies the log file to dir with a timestamped name.
func (s *Session) Backup(dir string) (string, error) { return s.backup(dir, "") }

// BackupTime is the time in a backup's file name, in UTC.
const BackupTime = "20060102_150405"

// BackupName is the file name of a backup of the log at path made at t:
// LOG_TIME.opl, or LOG_TAG_TIME.opl.
func BackupName(path, tag string, t time.Time) string {
	ext := filepath.Ext(path)
	name := strings.TrimSuffix(filepath.Base(path), ext)
	if tag != "" {
		name += "_" + tag
	}
	return name + "_" + t.UTC().Format(BackupTime) + ext
}

func (s *Session) backup(dir, tag string) (path string, err error) {
	dst := filepath.Join(dir, BackupName(s.Store.Path(), tag, time.Now()))
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("%s already exists", dst)
	}
	out, err := logstore.Open(dst)
	if err != nil {
		return "", err
	}
	defer func() {
		if err = errors.Join(err, out.Close()); err != nil {
			os.Remove(dst) // half a copy is no backup
			os.Remove(logstore.NotesPath(dst))
			path = ""
		}
	}()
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
