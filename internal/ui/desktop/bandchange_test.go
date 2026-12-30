package desktop

import (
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
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/scoring"
)

// TestBandChangeAndNextSpot shows YOTA's 10-minute rule in the status bar
// while running, and tunes to the next spot to work with Ctrl+Up / Ctrl+Down.
func TestBandChangeAndNextSpot(t *testing.T) {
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
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))
	if err := m.Create(filepath.Join(dir, "yota.opl"), "yota", scoring.Station{Call: "ES5TV", Exchange: "17"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	if v.bandLbl == nil || v.contestLbl == nil {
		t.Fatal("no band change or contest clock label for YOTA")
	}

	t0 := time.Now().UTC().Truncate(time.Second)
	if _, err := v.st.LogEntry(app.Entry{Call: "OH2BH", Rcvd: "17", Mode: "CW", FreqKHz: 14025, Time: t0}); err != nil {
		t.Fatal(err)
	}
	v.entry.freq.SetText("14025.0")
	v.updateBandChange(t0.Add(2 * time.Minute))
	if !v.bandLbl.Visible() || v.bandLbl.Text != "Stay on 20 m 8:00" || v.bandLbl.Importance != widget.MediumImportance {
		t.Errorf("running on 20 m: %q %v", v.bandLbl.Text, v.bandLbl.Importance)
	}
	v.entry.freq.SetText("7025.0") // the entry line is on 40 m: logging now breaks the rule
	v.updateBandChange(t0.Add(2 * time.Minute))
	if v.bandLbl.Importance != widget.DangerImportance {
		t.Errorf("entry on 40 m: %v", v.bandLbl.Importance)
	}
	v.updateBandChange(t0.Add(10 * time.Minute))
	if v.bandLbl.Text != "Band change OK" || v.bandLbl.Importance != widget.SuccessImportance {
		t.Errorf("after 10 minutes: %q %v", v.bandLbl.Text, v.bandLbl.Importance)
	}
	v.st.SetRunning(v.entry.radio, false)
	v.updateBandChange(t0.Add(2 * time.Minute))
	if v.bandLbl.Visible() {
		t.Error("S&P: the rule is for run stations")
	}

	now := time.Now().UTC()
	v.st.BandMap.Add(cluster.Spot{Call: "K1XM", FreqKHz: 14030, Spotter: "K1TTT", Time: now})
	v.st.BandMap.Add(cluster.Spot{Call: "DL1ABC", FreqKHz: 14040, Spotter: "K1TTT", Time: now})
	v.st.BandMap.Add(cluster.Spot{Call: "OH2BH", FreqKHz: 14050, Spotter: "K1TTT", Time: now}) // worked: skipped
	v.entry.freq.SetText("14025.0")
	for _, want := range []string{"K1XM", "DL1ABC"} {
		v.nextSpot(true)
		if v.entry.call.Text != want {
			t.Errorf("next spot up: %q, want %s", v.entry.call.Text, want)
		}
	}
	if v.entry.freq.Text != "14040.0" {
		t.Errorf("frequency %q", v.entry.freq.Text)
	}
	v.nextSpot(true)
	if !strings.HasPrefix(v.entry.status.Text, "no spot to work above") {
		t.Errorf("past the last spot: status %q", v.entry.status.Text)
	}
	v.nextSpot(false)
	if v.entry.call.Text != "K1XM" {
		t.Errorf("next spot down: %q", v.entry.call.Text)
	}
}

// TestContestClockText words the contest clock before, during and after
// the contest, with the operating time where it is limited.
func TestContestClockText(t *testing.T) {
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	c := app.ContestClock{Start: start, End: start.Add(48 * time.Hour), MaxOperating: 36 * time.Hour}
	tests := []struct {
		now      time.Duration // from the start
		operated time.Duration
		want     string
		imp      widget.Importance
	}{
		{-65 * time.Minute, 0, "Starts in 1:05:00", widget.MediumImportance},
		{16*time.Hour + 47*time.Minute + 55*time.Second, 16*time.Hour + 48*time.Minute, "Ends in 31:12:05 · operated 16:48 of 36:00", widget.MediumImportance},
		{40 * time.Hour, 36 * time.Hour, "Ends in 8:00:00 · operated 36:00 of 36:00", widget.DangerImportance},
		{49 * time.Hour, 35 * time.Hour, "Contest over · operated 35:00 of 36:00", widget.MediumImportance},
	}
	for _, tt := range tests {
		c.Now, c.Operated = start.Add(tt.now), tt.operated
		if got, imp := contestClockText(c); got != tt.want || imp != tt.imp {
			t.Errorf("at %v: %q %v, want %q %v", tt.now, got, imp, tt.want, tt.imp)
		}
	}
	c.MaxOperating, c.Now = 0, start.Add(time.Hour)
	if got, _ := contestClockText(c); got != "Ends in 47:00:00" {
		t.Errorf("no operating limit: %q", got)
	}
}

// TestSpotColors: our own call has a band map colour of its own, unlike
// any other status's.
func TestSpotColors(t *testing.T) {
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	own := spotColor(cluster.StatusOwn)
	for _, s := range []cluster.Status{cluster.StatusNew, cluster.StatusMult, cluster.StatusDupe, cluster.StatusInvalid} {
		if spotColor(s) == own {
			t.Errorf("status %d has the own call's colour", s)
		}
	}
	if own == theme.Color(theme.ColorNamePlaceHolder) { // the mode headings
		t.Error("own call coloured like the mode headings")
	}
}
