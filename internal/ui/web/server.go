// Package web serves the browser user interface: a JSON API over the
// session and station plus a WebSocket stream of events. Each window
// (entry, log, check, band map, cluster, summary, rate, multipliers,
// network) is a panel of the embedded single page application.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/stats"
)

//go:embed static
var static embed.FS

// Server is the HTTP UI.
type Server struct {
	Session *app.Session
	Station *app.Station
	mux     *http.ServeMux
}

// New builds the handler.
func New(s *app.Session, st *app.Station) *Server {
	srv := &Server{Session: s, Station: st, mux: http.NewServeMux()}
	srv.mux.Handle("/", staticFiles())
	routes := map[string]http.HandlerFunc{
		"GET /api/state":               srv.state,
		"POST /api/check":              srv.check,
		"POST /api/log":                srv.logQSO,
		"PUT /api/qso/{id}":            srv.updateQSO,
		"DELETE /api/qso/{id}":         srv.deleteQSO,
		"GET /api/qsos":                srv.qsos,
		"GET /api/summary":             srv.summary,
		"GET /api/rate":                srv.rate,
		"GET /api/stats":               srv.statistics,
		"GET /api/mults":               srv.mults,
		"GET /api/bandmap":             srv.bandmap,
		"DELETE /api/bandmap":          srv.clearBandmap,
		"GET /api/bandmap/next":        srv.nextSpot,
		"GET /api/bandchange":          srv.bandChange,
		"GET /api/clock":               srv.contestClock,
		"POST /api/message":            srv.message,
		"GET /api/messages":            srv.messages,
		"PUT /api/messages":            srv.setMessages,
		"POST /api/abort":              srv.abort,
		"POST /api/run":                srv.run,
		"POST /api/speed":              srv.speed,
		"POST /api/qsy":                srv.qsy,
		"POST /api/spot":               srv.spot,
		"GET /api/cluster":             srv.clusterState,
		"POST /api/cluster/connect":    srv.clusterConnect,
		"POST /api/cluster/send":       srv.clusterSend,
		"POST /api/cluster/disconnect": srv.clusterDisconnect,
		"POST /api/turn":               srv.turn,
		"POST /api/so2r/swap":          srv.so2rSwap,
		"POST /api/network/text":       srv.networkText,
		"GET /api/network":             srv.networkStations,
		"GET /api/network/link":        srv.networkLink,
		"POST /api/network/online":     srv.networkOnline,
		"POST /api/network/resync":     srv.networkResync,
		"POST /api/network/typing":     srv.networkTyping,
		"GET /api/network/partners":    srv.networkPartners,
		"POST /api/lookup":             srv.lookup,
		"POST /api/rate-call":          srv.rateCall,
		"GET /api/station":             srv.getStation,
		"PUT /api/station":             srv.setStation,
		"POST /api/rescore":            srv.rescore,
		"GET /api/export":              srv.export,
		"POST /api/import":             srv.importLog,
		"POST /api/operator":           srv.operator,
		"GET /api/radios":              radioModels,
		"GET /api/recorder":            srv.recorder,
		"POST /api/recorder/start":     srv.recorderStart,
		"POST /api/recorder/stop":      srv.recorderStop,
		"POST /api/qso/{id}/play":      srv.playQSO,
		"GET /ws":                      srv.ws,
	}
	for pattern, h := range routes {
		srv.mux.HandleFunc(pattern, h)
	}
	return srv
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// staticFiles serves the embedded single page application.
func staticFiles() http.Handler {
	sub, _ := fs.Sub(static, "static")
	return http.FileServer(http.FS(sub))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeStatus(w, code, map[string]string{"error": err.Error()})
}

func writeStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// readJSON decodes the request body into v; an empty body (the bodiless
// POSTs of app.js) leaves v as it is. A malformed body is answered with
// 400 and readJSON returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// fieldInfo describes an exchange field for the entry line.
type fieldInfo struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	MaxLength int    `json:"max_length"`
	Numeric   bool   `json:"numeric"`
	Mandatory bool   `json:"mandatory"`
	Note      bool   `json:"note,omitempty"` // free text: spaces and case kept
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	ses := s.Session
	var fields []fieldInfo
	for _, n := range qso.ExchangeFields {
		if f := ses.Rules.Fields[n]; f != nil && f.Visible {
			fields = append(fields, fieldInfo{Name: n, Label: f.Label, MaxLength: f.MaxLength, Numeric: f.Numeric,
				Mandatory: f.Mandatory, Note: ses.IsNote(n)})
		}
	}
	writeJSON(w, map[string]any{
		"contest": map[string]any{"id": ses.Def.ID, "name": ses.Def.Name(), "bands": ses.Def.Bands(), "modes": ses.Def.Modes(),
			"web": ses.Def.Get("CONTESTWEB"), "rules": ses.Def.Get("CONTESTRULES"), "mults": ses.Summary().MultNames,
			"general": ses.Def.General()},
		"fields":   fields,
		"station":  ses.Station(),
		"operator": ses.Operator(),
		"running":  s.Station.Running(),
		"show_cw":  s.Station.ShowsCW(),
		"readonly": ses.ReadOnly,
		"log":      ses.Store.Path(),
		"freq":     ses.DefaultFreqKHz(),
	})
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	var e app.Entry
	if !readJSON(w, r, &e) {
		return
	}
	writeJSON(w, s.Session.Check(e))
}

