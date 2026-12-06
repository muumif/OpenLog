package web

import (
	"net/http"
	"time"

	"github.com/muumif/openlog/internal/solar"
)

// solarAnswer is the Solar data panel: the reading's lines when there is
// one (OK), and the error of the last attempt to refresh it.
type solarAnswer struct {
	OK      bool       `json:"ok"`
	View    solar.View `json:"view"`
	Fetched time.Time  `json:"fetched"`
	Error   string     `json:"error,omitempty"`
}

// solarData is the solar-terrestrial reading (Manager.Solar), served by
// the Shell because it is shared by all logs.
func (sh *Shell) solarData(w http.ResponseWriter, r *http.Request) {
	st := sh.Manager.Solar().Get(r.Context())
	a := solarAnswer{OK: st.OK, Fetched: st.Fetched}
	if st.OK {
		a.View = st.Report.View()
	}
	if st.Err != nil {
		a.Error = st.Err.Error()
	}
	writeJSON(w, a)
}
