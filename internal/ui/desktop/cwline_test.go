package desktop

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// cwView opens a log with the keyer settings given.
func cwView(t *testing.T, k config.Keyer) *logView {
	t.Helper()
	return contestView(t, "CQWW", k)
}

// contestView opens a new log of the contest, with the keyer k, in a
// window of Fyne's test driver.
func contestView(t *testing.T, contest string, k config.Keyer) *logView {
	t.Helper()
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if err := m.UpdateSettings(func(s *config.Settings) { s.Keyer = k }); err != nil {
		t.Fatal(err)
	}
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))
	if err := m.Create(filepath.Join(dir, "cw.opl"), contest, scoring.Station{Call: "ES2MU"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	return u.view
}

// cwText is the CW line's text split into its keyed and waiting parts.
func cwText(l *entryLine) (sent, waiting string) {
	for _, s := range l.cw.Segments {
		ts := s.(*widget.TextSegment)
		switch ts.Style.ColorName {
		case cwSentColor:
			sent += ts.Text
		case cwPendingColor:
			waiting += ts.Text
		}
	}
	return
}

// TestCWLine: with a serial keyer the line under the entry line shows
// the message with the keyed characters coloured and keeps its place
// when idle; with CAT keying, or the setting off, it is not there.
func TestCWLine(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // a "serial port" for the DTR keyer
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	k := config.Defaults().Keyer
	k.Type, k.Port = "serial", "tcp:"+ln.Addr().String()
	v := cwView(t, k)
	l := v.entry
	if !l.cw.Visible() {
		t.Fatal("no CW line with a serial keyer")
	}
	l.showCW(app.CWSent{Text: "CQ CQ ES2MU ES2MU", Sent: 0})
	if s, w := cwText(l); s != "" || w != "CQ CQ ES2MU ES2MU" {
		t.Errorf("nothing keyed: %q + %q", s, w)
	}
	l.showCW(app.CWSent{Text: "CQ CQ ES2MU ES2MU", Sent: 8})
	if s, w := cwText(l); s != "CQ CQ ES" || w != "2MU ES2MU" {
		t.Errorf("8 keyed: %q + %q", s, w)
	}
	screenshot(t, v.u, "cw-line.png")
	// A line longer than the entry line loses its start, never past the
	// character being keyed, and does not widen the entry block.
	width := l.content.MinSize().Width
	long := strings.Repeat("ES2MU ", 80)
	l.showCW(app.CWSent{Text: long, Sent: 10})
	if s, w := cwText(l); s != "" || w != long[10:] {
		t.Errorf("long line, 10 keyed: %q + %q", s, w)
	}
	l.showCW(app.CWSent{Text: long, Sent: len(long) - 5})
	s, w := cwText(l)
	if shown := s + w; len(shown) >= len(long) || !strings.HasSuffix(long, shown) || w != long[len(long)-5:] ||
		float32(len(shown))*fyne.MeasureText("M", theme.TextSize(), fyne.TextStyle{Bold: true, Monospace: true}).Width > l.cw.Size().Width {
		t.Errorf("long line, nearly keyed: %d of %d characters shown, %q waiting", len(shown), len(long), w)
	}
	if l.content.MinSize().Width != width {
		t.Errorf("a long CW line widened the entry block: %v, was %v", l.content.MinSize().Width, width)
	}
	l.showCW(app.CWSent{Text: "CQ CQ ES2MU ES2MU", Sent: 17}) // done: blanked after a moment
	if s, w := cwText(l); !l.cw.Visible() || s != "" || w != "" {
		t.Errorf("finished: visible %v, %q + %q", l.cw.Visible(), s, w)
	}

	for _, k := range []config.Keyer{{Type: "cat", ShowSent: true}, {Type: "serial", Port: "tcp:" + ln.Addr().String(), ShowSent: false}} {
		v := cwView(t, k)
		v.entry.showCW(app.CWSent{Text: "CQ", Sent: 1})
		if v.entry.cw.Visible() {
			t.Errorf("%s keyer, show %v: the CW line is there", k.Type, k.ShowSent)
		}
	}
}

// TestSteadyRow checks the info and CW rows keep the height of an empty
// line whatever they hold (the real fonts measure an empty RichText taller
// than monospace text), and that a hidden row takes no space.
func TestSteadyRow(t *testing.T) {
	test.NewTempApp(t)
	empty := widget.NewRichText().MinSize().Height
	r := widget.NewRichText()
	row := steady(r)
	mono := widget.RichTextStyleInline
	mono.TextStyle = fyne.TextStyle{Monospace: true}
	for _, segs := range [][]widget.RichTextSegment{nil, {&widget.TextSegment{Text: "Estonia (ES) EU", Style: mono}}} {
		r.Segments = segs
		r.Refresh()
		if h := row.MinSize().Height; h < empty {
			t.Errorf("%d segments: height %v, below an empty line's %v", len(segs), h, empty)
		}
	}
	r.Hide()
	if s := row.MinSize(); s != (fyne.Size{}) {
		t.Errorf("hidden row: %v", s)
	}
}