func (s *Server) logQSO(w http.ResponseWriter, r *http.Request) {
	var e app.Entry
	if !readJSON(w, r, &e) {
		return
	}
	warn := s.Station.BandChangeWarning(e) // logged anyway: the radio is already there
	q, err := s.Station.LogEntry(e)
	if err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, struct {
		*qso.QSO
		Warning string `json:"warning,omitempty"` // the band change rule broken
	}{q, warn})
}

// nextSpot is the next spot of a station still to work above (?up=1) or
// below ?freq= kHz on its band (Ctrl+Up / Ctrl+Down); 404 when there is
// none.
func (s *Server) nextSpot(w http.ResponseWriter, r *http.Request) {
	khz, _ := strconv.ParseFloat(r.URL.Query().Get("freq"), 64)
	e, ok := s.Station.BandMap.Next(khz, r.URL.Query().Get("up") == "1", true)
	if !ok {
		fail(w, 404, fmt.Errorf("no spot to work %s %.1f kHz", map[bool]string{true: "above", false: "below"}[r.URL.Query().Get("up") == "1"], khz))
		return
	}
	writeJSON(w, e)
}

// bandChange is where the station stands under the contest's band change
// rule (app.BandChangeState, "applies": false when it has none or it is
// not for the station now), with the band of the entry frequency ?freq=.
func (s *Server) bandChange(w http.ResponseWriter, r *http.Request) {
	b, ok := s.Station.BandChanges(time.Now())
	khz, _ := strconv.ParseFloat(r.URL.Query().Get("freq"), 64)
	entryBand := ""
	if bb, found := band.FromKHz(khz); found {
		entryBand = bb.Name
	}
	writeJSON(w, struct {
		app.BandChangeState
		Applies   bool   `json:"applies"`
		EntryBand string `json:"entry_band"`
	}{b, ok, entryBand})
}

// contestClock is the contest clock (app.ContestClock), "applies": false
// when the contest's times are not known or no contest is under way or
// near.
func (s *Server) contestClock(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Station.Clock(time.Now())
	writeJSON(w, struct {
		app.ContestClock
		Applies bool `json:"applies"`
	}{c, ok})
}

func (s *Server) updateQSO(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	var req struct {
		qso.QSO
		Base *qso.QSO // the QSO as it was when the edit was opened
	}
	if !readJSON(w, r, &req) {
		return
	}
	q := req.QSO
	q.ID = id
	if err := s.Session.UpdateFrom(req.Base, &q); err != nil {
		var c *app.EditConflict
		if errors.As(err, &c) {
			writeStatus(w, http.StatusConflict, map[string]any{"error": err.Error(), "now": c.Now})
			return
		}
		fail(w, 422, err)
		return
	}
	writeJSON(w, q)
}

