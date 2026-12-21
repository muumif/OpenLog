package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
)

// TestWindowMenus right-clicks every window that has a menu, the way the
// real driver routes a right-click (to the deepest widget under the
// mouse that takes input), and checks that a menu opens: on the window's
// body, its buttons and rows, and on the calls and QSOs of the check
// windows.
func TestWindowMenus(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES2MU"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	if _, err := v.st.LogEntry(app.Entry{Call: "DL1ABC", Rcvd: "14", Mode: "CW", FreqKHz: 14025}); err != nil {
		t.Fatal(err)
	}
	v.refreshAll()
	c := u.Window.Canvas()
	d := fyne.CurrentApp().Driver()

	// rightClick right-clicks at o's middle (or its top left plus off) and
	// returns the menu's labels, failing when no menu opens.
	rightClick := func(name string, o fyne.CanvasObject, off *fyne.Position) string {
		t.Helper()
		at := d.AbsolutePositionForObject(o).AddXY(o.Size().Width/2, o.Size().Height/2)
		if off != nil {
			at = d.AbsolutePositionForObject(o).Add(*off)
		}
		tgt := clickTarget(c, at)
		sec, ok := tgt.(fyne.SecondaryTappable)
		if !ok {
			t.Errorf("%s: a right-click reaches %T, which takes no right-click", name, tgt)
			return ""
		}
		sec.TappedSecondary(&fyne.PointEvent{AbsolutePosition: at})
		top := c.Overlays().Top()
		if top == nil {
			t.Errorf("%s: a right-click on %T opened no menu", name, tgt)
			return ""
		}
		labels := menuLabels(v.lastMenu)
		c.Overlays().Remove(top)
		return labels
	}
	// only shows the one window, so no other lies over it.
	only := func(id string) *panelWindow {
		for other := range v.wm.byID {
			if other != id {
				v.wm.hide(other)
			}
		}
		v.wm.show(id)
		v.refreshAll()
		return v.wm.byID[id]
	}

	for _, w := range []struct {
		id   string
		want string // an item the menu has
	}{
		{winBandmap, "Clear band map"},
		{winMults, "Open all"},
		{winCluster, "Clear output"},
		{winNetwork, "Connect to a server…"},
		{winLookup, "Callsign lookup settings…"},
		{winStats, "Beam headings"},
		{winWorldMap, "Projection"},
		{winRecorder, "Open recordings folder"},
	} {
		p := only(w.id)
		if got := rightClick(w.id, p.content, nil); !strings.Contains(got, w.want) {
			t.Errorf("%s menu %q, want %q in it", w.id, got, w.want)
		}
	}

	// The Cluster window's node rows and buttons, Network's button.
	only(winCluster)
	row := fyne.NewPos(20, 8)
	if got := rightClick("cluster node row", v.cluster.list, &row); !strings.Contains(got, "Connect to ") {
		t.Errorf("node row menu %q", got)
	}
	only(winNetwork)
	rightClick("network button", v.network.online, nil)
	only(winMults)
	if len(v.mults.box.Objects) == 0 {
		t.Fatal("no multiplier lists")
	}
	rightClick("multiplier list header", v.mults.box.Objects[0], nil)

	// Calls in Check partials, and the QSO in Check callsign.
	only(winPartials)
	v.wm.show(winCheckCall)
	test.Type(v.entry.call, "dl1a")
	cell := v.partials.grid.Objects
	if len(cell) == 0 {
		t.Fatal("no partials for DL1A")
	}
	if got := rightClick("check partials call", cell[0], nil); got != "Put in entry line|Look up callsign" {
		t.Errorf("call menu %q", got)
	}
	v.wm.hide(winPartials)
	v.entry.call.SetText("DL1ABC")
	v.refreshAll()
	var qsoCell *tapCell
	var find func(o fyne.CanvasObject)
	find = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *tapCell:
			if x.popup != nil && qsoCell == nil {
				qsoCell = x
			}
		case *fyne.Container:
			for _, k := range x.Objects {
				find(k)
			}
		}
	}
	find(v.checkCall.body)
	if qsoCell == nil {
		t.Fatal("no QSO in Check callsign for DL1ABC")
	}
	if got := rightClick("check callsign QSO", qsoCell, nil); !strings.HasPrefix(got, "Edit QSO…") {
		t.Errorf("QSO cell menu %q", got)
	}
}
