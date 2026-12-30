package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/scoring"
)

// so2rView opens a CQWW log with the setup and entry line layout given.
func so2rView(t *testing.T, setup, layout string) *logView {
	t.Helper()
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	cfg := m.Settings()
	cfg.SO2R.Setup, cfg.SO2R.Layout = setup, layout
	if err := m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))
	if err := m.Create(filepath.Join(dir, "cqww.opl"), "CQWW", scoring.Station{Call: "ES5TV", Exchange: "15"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	return u.view
}

// chord runs the action bound to key with modifier mod, as the entry
// line does.
func chord(v *logView, key fyne.KeyName, mod fyne.KeyModifier) bool {
	return v.runChord(&desktop.CustomShortcut{KeyName: key, Modifier: mod})
}

// TestTwoEntryLines checks SO2R's two entry lines: a badge each, the
// frequency column and no mode box, the keys moving the keyboard and the
// transmitter, each radio's status in its own line, and a QSO logged
// from line 2 with line 2's frequency while line 1 keeps its call.
func TestTwoEntryLines(t *testing.T) {
	v := so2rView(t, config.SetupSO2R, "")
	if len(v.lines) != 2 || v.lines[0].badge == nil || v.lines[1].badge == nil {
		t.Fatalf("%d entry lines", len(v.lines))
	}
	if !hasColumn(v.cols, "freq") || hasColumn(v.cols, "mode") {
		t.Error("two entry lines: no frequency column, or a mode column not asked for")
	}
	if hasCanvasObject(v.u.Window.Content(), v.lines[0].mode) || hasCanvasObject(v.u.Window.Content(), v.lines[1].mode) {
		t.Error("a mode box with two entry lines")
	}
	if findMenuItem(v.u.Window.MainMenu(), "Other entry line  (\\)") == nil {
		t.Error("no Radio → Other entry line")
	}
	screenshot(t, v.u, "so2r-stacked.png")
	// Line 2 is half as far below line 1 as a VBox would put it.
	v.u.Window.Content().Refresh()
	d := fyne.CurrentApp().Driver()
	l1 := v.lines[0]
	gap := d.AbsolutePositionForObject(v.lines[1].call).Y - d.AbsolutePositionForObject(l1.call).Y - l1.call.Size().Height
	if vbox := l1.info.MinSize().Height + 2*theme.Padding(); gap > vbox/2+0.5 {
		t.Errorf("%.1f between the lines, want at most half of %.1f", gap, vbox)
	}

	// Without CAT a line's mode is in its radio's status.
	v.lines[1].mode.SetSelected("SSB")
	if v.radioLbl.Text != "Radio 1: no CAT, CW" || v.radio2Lbl.Text != "Radio 2: no CAT, SSB" {
		t.Errorf("status strip without CAT %q, %q", v.radioLbl.Text, v.radio2Lbl.Text)
	}
	v.lines[1].mode.SetSelected("CW")

	v.onRadio(app.RadioStatus{Radio: 1, State: radio.State{FreqA: 14025000}, Band: "20", Mode: "CW"})
	v.onRadio(app.RadioStatus{Radio: 2, State: radio.State{FreqA: 7012000}, Band: "40", Mode: "CW"})
	if v.lines[0].freq.Text != "14025.0" || v.lines[1].freq.Text != "7012.0" {
		t.Errorf("line frequencies %q and %q", v.lines[0].freq.Text, v.lines[1].freq.Text)
	}
	if v.radioLbl.Text != "Radio 1: 14025.0 CW" || v.radio2Lbl.Text != "Radio 2: 7012.0 CW" {
		t.Errorf("status strip %q, %q", v.radioLbl.Text, v.radio2Lbl.Text)
	}

	v.entry.call.SetText("OH2BH")
	v.entry.call.TypedRune('\\') // the other line
	if v.entry != v.lines[1] || v.st.Focus().Line != 2 || v.lines[0].call.Text != "OH2BH" {
		t.Fatalf("after \\: line %d, focus %+v, line 1 call %q", v.entry.radio, v.st.Focus(), v.lines[0].call.Text)
	}
	if v.lines[1].badge.bg.FillColor != theme.Color(theme.ColorNamePrimary) || v.lines[0].badge.bg.FillColor == theme.Color(theme.ColorNamePrimary) {
		t.Error("the badge of the line with the keyboard is not the one filled")
	}
	if !chord(v, fyne.KeyBackslash, fyne.KeyModifierControl) || v.st.Focus().TX != 2 || v.entry != v.lines[1] {
		t.Errorf("Ctrl+\\: focus %+v", v.st.Focus())
	}
	if !v.lines[1].badge.tx || v.lines[0].badge.tx || v.lines[1].badge.bg.StrokeWidth == 0 {
		t.Error("the TX mark is not on line 2 only")
	}
	v.entry.call.TypedRune('`')
	if !v.st.Focus().Stereo || v.stereoLbl.Text != "stereo" {
		t.Errorf("stereo: %+v %q", v.st.Focus(), v.stereoLbl.Text)
	}

	l2 := v.entry
	l2.call.SetText("DL1ABC")
	l2.order[1].SetText("14")
	if !chord(v, fyne.KeyReturn, fyne.KeyModifierControl) { // log without sending
		t.Fatal("Ctrl+Enter not bound")
	}
	qs := v.ses.QSOs()
	if len(qs) != 1 || qs[0].Call != "DL1ABC" || qs[0].Band != "40" {
		t.Fatalf("logged %+v", qs)
	}
	if l2.call.Text != "" || v.lines[0].call.Text != "OH2BH" {
		t.Errorf("after logging line 2: line 2 %q, line 1 %q", l2.call.Text, v.lines[0].call.Text)
	}

	if !chord(v, fyne.KeyLeft, fyne.KeyModifierControl) || v.entry != v.lines[0] || v.st.Focus().Line != 1 {
		t.Errorf("Ctrl+Left: line %d", v.entry.radio)
	}
	if !chord(v, fyne.KeyRight, fyne.KeyModifierControl) || v.entry != v.lines[1] {
		t.Errorf("Ctrl+Right: line %d", v.entry.radio)
	}
	v.lines[0].call.FocusGained() // a click in line 1
	if v.entry != v.lines[0] {
		t.Error("a click in line 1 did not give it the keyboard")
	}
}

// TestEntryLineLayouts checks that line 2 goes below line 1, or beside it
// with the setting, and that in SO2V the lines are VFOs A and B.
func TestEntryLineLayouts(t *testing.T) {
	for _, c := range []struct {
		setup, layout string
		side          bool
		names         [2]string
	}{
		{config.SetupSO2R, config.LayoutStacked, false, [2]string{"A", "B"}},
		{config.SetupSO2V, config.LayoutSide, true, [2]string{"A", "B"}},
	} {
		v := so2rView(t, c.setup, c.layout)
		v.u.Window.Content().Refresh()
		a, b := v.lines[0].content, v.lines[1].content
		pa, pb := fyne.CurrentApp().Driver().AbsolutePositionForObject(a), fyne.CurrentApp().Driver().AbsolutePositionForObject(b)
		if side := pb.X > pa.X+a.Size().Width/2 && pb.Y == pa.Y; side != c.side {
			t.Errorf("%s %s: line 2 at %v, line 1 at %v", c.setup, c.layout, pb, pa)
		}
		if v.lines[0].badge.name.Text != c.names[0] || v.lines[1].badge.name.Text != c.names[1] {
			t.Errorf("%s: badges %q %q", c.setup, v.lines[0].badge.name.Text, v.lines[1].badge.name.Text)
		}
		if c.side {
			screenshot(t, v.u, "so2v-side.png")
			if !strings.HasPrefix(v.radio2Lbl.Text, "VFO B") {
				t.Errorf("SO2V line 2's radio %q", v.radio2Lbl.Text)
			}
		}
	}
}

// TestOneEntryLine checks that with one radio nothing of the second line
// shows and \ does nothing.
func TestOneEntryLine(t *testing.T) {
	v := so2rView(t, config.SetupSO1R, "")
	if len(v.lines) != 1 || v.entry.badge != nil {
		t.Fatalf("%d lines, badge %v", len(v.lines), v.entry.badge != nil)
	}
	if findMenuItem(v.u.Window.MainMenu(), "Other entry line  (\\)") != nil {
		t.Error("Radio → Other entry line with one radio")
	}
	if !hasCanvasObject(v.u.Window.Content(), v.entry.mode) {
		t.Error("no mode box with one radio")
	}
	v.entry.call.SetText("OH2BH")
	v.entry.call.TypedRune('\\')
	chord(v, fyne.KeyRight, fyne.KeyModifierControl)
	if v.entry != v.lines[0] || v.entry.call.Text != "OH2BH" {
		t.Errorf("one line: %q", v.entry.call.Text)
	}
}

// TestWipeReleasesSerial checks that the serial number an entry line
// sent is held from the other line until the line is wiped.
func TestWipeReleasesSerial(t *testing.T) {
	v := so2rView(t, config.SetupSO2R, "")
	l1, l2 := v.lineOf(1), v.lineOf(2)
	l1.freq.SetText("14025.0")
	l2.freq.SetText("7025.0")
	l1.call.SetText("OH2BH")
	v.sendFrom(l1, "INS") // no keyer: the number is held all the same
	if l1.sent == nil {
		t.Fatal("line 1 sent no serial number")
	}
	other := func() int { return v.st.SerialFor(l2.entry()).Nr }
	if got := other(); got != l1.sent.Nr+1 {
		t.Fatalf("line 2 would send %d while line 1 holds %d", got, l1.sent.Nr)
	}
	held := l1.sent.Nr
	l1.wipe()
	if got := other(); got != held {
		t.Errorf("line 2 would send %d after line 1 was wiped, want %d", got, held)
	}
}

// hasCanvasObject reports whether target is in the container tree under o.
func hasCanvasObject(o, target fyne.CanvasObject) bool {
	if o == target {
		return true
	}
	switch c := o.(type) {
	case *fyne.Container:
		for _, child := range c.Objects {
			if hasCanvasObject(child, target) {
				return true
			}
		}
	case *container.Scroll:
		return hasCanvasObject(c.Content, target)
	}
	return false
}