func (s *Server) deleteQSO(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := s.Session.Delete(id); err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, map[string]int{"deleted": id})
}

func (s *Server) qsos(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Session.QSOs()) }

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	sum := s.Session.Summary()
	type row struct {
		scoring.SummaryRow
		Avg float64 `json:"avg"`
	}
	rows := make([]row, 0, len(sum.Rows))
	for _, r := range sum.Rows {
		rows = append(rows, row{r, r.AveragePoints()})
	}
	writeJSON(w, map[string]any{"rows": rows, "total": row{sum.Total, sum.Total.AveragePoints()}, "mult_names": sum.MultNames, "score": sum.Score})
}

func (s *Server) rate(w http.ResponseWriter, r *http.Request) {
	rate := s.Session.Rate(time.Now().UTC())
	writeJSON(w, map[string]any{"rate": rate, "rows": rate.Rows()})
}

func (s *Server) statistics(w http.ResponseWriter, r *http.Request) {
	qs := s.Session.QSOs()
	minOff := time.Duration(s.Session.Def.Int("MIN_OFF_TIME", 60)) * time.Minute
	writeJSON(w, map[string]any{
		"hourly":     stats.Hourly(qs),
		"operators":  stats.ByOperator(qs),
		"continents": stats.Continents(qs),
		"off_time":   stats.ComputeOffTime(qs, time.Time{}, time.Time{}, minOff),
	})
}

func (s *Server) mults(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Session.WorkedMults()) }

// bandmap lists the spots on ?band= (all bands without one) in the
// mode sections of the band map, each in the order ?sort= names (cluster.SortBy: freq, time, mult, call, mode,
// spots; "age" is time).
func (s *Server) bandmap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	order := cluster.ParseSort(q.Get("sort"))
	if q.Get("sort") == "age" {
		order = cluster.ByAge
	}
	if b := q.Get("band"); b != "" {
		spots := s.Station.BandMap.Band(b, order)
		cluster.GroupByMode(spots)
		writeJSON(w, spots)
		return
	}
	all := s.Station.BandMap.All()
	cluster.Sort(all, order)
	cluster.GroupByMode(all)
	writeJSON(w, all)
}

func (s *Server) message(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string    `json:"key"`
		Entry app.Entry `json:"entry"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res := map[string]any{}
	if req.Entry.Call != "" { // the page keeps the number for the QSO
		req.Entry.Sent = s.Station.SerialFor(req.Entry)
		res["sent"] = req.Entry.Sent
	}
	text, err := s.Station.SendMessage(req.Key, req.Entry)
	res["text"] = macro.Display(text)
	if err != nil {
		res["warning"] = err.Error()
	}
	writeJSON(w, res)
}

func (s *Server) messages(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Session.Messages()) }

func (s *Server) setMessages(w http.ResponseWriter, r *http.Request) {
	var m map[string]string
	if !readJSON(w, r, &m) {
		return
	}
	if err := s.Session.Store.SetMessages(m); err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, m)
}

func (s *Server) abort(w http.ResponseWriter, r *http.Request) {
	s.Station.Abort()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	var req struct{ Running bool }
	if !readJSON(w, r, &req) {
		return
	}
	s.Station.SetRunning(req.Running)
	writeJSON(w, map[string]bool{"running": req.Running})
}

func (s *Server) speed(w http.ResponseWriter, r *http.Request) {
	var req struct{ WPM, Delta int }
	if !readJSON(w, r, &req) {
		return
	}
	var wpm int
	var err error
	if req.WPM != 0 {
		wpm, err = s.Station.SetSpeed(req.WPM)
	} else {
		wpm, err = s.Station.AdjustSpeed(req.Delta)
	}
	switch {
	case errors.Is(err, app.ErrNoKeyer):
		fail(w, 409, err)
	case err != nil:
		fail(w, 422, err)
	default:
		writeJSON(w, map[string]int{"wpm": wpm})
	}
}

func (s *Server) qsy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Radio   int     `json:"radio"`
		FreqKHz float64 `json:"freq"`
		Mode    string  `json:"mode"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	switch err := s.Station.QSY(req.Radio, req.FreqKHz, req.Mode); {
	case errors.Is(err, app.ErrNoRadio):
		fail(w, 409, err)
	case err != nil:
		fail(w, 500, err)
	default:
		writeJSON(w, map[string]bool{"ok": true})
	}
}

