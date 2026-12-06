package web

import (
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"strconv"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/worldmap"
)

// The world map is served by the Shell because its
// options are application settings.

// worldMapPNG draws the open log's world map: ?w=&h= in pixels, freq= and
// freq2= the kHz of radio 1 and 2 for spotters on the station's bands,
// call= and grid= (from the exchange) the station being worked, plain=1
// without country prefixes (the page moves those pictures, so that text
// is not magnified while the map zooms). The X-Map-Frame header gives the part of the earth shown (worldmap.Frame),
// so the page can move smoothly from the previous picture.
func (sh *Shell) worldMapPNG(w http.ResponseWriter, r *http.Request) {
	_, st := sh.Manager.Current()
	if st == nil {
		fail(w, http.StatusConflict, errors.New("no log is open"))
		return
	}
	q := r.URL.Query()
	size := func(key string, def int) int {
		n, err := strconv.Atoi(q.Get(key))
		if err != nil {
			return def
		}
		return max(16, min(4096, n))
	}
	var bands [2]string
	for i, key := range []string{"freq", "freq2"} {
		if khz, err := strconv.ParseFloat(q.Get(key), 64); err == nil {
			if b, ok := band.FromKHz(khz); ok {
				bands[i] = b.Name
			}
		}
	}
	var partner *app.Location
	if call := q.Get("call"); call != "" {
		l := st.Locate(r.Context(), call, q.Get("grid"))
		partner = &l
	}
	cfg := sh.Manager.Settings().WorldMap
	if q.Get("plain") == "1" {
		cfg.Prefixes = false
	}
	pic := st.WorldMap(r.Context(), image.Pt(size("w", 640), size("h", 320)), time.Now().UTC(), cfg, bands, partner)
	if f, err := json.Marshal(pic.Frame()); err == nil {
		w.Header().Set("X-Map-Frame", string(f))
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	png.Encode(w, pic.Image)
}

// worldMapLocate is the info bar: ?call=&grid= located, and the home
// station.
func (sh *Shell) worldMapLocate(w http.ResponseWriter, r *http.Request) {
	_, st := sh.Manager.Current()
	if st == nil {
		fail(w, http.StatusConflict, errors.New("no log is open"))
		return
	}
	res := map[string]any{"home": st.Home(r.Context())}
	if call := r.URL.Query().Get("call"); call != "" {
		res["partner"] = st.Locate(r.Context(), call, r.URL.Query().Get("grid"))
	}
	writeJSON(w, res)
}

func (sh *Shell) getWorldMap(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, sh.Manager.Settings().WorldMap)
}

// putWorldMap saves the map options (the desktop's context menu choices).
func (sh *Shell) putWorldMap(w http.ResponseWriter, r *http.Request) {
	var wm config.WorldMap
	if !readJSON(w, r, &wm) {
		return
	}
	wm.Zoom = worldmap.ClampZoom(wm.Zoom)
	if err := sh.Manager.UpdateSettings(func(s *config.Settings) { s.WorldMap = wm }); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, wm)
}
