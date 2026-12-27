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

// TestPartnerLine checks the P: line above the entry line: hidden
// without partners, then each partner's call as it is typed.
func TestPartnerLine(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cqww.opl"), "CQWW", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	p := u.view.partner
	p.refresh()
	if p.text.Visible() {
		t.Fatalf("no network, but the partner line shows %q", p.text.String())
	}
	for _, tc := range []struct {
		partners []app.PartnerCall
		want     string
	}{
		{[]app.PartnerCall{{Station: "RUN2", Online: true}}, "P:  RUN2 —"},
		{[]app.PartnerCall{{Station: "RUN2", Call: "DL1ABC", Online: true}}, "P:  RUN2 DL1ABC"},
		{[]app.PartnerCall{{Station: "MULT"}, {Station: "RUN2", Call: "W1AW", Online: true}}, "P:  MULT offline  RUN2 W1AW"},
	} {
		p.list = func() []app.PartnerCall { return tc.partners }
		p.refresh()
		if !p.text.Visible() || p.text.String() != tc.want {
			t.Errorf("partner line %q (shown %v), want %q", p.text.String(), p.text.Visible(), tc.want)
		}
	}
	p.list = func() []app.PartnerCall { return nil }
	p.refresh()
	if p.text.Visible() {
		t.Error("the partner line stays after the partners are gone")
	}
}
