package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestGeneralLogEntry creates a general log from the chooser (listed
// first, without the contest rows), types a comment with spaces and
// lower case, logs the same call twice and sees "worked before".
func TestGeneralLogEntry(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.UpdateSettings(func(s *config.Settings) { s.LogDir = dir })

	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))

	u.showChooser()
	n := u.chooser.newLog
	if len(n.shown) == 0 || n.shown[0].ID != "general" || n.dialog != nil {
		t.Fatalf("chooser: first contest %v, dialog open %v", n.shown, n.dialog != nil)
	}
	screenshot(t, u, "chooser-general.png")
	n.search.SetText("cq ww")
	n.search.OnSubmitted(n.search.Text) // Enter: the first contest listed
	if n.Selected() != "cqww" || n.dialog == nil || n.General() || !n.category.Visible() {
		t.Errorf("Enter in the search: %q, dialog %v, category shown %v", n.Selected(), n.dialog != nil, n.category.Visible())
	}
	n.closeDialog()
	n.search.SetText("general")
	n.list.Select(0) // what a tap on the first row does
	if n.Selected() != "general" || n.dialog == nil || !n.General() || n.category.Visible() || n.band.Visible() || !n.call.Visible() {
		t.Fatalf("general log dialog: %q, open %v, general %v, category shown %v", n.Selected(), n.dialog != nil, n.General(), n.category.Visible())
	}
	if n.call.Text != "" {
		t.Errorf("callsign %q proposed without an earlier log", n.call.Text)
	}
	screenshot(t, u, "newlog-general.png")
	n.call.SetText("ES1ABC")
	n.create()
	if u.view == nil {
		t.Fatal("no log view after creating the general log")
	}
	v := u.view
	if !v.ses.Def.General() {
		t.Fatalf("created %s", v.ses.Def.ID)
	}

	comment := v.entry.fields["RECINFO"]
	name := v.entry.fields["RCVD"]
	if comment == nil || name == nil {
		t.Fatalf("entry fields %v", v.entry.fields)
	}
	enter := &fyne.KeyEvent{Name: fyne.KeyReturn}
	logOne := func(typeName bool) {
		test.Type(v.entry.call, "dl1abc")
		u.Window.Canvas().Focus(v.entry.call)
		if typeName {
			// ESM, first Enter: call + report go out, the report is
			// filled and the cursor moves on to the name
			v.entry.call.TypedKey(enter)
			if def := scoring.DefaultRST(v.entry.mode.Selected); v.entry.rstSnt.Text != def || v.entry.rstRcv.Text != def {
				t.Errorf("reports after the first Enter: %q / %q", v.entry.rstSnt.Text, v.entry.rstRcv.Text)
			}
			if u.Window.Canvas().Focused() != name {
				t.Fatalf("first Enter went to %v, want the name", u.Window.Canvas().Focused())
			}
			if n := len(v.ses.QSOs()); n != 0 {
				t.Fatalf("first Enter logged: %d QSOs", n)
			}
			test.Type(name, "hans")
			name.TypedRune(' ') // to the comment
		} else {
			v.entry.call.TypedRune(' ') // Space: to the name
			if u.Window.Canvas().Focused() != name {
				t.Fatalf("Space from the call went to %v", u.Window.Canvas().Focused())
			}
			if name.Text != "HANS" {
				t.Errorf("name %q, want HANS copied from the last QSO", name.Text)
			}
			name.TypedRune(' ') // to the comment
			// ESM, first Enter after Space: the exchange still goes out first
			comment.TypedKey(enter)
			if n := len(v.ses.QSOs()); n != 1 {
				t.Fatalf("Enter after Space logged without sending the exchange: %d QSOs", n)
			}
		}
		for _, r := range "Nice chat; 5 W + dipole" {
			comment.TypedRune(r)
		}
		v.entry.call.TypedKey(enter) // everything there: TU 73 and log
	}
	logOne(true)
	logOne(false)
	qs := v.ses.QSOs()
	if len(qs) != 2 || qs[1].Calc.Dupe {
		t.Fatalf("%d QSOs, second a dupe: %v", len(qs), len(qs) == 2 && qs[1].Calc.Dupe)
	}
	if qs[0].Rcvd != "HANS" || qs[0].RecInfo != "Nice chat; 5 W + dipole" {
		t.Errorf("name %q comment %q", qs[0].Rcvd, qs[0].RecInfo)
	}
	// Saving the edit window leaves the comment as typed.
	v.editQSO(qs[0])
	top := u.Window.Canvas().Overlays().Top()
	for _, o := range test.LaidOutObjects(top) {
		if b, ok := o.(*widget.Button); ok && b.Text == "Save" {
			test.Tap(b)
		}
	}
	if got := v.ses.QSOs()[0].RecInfo; got != qs[0].RecInfo || u.Window.Canvas().Overlays().Top() == top {
		t.Errorf("comment after the edit window: %q", got)
	}
	test.Type(v.entry.call, "dl1abc")
	info := ""
	for _, s := range v.entry.info.Segments {
		info += s.Textual()
	}
	if !strings.Contains(info, "WORKED BEFORE 2×") || strings.Contains(info, "DUPE") {
		t.Errorf("entry info %q", info)
	}
	v.refreshAll()
	screenshot(t, u, "log-general.png")

	// The next new log proposes the last log's callsign.
	u.showChooser()
	n = u.chooser.newLog
	n.Start("cqww")
	if n.call.Text != "ES1ABC" || !n.category.Visible() {
		t.Errorf("next log: callsign %q, category shown %v", n.call.Text, n.category.Visible())
	}
}