func (s *Server) spot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Call    string  `json:"call"`
		FreqKHz float64 `json:"freq"`
		Comment string  `json:"comment"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Station.Spot(req.Call, req.FreqKHz, req.Comment); err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, req)
}

func (s *Server) clusterConnect(w http.ResponseWriter, r *http.Request) {
	var req struct{ Node string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Station.ConnectCluster(req.Node); err != nil {
		code := 502
		if errors.Is(err, app.ErrClusterOnServer) {
			code = 409
		}
		fail(w, code, err)
		return
	}
	writeJSON(w, map[string]string{"connected": req.Node})
}

// clusterState says where the spots come from on a network server
// (Station.ClusterVia): via is "" on none.
func (s *Server) clusterState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"via": s.Station.ClusterVia()})
}

func (s *Server) clusterSend(w http.ResponseWriter, r *http.Request) {
	var req struct{ Line string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Station.SendCluster(req.Line); err != nil {
		fail(w, 409, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) turn(w http.ResponseWriter, r *http.Request) {
	var req struct{ Azimuth float64 }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Station.Turn(req.Azimuth); err != nil {
		fail(w, 409, err)
		return
	}
	writeJSON(w, req)
}

func (s *Server) so2rSwap(w http.ResponseWriter, r *http.Request) {
	if err := s.Station.SO2R.SwapTX(); err != nil {
		fail(w, 500, err)
		return
	}
	tx, rx, st := s.Station.SO2R.Focus()
	writeJSON(w, map[string]any{"tx": tx, "rx": rx, "stereo": st})
}

func (s *Server) networkText(w http.ResponseWriter, r *http.Request) {
	var req struct{ To, Text string }
	if !readJSON(w, r, &req) {
		return
	}
	if s.Station.Net == nil {
		fail(w, 409, fmt.Errorf("this log is not on a network server"))
		return
	}
	if err := s.Station.Net.SendChat(req.To, req.Text); err != nil {
		fail(w, 409, err)
		return
	}
	writeJSON(w, req)
}

// clearBandmap removes every spot from the band map (Clear band map).
func (s *Server) clearBandmap(w http.ResponseWriter, r *http.Request) {
	s.Station.ClearBandMap()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) clusterDisconnect(w http.ResponseWriter, r *http.Request) {
	s.Station.DisconnectCluster()
	writeJSON(w, map[string]bool{"ok": true})
}

// networkLink is the station's link to the network server: joined false
// when the log is on none.
func (s *Server) networkLink(w http.ResponseWriter, r *http.Request) {
	if s.Station.Net == nil {
		writeJSON(w, map[string]any{"joined": false})
		return
	}
	st := s.Station.Net.Status()
	writeJSON(w, map[string]any{"joined": true, "state": st.State, "server": st.Server, "station": s.Station.Net.StationID()})
}

// networkOnline goes offline or back online (ONLINE / OFFLINE).
func (s *Server) networkOnline(w http.ResponseWriter, r *http.Request) {
	var req struct{ Online bool }
	if !readJSON(w, r, &req) {
		return
	}
	if s.Station.Net == nil {
		fail(w, http.StatusConflict, errors.New("this log is not on a network server"))
		return
	}
	s.Station.Net.SetOnline(req.Online)
	writeJSON(w, map[string]bool{"online": req.Online})
}

// networkResync compares the log with the server's (Compare logs).
func (s *Server) networkResync(w http.ResponseWriter, r *http.Request) {
	if err := s.Station.Resync(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// networkTyping passes the call being typed to the partner stations.
func (s *Server) networkTyping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Call string `json:"call"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.Station.Typing(req.Call)
	writeJSON(w, map[string]bool{"ok": true})
}

// networkPartners lists the partner stations and what each is typing.
func (s *Server) networkPartners(w http.ResponseWriter, r *http.Request) {
	p := s.Station.Partners()
	if p == nil {
		p = []app.PartnerCall{}
	}
	writeJSON(w, p)
}

