package web

import (
	"net/http"

	"github.com/muumif/openlog/internal/cluster"
)

// bandMapOpts are the band map's options as the page shows them (the
// desktop's band map context menu): its order, the mode filter's
// choices, the modes left out, and whether the log is on a network
// server (whose filter then decides the spots).
type bandMapOpts struct {
	Sorts     []choice `json:"sorts"`
	Sort      string   `json:"sort"`
	Modes     []choice `json:"modes"`
	Hide      []string `json:"hide"`
	Networked bool     `json:"networked"`
}

// choice is one option of a menu: the value saved and its label.
type choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func (sh *Shell) bandMapOpts() bandMapOpts {
	v := bandMapOpts{Sort: sh.Manager.BandMapSort().String(), Hide: cluster.CleanModes(sh.Manager.Settings().Cluster.HideModes)}
	for _, o := range cluster.SortOrders {
		v.Sorts = append(v.Sorts, choice{ID: o.String(), Label: o.Label()})
	}
	for _, m := range cluster.Modes {
		v.Modes = append(v.Modes, choice{ID: m, Label: cluster.ModeLabel(m)})
	}
	if _, st := sh.Manager.Current(); st != nil {
		v.Networked = st.Net != nil
	}
	return v
}

func (sh *Shell) getBandMapOpts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, sh.bandMapOpts())
}

// putBandMapOpts saves the options given: {"sort": "mult"} and/or
// {"hide": ["DG"]}.
func (sh *Shell) putBandMapOpts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Sort *string   `json:"sort"`
		Hide *[]string `json:"hide"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Sort != nil {
		if err := sh.Manager.SetBandMapSort(cluster.ParseSort(*req.Sort)); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	if req.Hide != nil {
		if err := sh.Manager.SetSpotFilter(*req.Hide); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, sh.bandMapOpts())
}
