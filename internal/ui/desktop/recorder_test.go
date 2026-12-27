package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// TestRecorderWindow starts and stops the recorder from its window (with
// a stand-in for ffmpeg), checks the timer, the tag on a QSO logged while
// recording and its Play recording item, and that a right-click anywhere
// in the window opens the menu leading to the recorder settings.
func TestRecorderWindow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in for ffmpeg")
	}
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
	cfg := m.Settings()
	cfg.Recorder.MicDevice = "mic"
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
	if err := m.Create(filepath.Join(dir, "cqww.opl"), "CQWW", scoring.Station{Call: "SM7IUN", Exchange: "14"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	defer u.closeView()
	v, p := u.view, u.view.recorder
	fake := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/bash\nfor a; do out=\"$a\"; done; : > \"$out\"; read -n 1 c\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	v.st.Recorder.Program = fake

	v.wm.show(winRecorder)
	if p.start.Disabled() || !p.stop.Disabled() || p.status.Text != "Stopped · about 29 MB per hour" {
		t.Errorf("stopped: start disabled %v, stop disabled %v, %q", p.start.Disabled(), p.stop.Disabled(), p.status.Text)
	}
	test.Tap(p.start)
	if !p.start.Disabled() || p.stop.Disabled() || p.status.Text != "Recording to rec00001.mp3 · about 29 MB per hour" {
		t.Errorf("recording: %q", p.status.Text)
	}
	screenshot(t, u, "recorder.png")
	if p.elapsed.Text != "0:00:00" {
		t.Errorf("timer = %q", p.elapsed.Text)
	}
	if c := u.Window.Canvas(); c.Focused() != v.entry.call {
		t.Error("focus did not return to the call field")
	}

	q, err := v.st.LogEntry(app.Entry{Call: "K1ABC", Rcvd: "5", Mode: "CW", FreqKHz: 14025})
	if err != nil {
		t.Fatal(err)
	}
	if q.RecFile != 1 {
		t.Errorf("QSO logged while recording: file %d", q.RecFile)
	}
	if menuLabels(v.rowMenu(q)) != "Edit QSO…|Note on QSO…|Play recording|-|Exclude from score (X-QSO)|Look up callsign" {
		t.Errorf("row menu of a recorded QSO: %s", menuLabels(v.rowMenu(q)))
	}
	if !strings.Contains(menuLabels(p.menu()), "Start recording") || p.menu().Items[0].Disabled == p.menu().Items[1].Disabled {
		t.Errorf("recorder menu while recording: %s", menuLabels(p.menu()))
	}
	test.Tap(p.stop)
	if p.start.Disabled() || p.status.Text != "Stopped · last file rec00001.mp3" {
		t.Errorf("after Stop: %q", p.status.Text)
	}
	if _, err := os.Stat(filepath.Join(dir, "recordings", "cqww", "rec00001.mp3")); err != nil {
		t.Errorf("recording not beside the log: %v", err)
	}
	q, _ = v.st.LogEntry(app.Entry{Call: "K2ABC", Rcvd: "5", Mode: "CW", FreqKHz: 14025})
	if q.RecFile != 0 || strings.Contains(menuLabels(v.rowMenu(q)), "Play recording") {
		t.Errorf("QSO logged after Stop: file %d", q.RecFile)
	}

	// A right-click on a button and on the text opens the menu.
	c := u.Window.Canvas()
	d := fyne.CurrentApp().Driver()
	for _, o := range []fyne.CanvasObject{p.start, p.status} {
		at := d.AbsolutePositionForObject(o).AddXY(4, 4)
		tgt := clickTarget(c, at)
		sec, ok := tgt.(fyne.SecondaryTappable)
		if !ok {
			t.Fatalf("a right-click on %T reaches %T, which takes no right-click", o, tgt)
		}
		sec.TappedSecondary(&fyne.PointEvent{AbsolutePosition: at})
		menu := c.Overlays().Top()
		if menu == nil {
			t.Fatalf("a right-click on %T opened no menu", o)
		}
		c.Overlays().Remove(menu)
	}
	if got := menuLabels(p.menu()); got != "Start recording|Stop recording|-|Open recordings folder|-|Recorder settings…" {
		t.Fatalf("menu: %s", got)
	}
	items := p.menu().Items
	items = items[len(items)-1:]
	// Its item opens the settings on the Recorder tab.
	items[0].Action()
	screenshot(t, u, "settings-recorder.png")
	tabs := findAppTabs(c.Overlays().Top())
	if tabs == nil || tabs.Selected().Text != "Recorder" {
		t.Fatal("Recorder settings… did not open the Recorder tab")
	}
	c.Overlays().Remove(c.Overlays().Top())
}

// findAppTabs finds the tabs inside a dialog.
func findAppTabs(o fyne.CanvasObject) *container.AppTabs {
	switch x := o.(type) {
	case *container.AppTabs:
		return x
	case *fyne.Container:
		for _, k := range x.Objects {
			if f := findAppTabs(k); f != nil {
				return f
			}
		}
	case fyne.Widget:
		for _, k := range test.WidgetRenderer(x).Objects() {
			if f := findAppTabs(k); f != nil {
				return f
			}
		}
	}
	return nil
}

// TestBitrateEstimate shows the disk space an hour takes next to the
// bitrate, following the choice.
func TestBitrateEstimate(t *testing.T) {
	a := test.NewTempApp(t)
	cfg := config.Defaults()
	cfg.Recorder.BitrateKbps = 64
	ed := newSettingsEditor(a.NewWindow("s"), &cfg)
	ed.build()
	in := ed.rows["recorder.bitrate_kbps"][1].(*fyne.Container)
	var est *widget.Label
	for _, o := range in.Objects {
		if l, ok := o.(*widget.Label); ok {
			est = l
		}
	}
	if est == nil || est.Text != "about 29 MB per hour" {
		t.Fatalf("64 kbps: %v", est)
	}
	ed.selects["recorder.bitrate_kbps"].SetSelected("128")
	if est.Text != "about 58 MB per hour" {
		t.Errorf("128 kbps: %q", est.Text)
	}
	if !strings.Contains(diskPerHour(0), "29") {
		t.Error("no bitrate set: not the default's estimate")
	}
}