func (s *Server) networkStations(w http.ResponseWriter, r *http.Request) {
	if s.Station.Net == nil {
		writeJSON(w, []any{})
		return
	}
	writeJSON(w, s.Station.Net.Stations())
}

// lookup asks QRZ.com / HamQTH for a call. With "cached" it answers at
// once from the saved answers ("saved": when it was fetched; 404 when
// there is none), so the page can show it while the service is asked.
// "page" is the call's page on the service.
func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Call   string
		Cached bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Station.Lookup == nil {
		fail(w, 409, fmt.Errorf("no lookup service configured"))
		return
	}
	if req.Cached {
		e, ok := s.Station.Lookup.Cached(req.Call)
		switch {
		case !ok:
			fail(w, 404, fmt.Errorf("%s: no saved answer", req.Call))
		case e.NotFound:
			fail(w, 404, fmt.Errorf("%w (saved %s)", lookup.ErrNotFound, e.Fetched.Format("2006-01-02")))
		default:
			writeJSON(w, struct {
				lookup.Result
				Page  string    `json:"page"`
				Saved time.Time `json:"saved"`
			}{e.Result, e.Result.Page(), e.Fetched})
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := s.Station.Lookup.Lookup(ctx, req.Call)
	if err != nil {
		fail(w, 404, err)
		return
	}
	writeJSON(w, struct {
		lookup.Result
		Page string `json:"page"`
	}{res, res.Page()})
}

// rateCall rates a call against the check partials list and the lookup
// service (app.Station.RateCall), for the entry line's border. With
// "cached" it rates from saved lookup answers only (RateCallCached) and
// answers an empty rating when there is none.
func (s *Server) rateCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Call   string
		Cached bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Cached {
		rating, _ := s.Station.RateCallCached(req.Call)
		writeJSON(w, map[string]any{"call": req.Call, "rating": rating})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, map[string]any{"call": req.Call, "rating": s.Station.RateCall(ctx, req.Call)})
}

func (s *Server) getStation(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Session.Station())
}

func (s *Server) setStation(w http.ResponseWriter, r *http.Request) {
	var st scoring.Station
	if !readJSON(w, r, &st) {
		return
	}
	if err := s.Session.SetStation(st); err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, st)
}

func (s *Server) rescore(w http.ResponseWriter, r *http.Request) {
	if err := s.Session.Rescore(); err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if _, ok := export.FindFormat(format); !ok {
		fail(w, 400, fmt.Errorf("unknown format %q", format))
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+export.FileName(s.Session.Def.ID, format))
	if err := s.Session.Export(w, format); err != nil {
		fail(w, 500, err)
	}
}

func (s *Server) importLog(w http.ResponseWriter, r *http.Request) {
	n, problems, err := s.Session.Import(r.Body, r.URL.Query().Get("format"))
	if err != nil {
		fail(w, 422, err)
		return
	}
	writeJSON(w, map[string]any{"imported": n, "problems": problems})
}

func (s *Server) operator(w http.ResponseWriter, r *http.Request) {
	var req struct{ Call string }
	if !readJSON(w, r, &req) {
		return
	}
	s.Session.SetOperator(req.Call)
	writeJSON(w, req)
}

func radioModels(w http.ResponseWriter, r *http.Request) {
	var names []string
	for _, m := range radio.Models() {
		names = append(names, m.Name)
	}
	bands := make([]string, 0, len(band.All))
	for _, b := range band.All {
		bands = append(bands, b.Name)
	}
	writeJSON(w, map[string]any{"models": names, "bands": bands})
}

// ws streams session events as JSON messages.
func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch := s.Session.Events.Subscribe()
	defer s.Session.Events.Unsubscribe(ch)
	ctx := c.CloseRead(r.Context())
	// radios that answered before the page connected: events come only on a change
	for _, rs := range s.Station.RadioStatuses() {
		if b, err := json.Marshal(app.Event{Type: app.EventRadio, Data: rs}); err == nil {
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = c.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = c.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
