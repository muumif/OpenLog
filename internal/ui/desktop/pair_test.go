package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
)

// TestPairedRadioShown checks that the entry line follows the radio of the
// station this one is paired with, and keeps its last frequency and mode
// when that is lost.
func TestPairedRadioShown(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	d, err := app.LoadData(data, "")
	if err != nil {
		t.Skip("no reference data")
	}
	dir := t.TempDir()
	m, err := app.NewManagerData(filepath.Join(dir, "settings.json"), d)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	if err := m.Create(filepath.Join(dir, "wpx.opl"), "CQWW", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	rs := app.RadioStatus{Radio: 1, From: "RUN1", Band: "40", Mode: "SSB", State: radio.State{FreqA: 7100500, Mode: "SSB"}}
	v.onRadio(rs)
	check := func(label string) {
		t.Helper()
		if v.radioLbl.Text != label {
			t.Errorf("status bar %q, want %q", v.radioLbl.Text, label)
		}
		if e := v.entry.entry(); e.FreqKHz != 7100.5 {
			t.Errorf("entry line on %.1f", e.FreqKHz)
		}
	}
	check("Radio RUN1: 7100.5 SSB")
	rs.Lost = true
	v.onRadio(rs)
	check(noRadio)
}
