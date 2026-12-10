package serverdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/desktop"
)

// TestUpdateNotice: the Network tab's Check for updates finds a newer
// release, which then shows under the header; the setting is saved.
func TestUpdateNotice(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v99.0.0","html_url":"https://example.org/r","body":"## Features\n\n- more"}`)
	}))
	defer gh.Close()
	dir := t.TempDir()
	d, err := app.LoadData(filepath.Join(dir, "data"), "")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(filepath.Join(dir, "server.json"), d)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.SetUpdateURL(gh.URL)

	a := test.NewTempApp(t)
	a.Settings().SetTheme(desktop.Theme())
	u := newUI(a, srv)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.start()
	if len(u.updateNote.Objects) != 0 {
		t.Fatal("update note before any check")
	}
	if !u.net.checkUpdates.Checked {
		t.Error("Check for updates at start is off by default")
	}

	u.checkUpdates()
	if len(u.updateNote.Objects) != 1 {
		t.Fatal("no update note after the check")
	}
	note := u.updateNote.Objects[0].(*fyne.Container).Objects[0].(*widget.Label).Text
	if !strings.Contains(note, "99.0.0 is available") {
		t.Errorf("update note %q", note)
	}
	u.refresh() // shown once
	if len(u.updateNote.Objects) != 1 {
		t.Errorf("%d update notes", len(u.updateNote.Objects))
	}

	u.net.checkUpdates.SetChecked(false)
	u.saveNetwork()
	if srv.Config().CheckUpdates {
		t.Error("check_updates still on after saving it off")
	}
}
