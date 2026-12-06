package web

import (
	"context"
	"net/http"
	"time"

	"github.com/muumif/openlog/internal/export"
)

// updateAnswer is the update check for the browser UI.
type updateAnswer struct {
	Current string `json:"current"`
	Checked bool   `json:"checked"` // false: the check_updates setting is off and force was not given
	Latest  string `json:"latest,omitempty"`
	Newer   bool   `json:"newer"`
	URL     string `json:"url,omitempty"`
	Notes   string `json:"notes,omitempty"`
	Error   string `json:"error,omitempty"`
}

// updateCheck tells whether a newer OpenLog release is out
// (Manager.CheckUpdate). Without ?force=1 it asks only when the
// check_updates setting is on, and reuses this run's answer; with it, it
// asks GitHub again (the chooser's Check for updates button).
func (sh *Shell) updateCheck(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	a := updateAnswer{Current: export.ProgramVersion}
	if !force && !sh.Manager.Settings().CheckUpdates {
		writeJSON(w, a)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := sh.Manager.CheckUpdate(ctx, force)
	a.Checked = true
	if err != nil {
		a.Error = err.Error()
	} else {
		a.Latest, a.Newer, a.URL, a.Notes = res.Latest.Version, res.Newer, res.Latest.URL, res.Latest.Notes
	}
	writeJSON(w, a)
}
