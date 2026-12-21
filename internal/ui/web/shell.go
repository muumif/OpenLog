package web

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/transport"
)

// Shell is the top-level UI handler. It serves the log chooser and
// settings (/api/app/...) itself and hands every other API call to the
// Server of the currently open log.
type Shell struct {
	Manager *app.Manager

	mux    *http.ServeMux
	static http.Handler

	mu     sync.Mutex
	server *Server // UI of the open log, rebuilt when the log or station changes
}

// NewShell builds the handler for m.
func NewShell(m *app.Manager) *Shell {
	sh := &Shell{Manager: m, mux: http.NewServeMux(), static: staticFiles()}
	routes := map[string]http.HandlerFunc{
		"GET /api/app":                 sh.appState,
		"GET /api/app/contests":        sh.contests,
		"POST /api/app/new":            sh.newLog,
		"POST /api/app/open":           sh.openLog,
		"POST /api/app/close":          sh.closeLog,
		"GET /api/app/settings":        sh.getSettings,
		"PUT /api/app/settings":        sh.putSettings,
		"GET /api/app/layout":          settingsLayout,
		"GET /api/app/ports":           sh.ports,
		"GET /api/app/audio-devices":   audioDevices,
		"GET /api/app/radios":          radioModels,
		"GET /api/app/worldmap":        sh.getWorldMap,
		"PUT /api/app/worldmap":        sh.putWorldMap,
		"GET /api/app/worldmap.png":    sh.worldMapPNG,
		"GET /api/app/worldmap/locate": sh.worldMapLocate,
		"GET /api/app/bandmap":         sh.getBandMapOpts,
		"PUT /api/app/bandmap":         sh.putBandMapOpts,
		"GET /api/app/solar":           sh.solarData,
		"GET /api/app/update":          sh.updateCheck,
		"GET /api/app/calendar":        sh.calendarList,
	}
	for pattern, h := range routes {
		sh.mux.HandleFunc(pattern, h)
	}
	return sh
}

func (sh *Shell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !LocalRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/api/app" || strings.HasPrefix(p, "/api/app/"):
		sh.mux.ServeHTTP(w, r)
	case strings.HasPrefix(p, "/api/") || p == "/ws":
		srv := sh.current()
		if srv == nil {
			fail(w, http.StatusConflict, errors.New("no log is open"))
			return
		}
		srv.ServeHTTP(w, r)
	default:
		sh.static.ServeHTTP(w, r)
	}
}

// LocalRequest rejects cross-site requests and DNS rebinding: the UI only
// calls the server from its own origin, addressed by IP or localhost.
func LocalRequest(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "localhost" && net.ParseIP(strings.Trim(host, "[]")) == nil {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "" || origin == "http://"+r.Host
}

// current returns the Server for the open log, or nil.
func (sh *Shell) current() *Server {
	ses, st := sh.Manager.Current()
	if ses == nil {
		return nil
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.server == nil || sh.server.Session != ses || sh.server.Station != st {
		sh.server = New(ses, st)
	}
	return sh.server
}

func (sh *Shell) appState(w http.ResponseWriter, r *http.Request) {
	res := map[string]any{
		"open":      false,
		"recent":    sh.Manager.Recent(),
		"log_dir":   sh.Manager.LogDir(),
		"last_call": sh.Manager.LastCall(), // proposed for a new log
		"settings":  sh.Manager.SettingsPath,
		"version":   export.ProgramVersion,
	}
	if data, err := sh.Manager.Data(); err != nil {
		res["data_error"] = "Contest definitions could not be loaded: " + err.Error()
	} else {
		res["data_dir"] = data.Dir
		if note := data.MissingNote(); note != "" {
			res["data_error"] = note
		}
	}
	if ses, _ := sh.Manager.Current(); ses != nil {
		res["open"] = true
		res["log"] = ses.Store.Path()
		res["contest"] = ses.Def.Name()
	}
	writeJSON(w, res)
}

func (sh *Shell) contests(w http.ResponseWriter, r *http.Request) {
	data, err := sh.Manager.Data()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	type contestInfo struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		General bool   `json:"general,omitempty"` // a general log, not a contest
	}
	out := make([]contestInfo, 0, len(data.Contests.Definitions))
	for _, d := range data.Contests.Definitions {
		out = append(out, contestInfo{d.ID, d.Name(), d.General()})
	}
	writeJSON(w, out)
}

func (sh *Shell) newLog(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Contest string          `json:"contest"`
		Path    string          `json:"path"`
		Station scoring.Station `json:"station"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Station.Call = strings.ToUpper(strings.TrimSpace(req.Station.Call))
	if req.Contest == "" || req.Station.Call == "" {
		fail(w, http.StatusUnprocessableEntity, errors.New("choose a contest and enter your callsign"))
		return
	}
	if err := sh.Manager.Create(req.Path, req.Contest, req.Station); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	sh.appState(w, r)
}

func (sh *Shell) openLog(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := sh.Manager.Open(req.Path); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	sh.appState(w, r)
}

func (sh *Shell) closeLog(w http.ResponseWriter, r *http.Request) {
	if err := sh.Manager.CloseLog(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sh.appState(w, r)
}

func (sh *Shell) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, sh.Manager.Settings())
}

// settingsLayout is how the settings and the contest and station dialogs
// are laid out (app.SettingsLayout, app.StationLayout), so the page draws
// them as the desktop app does.
func settingsLayout(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"settings": app.SettingsLayout(), "station": app.StationLayout})
}

func (sh *Shell) putSettings(w http.ResponseWriter, r *http.Request) {
	cfg := sh.Manager.Settings()
	if !readJSON(w, r, &cfg) {
		return
	}
	if err := sh.Manager.SetSettings(cfg); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, sh.Manager.Settings())
}

// audioDevices lists the capture devices for the recorder settings.
func audioDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := audio.ListInputs("")
	if err != nil || devs == nil {
		devs = []string{}
	}
	writeJSON(w, devs)
}

func (sh *Shell) ports(w http.ResponseWriter, r *http.Request) {
	ports, err := transport.ListSerial()
	if err != nil || ports == nil {
		ports = []string{}
	}
	writeJSON(w, ports)
}
