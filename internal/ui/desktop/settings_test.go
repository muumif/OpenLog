package desktop

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestKeyerSettingsHiding checks that each keyer type shows only the
// settings it uses, that "none" hides all but the type, and that hidden
// settings keep their values.
func TestKeyerSettingsHiding(t *testing.T) {
	a := test.NewTempApp(t)
	cfg := config.Defaults()
	cfg.Keyer.Type, cfg.Keyer.Port = "cat", "serial:/dev/cu.wk"
	ed := newSettingsEditor(a.NewWindow("s"), &cfg)
	ed.build()
	visible := func(path string) bool { return ed.rows[path][0].Visible() && ed.rows[path][1].Visible() }

	for _, c := range []struct {
		text  string // the choice shown
		shown []string
		gone  []string
	}{
		{"Through the radio (CAT)", []string{"keyer.wpm"}, []string{"keyer.port", "keyer.key_rts", "keyer.ptt", "keyer.paddle", "keyer.swap", "keyer.ptt_lead_ms", "keyer.ptt_tail_ms"}},
		{"WinKeyer", []string{"keyer.port", "keyer.wpm", "keyer.paddle", "keyer.swap", "keyer.ptt_lead_ms"}, []string{"keyer.key_rts", "keyer.ptt"}},
		{"Serial port (DTR/RTS keying)", []string{"keyer.port", "keyer.wpm", "keyer.key_rts", "keyer.ptt"}, []string{"keyer.paddle", "keyer.swap", "keyer.ptt_lead_ms"}},
		{"None", nil, []string{"keyer.port", "keyer.wpm", "keyer.paddle", "keyer.key_rts"}},
	} {
		ed.selects["keyer.type"].SetSelected(c.text)
		for _, p := range c.shown {
			if !visible(p) {
				t.Errorf("%s: %s hidden", c.text, p)
			}
		}
		for _, p := range c.gone {
			if visible(p) {
				t.Errorf("%s: %s shown", c.text, p)
			}
		}
		if !visible("keyer.type") {
			t.Errorf("%s: type hidden", c.text)
		}
	}
	ed.selects["keyer.type"].SetSelected("Through the radio (CAT)")
	if err := ed.save(); err != nil {
		t.Fatal(err)
	}
	if cfg.Keyer.Type != "cat" || cfg.Keyer.Port != "serial:/dev/cu.wk" {
		t.Errorf("saved %+v", cfg.Keyer)
	}
}

// TestSettingsSave checks that the dialog opens on the page of a section,
// that an empty device type shows as None, and that Save writes the
// choices' values, numbers included.
func TestSettingsSave(t *testing.T) {
	a := test.NewTempApp(t)
	cfg := config.Defaults()
	cfg.Rotator.Type = "" // older settings files: the same as none
	cfg.Radios[0].Model = "Icom IC-7300"
	cfg.Radios[1].Model = "Some Radio 9000" // not known to this version: kept
	ed := newSettingsEditor(a.NewWindow("s"), &cfg)
	ed.build()

	ed.open("Callsign lookup")
	if got := ed.pages.Selected().Text; got != "Network and services" {
		t.Errorf("Callsign lookup opened on page %q", got)
	}
	if got := ed.selects["rotator.type"].Selected; got != "None" {
		t.Errorf("empty rotator type shows %q", got)
	}
	if ed.rows["rotator.addr"][1].Visible() {
		t.Error("rotator address shown with no rotator")
	}
	if !ed.heads["Radio 1 connection details"].Visible() || !ed.rows["radios.0.port"][1].Visible() {
		t.Error("radio 1 port or details hidden with a model")
	}
	test.Tap(ed.folds["Radio 1 connection details"])
	if !ed.rows["radios.0.baud"][1].Visible() {
		t.Error("radio 1 details not opened")
	}
	addr := ed.entries["radios.0.civ_addr"]
	if addr.Text != "" {
		t.Errorf("the model's own CI-V address shows as %q", addr.Text)
	}
	addr.SetText("7G")
	if err := ed.save(); err == nil {
		t.Error("CI-V address 7G saved")
	}
	addr.SetText("7A")
	ed.selects["radios.0.model"].SetSelected("")
	if ed.heads["Radio 1 connection details"].Visible() || ed.rows["radios.0.port"][1].Visible() {
		t.Error("radio 1 port or details shown without a model")
	}
	ed.selects["radios.0.baud"].SetSelected("9600")
	ed.selects["lookup.service"].SetSelected("QRZ.com")
	ed.checks["auto_backup.enabled"].SetChecked(true)
	if err := ed.save(); err != nil {
		t.Fatal(err)
	}
	if cfg.Radios[0].CIVAddr != 0x7A {
		t.Errorf("CI-V address 7A saved as %#x", cfg.Radios[0].CIVAddr)
	}
	if cfg.Radios[0].Baud != 9600 || cfg.Lookup.Service != "qrz" || !cfg.AutoBackup.Enabled || cfg.Rotator.Type != "none" || cfg.Radios[1].Model != "Some Radio 9000" {
		t.Errorf("saved baud %d, lookup %q, backup %v, rotator %q, radio 2 %q", cfg.Radios[0].Baud, cfg.Lookup.Service, cfg.AutoBackup.Enabled, cfg.Rotator.Type, cfg.Radios[1].Model)
	}
}

// TestStationForm checks that the contest and station dialog edits the
// address lines and keeps fields it does not show.
func TestStationForm(t *testing.T) {
	test.NewTempApp(t)
	st := scoring.Station{Call: "ES2MU", Address: [3]string{"Street 1"}, ARRLRR: "X"}
	content, apply := stationForm(&st)
	var entries []*fieldEntry
	var find func(o fyne.CanvasObject)
	find = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *fieldEntry:
			entries = append(entries, x)
		case *fyne.Container:
			for _, k := range x.Objects {
				find(k)
			}
		case *container.Scroll:
			find(x.Content)
		}
	}
	find(content)
	for _, e := range entries {
		switch e.Text {
		case "Street 1":
			e.SetText("Street 2")
		case "ES2MU":
			e.SetText("ES2MU/P")
		}
	}
	apply()
	if st.Address[0] != "Street 2" || st.Call != "ES2MU/P" || st.ARRLRR != "X" {
		t.Errorf("saved %+v", st)
	}
}

// menuLabels lists a menu's items, "-" for a separator.
func menuLabels(m *fyne.Menu) string {
	var out []string
	for _, it := range m.Items {
		if it.IsSeparator {
			out = append(out, "-")
		} else {
			out = append(out, it.Label)
		}
	}
	return strings.Join(out, "|")
}
