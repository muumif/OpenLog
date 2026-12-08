// Package serverweb is the web admin page of the OpenLog network server
// (cmd/openlog-server): log, network, clusters, stations and chat. It
// only presents internal/server; the desktop server window
// (internal/ui/serverdesktop) offers the same.
package serverweb

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/web"
)

//go:embed static
var static embed.FS

// Handler serves the admin page and its API for srv.
type Handler struct {
	srv *server.Server
	mux *http.ServeMux
}

// New makes the admin page of srv.
func New(srv *server.Server) *Handler {
	h := &Handler{srv: srv, mux: http.NewServeMux()}
	sub, _ := fs.Sub(static, "static")
	h.mux.Handle("GET /", http.FileServerFS(sub))
	for pattern, f := range map[string]http.HandlerFunc{
		"GET /api/state":        h.state,
		"GET /api/contests":     h.contests,
		"POST /api/log/new":     h.newLog,
		"POST /api/log/open":    h.openLog,
		"POST /api/start":       h.start,
		"POST /api/stop":        h.stop,
		"PUT /api/config":       h.setConfig,
		"POST /api/chat":        h.chat,
		"POST /api/cluster/cmd": h.clusterCmd,
		"GET /api/default-path": h.defaultPath,
		"GET /ws":               h.ws,
	} {
		h.mux.HandleFunc(pattern, f)
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !web.LocalRequest(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	h.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// configView is the configuration as the page edits it: the password
// itself is never sent to the page.
type configView struct {
	server.Config
	HasPassword bool    `json:"has_password"`
	NewPassword *string `json:"new_password,omitempty"` // set: change ("" removes)
}

func (h *Handler) state(w http.ResponseWriter, r *http.Request) {
	cfg := h.srv.Config()
	has := cfg.Password != ""
	cfg.Password = ""
	writeJSON(w, map[string]any{
		"status":        h.srv.Status(),
		"config":        configView{Config: cfg, HasPassword: has},
		"stations":      h.srv.Stations(),
		"chat":          h.srv.Chat(),
		"clusters":      h.srv.Clusters(),
		"cluster_lines": h.srv.ClusterLines(),
		"nodes":         server.KnownNodes(),
		"spot_modes":    spotModes(),
		"version":       export.ProgramVersion,
	})
}

// spotModes are the choices of the spot filter, in order.
func spotModes() []map[string]string {
	out := make([]map[string]string, len(cluster.Modes))
	for i, m := range cluster.Modes {
		out[i] = map[string]string{"id": m, "label": cluster.ModeLabel(m)}
	}
	return out
}

func (h *Handler) contests(w http.ResponseWriter, r *http.Request) { writeJSON(w, h.srv.Contests()) }

func (h *Handler) defaultPath(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"path": h.srv.DefaultLogPath(r.URL.Query().Get("contest"))})
}

func (h *Handler) newLog(w http.ResponseWriter, r *http.Request) {
	var f server.NewLogForm
	if !readJSON(w, r, &f) {
		return
	}
	if err := h.srv.Create(f); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, h.srv.Status())
}

func (h *Handler) openLog(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := h.srv.OpenLog(req.Path); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, h.srv.Status())
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	if err := h.srv.Start(); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, h.srv.Status())
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	h.srv.Stop()
	writeJSON(w, h.srv.Status())
}

func (h *Handler) setConfig(w http.ResponseWriter, r *http.Request) {
	var v configView
	if !readJSON(w, r, &v) {
		return
	}
	cfg := v.Config
	cfg.Password = h.srv.Config().Password
	if v.NewPassword != nil {
		cfg.Password = *v.NewPassword
	}
	if err := h.srv.SetConfig(cfg); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, h.srv.Status())
}

func (h *Handler) chat(w http.ResponseWriter, r *http.Request) {
	var req struct{ To, Text string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := h.srv.SendChat(req.To, req.Text); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, req)
}

func (h *Handler) clusterCmd(w http.ResponseWriter, r *http.Request) {
	var req struct{ Node, Line string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := h.srv.ClusterCommand(req.Node, req.Line); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, req)
}

// ws streams the server's events.
func (h *Handler) ws(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch := h.srv.Events.Subscribe()
	defer h.srv.Events.Unsubscribe(ch)
	ctx := c.CloseRead(r.Context())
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
