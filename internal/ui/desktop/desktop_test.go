package desktop

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/stats"
)

// TestScreens builds the log chooser and the logging view with the real
// contest data, logs a QSO through the entry line with Enter Sends
// Message, and saves screenshots when OPENLOG_SCREENSHOTS names a folder.
func TestScreens(t *testing.T) {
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
	a.Settings().SetTheme(newTheme()) // the app theme; the test theme lacks bold monospace
	u := newUI(a, m)
	u.runLoop = func(func()) {} // no event pump or clock: the test refreshes explicitly
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))

	u.showChooser()
	screenshot(t, u, "chooser.png")

	st := scoring.Station{Call: "SM7IUN", Exchange: "14", Category: "SINGLE-OP", Power: "HIGH"}
	if err := m.Create(filepath.Join(dir, "cqww.dxl"), "CQWW", st); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	enter := &fyne.KeyEvent{Name: fyne.KeyReturn}
	if v.entry.freq.Text == "" {
		t.Error("no default frequency without a radio")
	}
	// A frequency typed in the call field and Enter sets the frequency.
	test.Type(v.entry.call, "14025")
	v.entry.call.TypedKey(enter)
	if v.entry.freq.Text != "14025.0" || v.entry.call.Text != "" {
		t.Fatalf("QSY from call field: freq %q call %q", v.entry.freq.Text, v.entry.call.Text)
	}

	test.Type(v.entry.call, "k1abc")
	if got := v.entry.call.Text; got != "K1ABC" {
		t.Fatalf("call entry = %q, want upper case", got)
	}
	u.Window.Canvas().Focus(v.entry.call)
	v.entry.call.TypedRune(' ') // Space: fill the reports, move to the exchange
	if v.entry.rstSnt.Text != "599" || v.entry.rstRcv.Text != "599" {
		t.Fatalf("reports after Space: %q / %q", v.entry.rstSnt.Text, v.entry.rstRcv.Text)
	}
	zone := v.entry.fields["RCVD"]
	if u.Window.Canvas().Focused() != zone {
		t.Error("Space did not move to the zone field")
	}
	v.entry.rstRcv.SetText("579")
	zone.TypedKey(enter) // exchange missing: sends Ins, stays on the exchange
	if n := len(v.ses.QSOs()); n != 0 {
		t.Fatalf("logged without exchange: %d QSOs", n)
	}
	if s := v.entry.sent; s == nil || s.Nr != 1 {
		t.Errorf("number kept after the exchange: %+v", s)
	}
	v.entry.sent.Nr = 7 // as if the next number changed since
	test.Type(zone, "5")
	zone.TypedKey(enter) // complete: sends TU and logs
	qsos := v.ses.QSOs()
	if len(qsos) != 1 {
		t.Fatalf("QSOs = %d, want 1", len(qsos))
	}
	if q := qsos[0]; q.Band != "20" || q.RST != "599" || q.RSTRcvd != "579" || q.Calc.Points != 3 {
		t.Errorf("logged %s band %s RST %s/%s points %v", q.Call, q.Band, q.RST, q.RSTRcvd, q.Calc.Points)
	}
	if qsos[0].Nr != 7 || v.entry.sent != nil {
		t.Errorf("logged number %d, want the one sent; kept %+v", qsos[0].Nr, v.entry.sent)
	}
	if v.entry.call.Text != "" || v.entry.rstRcv.Text != "" {
		t.Error("entry line not wiped after logging")
	}
	v.refreshAll()
	test.Type(v.entry.call, "dl1a") // the check runs as the call is typed
	screenshot(t, u, "log.png")

	u.showSettings("Keyer")
	screenshot(t, u, "settings.png")
	u.showSettings("Radios")
	screenshot(t, u, "settings-radio.png")
	u.showSettings("Keyboard")
	screenshot(t, u, "settings-keyboard.png")
	testMessages(t, u)
	testMenus(t, u)
	u.closeView()
}

// findMenuItem returns the item labelled label anywhere in m, or nil.
func findMenuItem(m *fyne.MainMenu, label string) *fyne.MenuItem {
	var find func(items []*fyne.MenuItem) *fyne.MenuItem
	find = func(items []*fyne.MenuItem) *fyne.MenuItem {
		for _, it := range items {
			if it.Label == label {
				return it
			}
			if it.ChildMenu != nil {
				if f := find(it.ChildMenu.Items); f != nil {
					return f
				}
			}
		}
		return nil
	}
	for _, menu := range m.Items {
		if f := find(menu.Items); f != nil {
			return f
		}
	}
	return nil
}

// testMenus checks the menu bar and drives a few of its commands.
func testMenus(t *testing.T, u *UI) {
	var top []string
	for _, m := range u.Window.MainMenu().Items {
		top = append(top, m.Label)
	}
	want := "Log QSO Radio Keyer Spots Team View Settings Help"
	if got := strings.Join(top, " "); got != want {
		t.Errorf("menus %q, want %q", got, want)
	}
	v := u.view
	e := v.entry

	// Typing with nothing focused (after moving a window) goes to the call
	// field; not while a dialog is open.
	c := u.Window.Canvas()
	for c.Overlays().Top() != nil { // the settings dialog from the screenshot
		c.Overlays().Remove(c.Overlays().Top())
	}
	e.call.SetText("")
	c.Unfocus()
	test.TypeOnCanvas(c, "sm5a")
	if e.call.Text != "SM5A" || c.Focused() != e.call {
		t.Errorf("unfocused typing: call %q, focused %v", e.call.Text, c.Focused() == e.call)
	}
	e.call.SetText("")
	v.speedDialog() // no keyer: shows an error dialog
	c.Unfocus()
	test.TypeOnCanvas(c, "x")
	if e.call.Text != "" {
		t.Errorf("typing reached the call field behind a dialog: %q", e.call.Text)
	}
	for c.Overlays().Top() != nil {
		c.Overlays().Remove(c.Overlays().Top())
	}

	// A menu command does nothing while a dialog is open: Ctrl+G twice
	// opens one Go to QSO number dialog.
	gotoItem := findMenuItem(u.Window.MainMenu(), "Jump to QSO…")
	if gotoItem == nil {
		t.Fatal("no Jump to QSO… menu item")
	}
	gotoItem.Action()
	gotoItem.Action()
	if n := len(c.Overlays().List()); n != 1 {
		t.Errorf("Ctrl+G twice: %d dialogs open, want 1", n)
	}
	for c.Overlays().Top() != nil {
		c.Overlays().Remove(c.Overlays().Top())
	}

	// Entry keys: Ctrl+W wipes (focused or not), Ctrl+Z restores, Ctrl+A
	// adds the call to the band map, ; sends Ins.
	ctrl := func(k fyne.KeyName) *desktop.CustomShortcut {
		return &desktop.CustomShortcut{KeyName: k, Modifier: fyne.KeyModifierControl}
	}
	e.call.SetText("OH2BH")
	e.call.TypedShortcut(ctrl(fyne.KeyW))
	if e.call.Text != "" {
		t.Error("Ctrl+W did not wipe the entry line")
	}
	e.call.TypedShortcut(ctrl(fyne.KeyZ))
	if e.call.Text != "OH2BH" {
		t.Errorf("Ctrl+Z restored %q", e.call.Text)
	}
	registered := false // Fyne's test canvas cannot fire canvas shortcuts
	for _, sc := range v.chords {
		registered = registered || sc.ShortcutName() == ctrl(fyne.KeyW).ShortcutName()
	}
	if !registered {
		t.Error("Ctrl+W is not registered for when nothing is focused")
	}
	e.call.SetText("")
	e.call.SetText("OH2BH")
	e.freq.SetText("14012.0")
	e.call.TypedShortcut(ctrl(fyne.KeyA))
	if e.call.Text != "" || len(v.st.BandMap.Band("20", cluster.ByFrequency)) == 0 {
		t.Error("Ctrl+A did not add the call to the band map")
	}
	v.clearBandmap()
	e.call.TypedRune(';')
	if !strings.Contains(e.status.Text, "keyer") {
		t.Errorf("; did not send Ins: %q", e.status.Text)
	}

	// Initialize QSO (F11) and Restore QSO (Ctrl+Z).
	e.call.SetText("OH2BH")
	e.call.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF11})
	if e.call.Text != "" {
		t.Error("F11 did not initialize the QSO")
	}
	e.restore()
	if e.call.Text != "OH2BH" {
		t.Errorf("restore gave %q", e.call.Text)
	}

	// Alt+F2 / Alt+F1 step through the contest bands, keeping frequencies.
	e.freq.SetText("14025.0")
	v.qsyBand(1)
	if e.freq.Text != "21025.0" {
		t.Errorf("next higher band from 20 m: %q", e.freq.Text)
	}
	v.qsyBand(-1)
	if e.freq.Text != "14025.0" {
		t.Errorf("back to 20 m: %q", e.freq.Text)
	}

	// The band map follows the entry frequency when no radio is connected.
	bm := v.bandmap
	bm.refresh()
	if len(bm.spots) != 0 || !bm.empty.Visible() {
		t.Error("empty band map without a hint")
	}
	now := time.Now().UTC()
	v.st.BandMap.Add(cluster.Spot{Call: "DL1ABC", FreqKHz: 14030, Spotter: "K1TTT", Time: now})
	v.st.BandMap.Add(cluster.Spot{Call: "OH2BH", FreqKHz: 7010, Spotter: "K1TTT", Time: now})
	bm.refresh()
	if len(bm.spots) != 1 || bm.spots[0].Call != "DL1ABC" || bm.empty.Visible() {
		t.Errorf("20 m band map: %+v", bm.spots)
	}
	e.freq.SetText("7025.0")
	if len(bm.spots) != 1 || bm.spots[0].Call != "OH2BH" {
		t.Errorf("band map did not follow the entry to 40 m: %+v", bm.spots)
	}
	bm.band.SetSelected(allBands)
	if len(bm.spots) != 2 {
		t.Errorf("all bands: %d spots", len(bm.spots))
	}

	// A spot of our call is told on the status line.
	v.handle(app.Event{Type: app.EventOwnSpot, Data: app.Spotted{Note: "Spotted by OH6BG on 14025.0 at 12:00Z"}})
	if e.status.Text != "Spotted by OH6BG on 14025.0 at 12:00Z" {
		t.Errorf("own spot status %q", e.status.Text)
	}

	// The right-click menu chooses the modes shown, saved in settings.
	v.st.BandMap.Add(cluster.Spot{Call: "JA1ZZZ", FreqKHz: 14074, Comment: "FT8 -12 dB", Spotter: "K1TTT", Time: now})
	bm.refresh()
	menuItem := func(label string) *fyne.MenuItem {
		for _, it := range bm.menu().Items {
			if strings.HasPrefix(it.Label, label) {
				return it
			}
		}
		t.Fatalf("no %q in the band map menu", label)
		return nil
	}
	if len(bm.spots) != 3 || !menuItem("Show Digital").Checked || !menuItem("Show all modes").Disabled {
		t.Errorf("unfiltered band map: %d spots", len(bm.spots))
	}
	menuItem("Show Digital").Action()
	if len(bm.spots) != 2 || menuItem("Show Digital").Checked || !menuItem("Show CW").Checked {
		t.Errorf("digital hidden: %+v", bm.spots)
	}
	// A right-click on a row and below the rows opens the menu, the way
	// the real driver routes it.
	if len(bm.rows) != 3 || !strings.Contains(bm.rows[0].title, " CW ") || bm.rows[1].spot != 0 || bm.rows[2].spot != 1 {
		t.Errorf("rows of two CW spots: %+v", bm.rows)
	}
	listPos := fyne.CurrentApp().Driver().AbsolutePositionForObject(bm.list)
	if r, ok := clickTarget(c, listPos.AddXY(40, 10)).(*spotRow); !ok || r.spot != -1 {
		t.Error("the first row is not the CW heading")
	} else { // a click on it does nothing
		before := e.call.Text
		r.Tapped(&fyne.PointEvent{})
		if e.call.Text != before {
			t.Errorf("a click on a heading put %q in the call field", e.call.Text)
		}
	}
	// The first spot, under the heading.
	firstSpot := listPos.AddXY(40, bm.list.CreateItem().MinSize().Height+theme.Padding()+10)
	for _, at := range []fyne.Position{listPos.AddXY(40, 10), firstSpot, listPos.AddXY(40, bm.list.Size().Height-10)} {
		tgt := clickTarget(c, at)
		sec, ok := tgt.(fyne.SecondaryTappable)
		if !ok {
			t.Fatalf("a right-click at %v reaches %T, which takes no right-click", at, tgt)
		}
		sec.TappedSecondary(&fyne.PointEvent{AbsolutePosition: at})
		if c.Overlays().Top() == nil {
			t.Fatalf("a right-click at %v on %T opened no menu", at, tgt)
		}
		screenshot(t, u, "bandmap-menu.png")
		c.Overlays().Remove(c.Overlays().Top())
	}
	// A click on a row still tunes to its spot.
	e.call.SetText("")
	if r, ok := clickTarget(c, firstSpot).(*spotRow); !ok {
		t.Error("a click on a row does not reach the row")
	} else {
		r.Tapped(&fyne.PointEvent{})
		if e.call.Text != bm.spots[0].Call {
			t.Errorf("clicked %s, call field %q", bm.spots[0].Call, e.call.Text)
		}
	}
	e.call.SetText("")
	if got := u.Manager.Settings().Cluster.HideModes; !slices.Equal(got, []string{cluster.ModeDigital}) {
		t.Errorf("saved filter %v", got)
	}
	menuItem("Show CW").Action()
	if len(bm.spots) != 0 || !bm.empty.Visible() {
		t.Errorf("CW and digital hidden: %+v", bm.spots)
	}
	menuItem("Show all modes").Action()
	if len(bm.spots) != 3 || len(u.Manager.Settings().Cluster.HideModes) != 0 {
		t.Errorf("all modes: %d spots", len(bm.spots))
	}

	// Sort by, in the same menu, saved in settings.
	sortItem := func(label string) *fyne.MenuItem {
		for _, it := range menuItem("Sort by").ChildMenu.Items {
			if it.Label == label {
				return it
			}
		}
		t.Fatalf("no %q under Sort by", label)
		return nil
	}
	calls := func() (out []string) {
		for _, s := range bm.spots {
			out = append(out, s.Call)
		}
		return out
	}
	if !sortItem("Frequency").Checked || !slices.Equal(calls(), []string{"OH2BH", "DL1ABC", "JA1ZZZ"}) {
		t.Errorf("by frequency: %v", calls())
	}
	sortItem("Callsign").Action()
	if !sortItem("Callsign").Checked || sortItem("Frequency").Checked || !slices.Equal(calls(), []string{"DL1ABC", "OH2BH", "JA1ZZZ"}) {
		t.Errorf("by callsign: %v", calls())
	}
	if got := u.Manager.Settings().Cluster.Sort; got != "call" {
		t.Errorf("saved sort %q", got)
	}
	sortItem("Mode").Action()
	if got := calls(); got[len(got)-1] != "JA1ZZZ" {
		t.Errorf("by mode, the FT8 spot is not last: %v", got)
	}
	sortItem("Frequency").Action()
	bm.band.SetSelected(currentBand)

	// Ctrl+Tab switches between running and S&P.
	runItem := findMenuItem(u.Window.MainMenu(), "Running (CQ)")
	if sc, ok := runItem.Shortcut.(*desktop.CustomShortcut); !ok || sc.KeyName != fyne.KeyTab || sc.Modifier != fyne.KeyModifierControl {
		t.Errorf("Running (CQ) shortcut %v", runItem.Shortcut)
	}
	was := v.running()
	runItem.Action()
	if v.running() == was || runItem.Checked == was {
		t.Errorf("Ctrl+Tab: running %v, checked %v, was %v", v.running(), runItem.Checked, was)
	}
	runItem.Action()

	// Help → Keyboard and commands: the search narrows the list; Esc
	// closes it and typing goes to the call field again.
	u.showKeyHelp()
	search, text := keyHelpDialog(t, c)
	if c.Focused() != search {
		t.Error("the help search does not have the keyboard")
	}
	test.Type(search, "spot myself")
	if !strings.Contains(text.Text, "Ctrl+S") || strings.Contains(text.Text, "Entry line") {
		t.Errorf("help search spot myself:\n%s", text.Text)
	}
	search.TypedKey(escKey)
	if c.Overlays().Top() != nil || c.Focused() != e.call {
		t.Errorf("Esc in help: dialog open %v, call focused %v", c.Overlays().Top() != nil, c.Focused() == e.call)
	}

	// Station info: the call being typed is looked up once it is a
	// complete callsign.
	if v.lookup.configure.Hidden {
		t.Error("lookup window does not offer to configure a service")
	}
	svc := &fakeLookup{}
	v.st.Lookup = &lookup.Cache{Service: svc}
	e.call.SetText("")
	test.Type(e.call, "oh2bh")
	// (the test runs delayed work at once; the app waits until typing pauses)
	if svc.last != "OH2BH" || !strings.Contains(v.lookup.status.Text, "fake") {
		t.Errorf("lookup: last %q, status %q", svc.last, v.lookup.status.Text)
	}
	if len(v.lookup.table.Objects) < 4 {
		t.Errorf("lookup table has %d cells", len(v.lookup.table.Objects))
	}
	// The operator's photo and the call's page on the service.
	photos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.png" {
			http.NotFound(w, r)
			return
		}
		png.Encode(w, image.NewRGBA(image.Rect(0, 0, 4, 5)))
	}))
	defer photos.Close()
	v.lookup.show("OH2BH", lookup.Result{Call: "OH2BH", Name: "Martti", Image: photos.URL + "/oh2bh.png", Source: "QRZ.com"}, nil, "")
	st := v.lookup.status
	if !v.lookup.photo.Visible() || v.lookup.photo.Image == nil || st.Text != "from QRZ.com" ||
		st.link != "https://www.qrz.com/db/OH2BH" || st.Cursor() != desktop.PointerCursor {
		t.Errorf("photo shown %v, status %q links %q", v.lookup.photo.Visible(), st.Text, st.link)
	}
	// "from QRZ.com" reads as text; the mouse over it underlines it.
	if st.TextStyle.Underline {
		t.Error("the page link is underlined without the mouse over it")
	}
	st.MouseIn(nil)
	if !st.TextStyle.Underline {
		t.Error("the page link is not underlined under the mouse")
	}
	st.MouseOut()
	v.lookup.show("K1ABC", lookup.Result{Call: "K1ABC", Image: photos.URL + "/missing.png", Source: "fake"}, nil, "")
	if v.lookup.photo.Visible() || st.link != "" || st.Cursor() != desktop.DefaultCursor {
		t.Errorf("left from the call before: photo %v, link %q", v.lookup.photo.Visible(), st.link)
	}
	e.call.SetText("")
	v.st.Lookup = nil

	// Check callsign and Check multipliers for a call logged on 20 m,
	// typed on 40 m.
	e.freq.SetText("7025.0")
	e.call.SetText("")
	test.Type(e.call, "k1abc")
	g := v.ses.CheckCall(e.entry())
	if g.Cell("CW", "20") == nil || g.Column != "40" {
		t.Errorf("check callsign: %v current %s", g.Cells, g.Column)
	}
	if mi := v.ses.CheckMults(e.entry()); len(mi.Mults) != 2 || mi.Mults[0].Worked["20"] == nil {
		t.Errorf("check multipliers %+v", mi.Mults)
	}
	screenshot(t, u, "check.png")
	e.call.SetText("")
	e.freq.SetText("14025.0")

	// Ctrl+F2 cycles the mode and swaps default reports.
	e.mode.SetSelected("CW")
	e.fillReports()
	e.cycleMode(1)
	if e.mode.Selected != "SSB" || e.rstSnt.Text != "59" {
		t.Errorf("next mode: %s, report %s", e.mode.Selected, e.rstSnt.Text)
	}

	// View menu: Rate opens (checked) and toggles closed again.
	rate := v.wm.byID[winRate]
	v.wm.toggle(winRate)
	if rate.win == nil || !rate.menu.Checked {
		t.Error("View → Rate did not open the Rate window")
	}
	v.wm.toggle(winRate)
	if rate.win != nil || rate.menu.Checked {
		t.Error("View → Rate did not close the Rate window")
	}
	// Opened, it shows the rate lines for the logged QSO.
	v.wm.show(winRate)
	var lines []string
	for _, o := range v.rate.box.Objects {
		if row, ok := o.(*fyne.Container); ok {
			lines = append(lines, row.Objects[0].(*canvas.Text).Text+" "+strings.TrimSpace(row.Objects[1].(*canvas.Text).Text))
		}
	}
	got := strings.Join(lines, "|")
	for _, want := range []string{"Past 60 min 1/h", "Over 10 QSOs --", "Search & pounce 1", "Mult equals 2.0 QSOs"} {
		if !strings.Contains(got, want) {
			t.Errorf("rate window %q lacks %q", got, want)
		}
	}
	screenshot(t, u, "rate.png")
	v.wm.toggle(winRate)
	// The log stays the fixed background below every window.
	v.wm.show(winSummary)
	if v.wm.area.Objects[0] != v.logArea {
		t.Error("the log is not the fixed background")
	}

	// A window does not grow with its content: a long name in Station
	// info scrolls inside it.
	v.wm.show(winLookup)
	look := v.wm.byID[winLookup]
	before := look.win.Size()
	v.lookup.show("K1ABC", lookup.Result{Call: "K1ABC", Name: strings.Repeat("Very Long Name ", 12), Source: "QRZ.com"}, nil, "")
	v.wm.area.Refresh()
	if fitSize(look).Width <= before.Width || look.win.Size() != before {
		t.Errorf("Station info with a long name: %v, was %v (content needs %v)", look.win.Size(), before, fitSize(look))
	}
	v.wm.hide(winLookup)

	// A moved window keeps its place when the log is reopened.
	sum := v.wm.byID[winSummary]
	sum.win.Move(fyne.NewPos(123, 45))
	path := v.ses.Store.Path()
	u.closeView()
	if err := u.Manager.Open(path); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	if p := u.view.wm.byID[winSummary]; p.win == nil || p.win.Position() != fyne.NewPos(123, 45) {
		t.Errorf("summary window not restored: %+v", p.pos)
	}
}

func screenshot(t *testing.T, u *UI, name string) {
	out := os.Getenv("OPENLOG_SCREENSHOTS")
	if out == "" {
		return
	}
	f, err := os.Create(filepath.Join(out, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, u.Window.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}

// TestLocalContestLayout checks the entry-window grouping for a
// serial-number period contest: Band Time Callsign | Snt Nr Rcv Nr | Pts.
func TestLocalContestLayout(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "es.dxl"), "ESLLKV", scoring.Station{Call: "ES2MU"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view

	var ids []string
	for _, c := range v.cols {
		ids = append(ids, c.ID)
	}
	if got := strings.Join(ids, " "); got != "band time call sent nr rcv RCVD pts" {
		t.Errorf("columns %q", got)
	}
	if v.entry.periodInfo.Text == "" || !strings.HasPrefix(v.entry.periodInfo.Text, "P") {
		t.Errorf("period info %q", v.entry.periodInfo.Text)
	}
	if v.log.blank() != 6 {
		t.Errorf("empty log: %d blank rows, want 6", v.log.blank())
	}
	for _, c := range []struct{ call, nr string }{{"ES1TP", "1"}, {"ES3M", "5"}} {
		test.Type(v.entry.call, strings.ToLower(c.call))
		u.Window.Canvas().Focus(v.entry.call)
		v.entry.call.TypedRune(' ')
		test.Type(v.entry.fields["RCVD"], c.nr)
		// ESM: the first Enter sends call + exchange, the second TU and logs
		v.entry.fields["RCVD"].TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
		v.entry.fields["RCVD"].TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	}
	if n := len(v.ses.QSOs()); n != 2 {
		t.Fatalf("logged %d QSOs", n)
	}
	v.refreshAll()
	// In-line editing: Up walks into the log, Enter saves, Esc cancels,
	// Down past the newest QSO returns to the call being typed.
	key := func(k fyne.KeyName) { v.entry.call.TypedKey(&fyne.KeyEvent{Name: k}) }
	test.Type(v.entry.call, "es9")
	qsos := v.ses.QSOs()
	key(fyne.KeyUp)
	if editID(v) != qsos[1].ID || v.entry.call.Text != "ES3M" || v.log.cursor != qsos[1].ID {
		t.Fatalf("Up: editing %v, call %q", v.entry.editing, v.entry.call.Text)
	}
	key(fyne.KeyUp)
	key(fyne.KeyUp) // stays on the oldest QSO
	if editID(v) != qsos[0].ID || v.entry.fields["RCVD"].Text != "1" {
		t.Fatalf("Up Up: editing %v, rcvd %q", v.entry.editing, v.entry.fields["RCVD"].Text)
	}
	v.entry.fields["RCVD"].SetText("7")
	key(fyne.KeyReturn)
	qsos = v.ses.QSOs() // the log hands out copies
	if qsos[0].Rcvd != "7" || v.entry.editing != nil || v.entry.call.Text != "ES9" {
		t.Errorf("Enter: rcvd %q, editing %v, call %q", qsos[0].Rcvd, v.entry.editing, v.entry.call.Text)
	}
	key(fyne.KeyUp)
	v.entry.call.SetText("XX1X")
	key(fyne.KeyEscape)
	qsos = v.ses.QSOs()
	if qsos[1].Call != "ES3M" || v.entry.call.Text != "ES9" || v.log.cursor != 0 {
		t.Errorf("Esc: logged call %q, entry %q", qsos[1].Call, v.entry.call.Text)
	}
	key(fyne.KeyUp) // an edit of a QSO that changes meanwhile
	changed := *v.entry.editing
	changed.RST = "559"
	if err := v.ses.Update(&changed); err != nil {
		t.Fatal(err)
	}
	key(fyne.KeyReturn)
	if v.entry.editing == nil || v.ses.QSOs()[1].RST != "559" || !strings.Contains(v.entry.status.Text, "changed meanwhile") {
		t.Errorf("stale edit saved: %q", v.entry.status.Text)
	}
	key(fyne.KeyEscape)
	key(fyne.KeyUp)
	key(fyne.KeyDown) // past the newest QSO: back to the new one
	if v.entry.editing != nil || v.entry.call.Text != "ES9" {
		t.Errorf("Down: editing %v, call %q", v.entry.editing, v.entry.call.Text)
	}
	v.entry.call.SetText("")
	if v.log.blank() != 4 || v.log.list.Length() != 6 {
		t.Errorf("two QSOs: %d blank rows of %d, want 4 of 6", v.log.blank(), v.log.list.Length())
	}
	if got, _ := cellText(v.cols[1], v.ses.QSOs()[0], nil); len(got) != 5 || got[2] != ':' {
		t.Errorf("time %q, want HH:MM", got)
	}
	// Call-field commands and frequencies.
	enter := &fyne.KeyEvent{Name: fyne.KeyReturn}
	typeEnter := func(text string) string {
		v.entry.call.SetText(text)
		v.entry.call.TypedKey(enter)
		return v.entry.status.Text
	}
	if st := typeEnter("FT8"); !strings.Contains(st, "is not used in this contest") {
		t.Errorf("FT8 in ES-LL-KV: %q", st)
	}
	typeEnter("SSB")
	if v.entry.mode.Selected != "SSB" || v.entry.call.Text != "" {
		t.Errorf("SSB command: mode %q, call %q", v.entry.mode.Selected, v.entry.call.Text)
	}
	typeEnter("OPOUT")
	if v.ses.Operator() != "" || v.opLbl.Text != "Op: "+v.ses.Station().Call {
		t.Errorf("OPOUT: operator %q, label %q", v.ses.Operator(), v.opLbl.Text)
	}
	esm := v.esm
	typeEnter("esm")
	if v.esm == esm || m.Settings().ESM == esm {
		t.Errorf("ESM did not toggle ESM (was %v)", esm)
	}
	if st := typeEnter("SWAP"); !strings.Contains(st, "not a command") || v.entry.call.Text != "" {
		t.Errorf("SWAP: status %q, call %q", st, v.entry.call.Text)
	}
	if st := typeEnter("8060"); !strings.Contains(st, "not in an amateur band") || len(v.ses.QSOs()) != 2 {
		t.Errorf("8060: %q", st)
	}

	// DX cluster node search.
	v.cluster.search.SetText("rbn ft8")
	if len(v.cluster.shown) != 1 || v.cluster.selected != v.cluster.shown[0].Name || !strings.HasPrefix(v.cluster.selected, "RBN FT8") {
		t.Errorf("cluster search rbn ft8: selected %q of %d", v.cluster.selected, len(v.cluster.shown))
	}
	v.cluster.search.SetText("cluster.example.org:7300")
	if v.cluster.selected != "cluster.example.org:7300" {
		t.Errorf("host:port selection %q", v.cluster.selected)
	}
	v.handle(app.Event{Type: "cluster_line", Data: "Hello ES2MU, this is TEST-1"})
	if v.cluster.output.Text() != "" {
		t.Error("the closed Cluster window was drawn")
	}
	v.wm.show(winCluster)
	if got := v.cluster.output.Text(); !strings.Contains(got, "Hello ES2MU") {
		t.Errorf("cluster output %q", got)
	}
	for i := range 2 * clusterLines {
		v.handle(app.Event{Type: "cluster_line", Data: fmt.Sprintf("line %d", i)})
	}
	if got := strings.Split(v.cluster.output.Text(), "\n"); len(got) != clusterLines || got[len(got)-1] != fmt.Sprintf("line %d", 2*clusterLines-1) {
		t.Errorf("%d lines shown, the last %q", len(got), got[len(got)-1])
	}
	screenshot(t, u, "cluster.png")

	// Check callsign: ES-LL-KV has a column per period.
	v.wm.hide(winCluster)
	v.entry.call.SetText("")
	test.Type(v.entry.call, "es1tp")
	if g := v.ses.CheckCall(v.entry.entry()); len(g.Columns) != 4 || g.Columns[0] != "P1" {
		t.Errorf("check callsign columns %v", g.Columns)
	}
	if len(v.checkCall.body.Objects) == 0 {
		t.Error("check callsign window empty")
	}
	screenshot(t, u, "local-check.png")
	v.entry.call.SetText("")
	test.Type(v.entry.call, "es2")
	screenshot(t, u, "local.png")
	u.closeView()
}

// fakeLookup answers lookups without a network service.
type fakeLookup struct{ last string }

func (f *fakeLookup) Lookup(_ context.Context, call string) (lookup.Result, error) {
	f.last = call
	return lookup.Result{Call: call, Name: "Martti", QTH: "Espoo", Country: "Finland", Grid: "KP20", Source: "fake"}, nil
}

// TestStatistics fills a CQ WW log over several hours, bands, continents
// and operators and draws every statistics tab.
func TestStatistics(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cq.dxl"), "CQWW", scoring.Station{Call: "ES2MU", Exchange: "15"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	calls := []struct {
		call, zone string
		khz        float64
	}{
		{"DL1ABC", "14", 14025}, {"K1TTT", "5", 14030}, {"JA1ABC", "25", 21020}, {"OH2BH", "15", 7010},
		{"PY2XB", "11", 28020}, {"VK2GR", "30", 14040}, {"G4ABC", "14", 3520}, {"W6ABC", "3", 21030},
		{"ZS6ABC", "38", 14050}, {"UA9ABC", "17", 7020}, {"EA8ABC", "33", 28030}, {"F5ABC", "14", 14060},
	}
	for i := 0; i < 48; i++ {
		c := calls[i%len(calls)]
		v.ses.SetOperator([]string{"ES2MU", "ES1TP"}[i/20%2])
		call := c.call[:3] + string(rune('A'+i%26)) + string(rune('A'+i/26)) // a new station every QSO
		if _, err := v.ses.Log(app.Entry{Call: call, Rcvd: c.zone, Mode: "CW", FreqKHz: c.khz + float64(i%3),
			Time: start.Add(time.Duration(i*11) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	v.refreshAll()
	// A dupe turns the whole entry line red; another call clears it.
	v.entry.freq.SetText("14025.0")
	for call, dupe := range map[string]bool{"DL1AA": true, "DL1ZZ": false} {
		v.entry.call.SetText(call)
		if red := v.entry.row.FillColor == dupeRowColor; red != dupe {
			t.Errorf("%s: entry line red %v, want %v", call, red, dupe)
		}
		if dupe {
			screenshot(t, u, "dupe.png")
		}
	}
	// The call rating borders the entry line: without a lookup service,
	// green for a call in master.scp, red for one that is not.
	for call, want := range map[string]app.CallRating{"OH2BH": app.RatingKnown, "ZZ9ZZZ": app.RatingUnknown, "": app.RatingNone} {
		v.entry.call.SetText(call)
		if r := v.entry.row; v.entry.rating != want || r.StrokeColor != ratingBorder(want) || (r.StrokeWidth > 0) != (want != app.RatingNone) {
			t.Errorf("%q: rating %q, border %v width %v; want %q", call, v.entry.rating, r.StrokeColor, r.StrokeWidth, want)
		}
		if want != app.RatingNone {
			screenshot(t, u, "rating-"+string(want)+".png")
		}
	}
	v.entry.call.SetText("")
	for _, tab := range []string{tabStatistics, tabContinents, tabOperators, tabAzimuth} {
		v.stats.open(tab)
		var box *fyne.Container
		switch tab {
		case tabStatistics:
			box = v.stats.hourly
		case tabContinents:
			box = v.stats.continents
		case tabOperators:
			box = v.stats.operators
		default:
			box = v.stats.azimuth
		}
		if len(box.Objects) != 1 {
			t.Fatalf("%s: nothing drawn", tab)
		}
		screenshot(t, u, "stats-"+strings.ToLower(tab)+".png")
	}
	v.stats.tabs.SelectIndex(0)
	v.stats.display.SetSelected(displayTotal)
	v.stats.metric.SetSelected(stats.MetricNames[stats.Score])
	screenshot(t, u, "stats-score.png")
	u.closeView()
}

func TestWorldMap(t *testing.T) {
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
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES5TV", Grid: "KO38", Exchange: "15"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	found := false
	for _, it := range v.viewMenu().Items {
		found = found || it.Label == "World map"
	}
	if !found {
		t.Error("View menu has no World map")
	}
	v.wm.show(winWorldMap)
	u.Window.Canvas().Capture() // lays the window out, which draws the map
	view := v.worldMap.view
	if view.img.Image == nil {
		t.Fatal("no map drawn")
	}
	if b := view.img.Image.Bounds(); b.Dx() <= b.Dy() {
		t.Errorf("Mercator map %v is not wider than high", b)
	}
	if got := v.worldMap.bar.Text; !strings.Contains(got, "ES5TV  home  Estonia  KO38 (station)") {
		t.Errorf("bar without a call: %q", got)
	}
	// The call in the entry line is located (no QRZ.com here: its country)
	// and given with bearing and distance.
	v.entry.call.SetText("K1ABC")
	if got := v.worldMap.bar.Text; !strings.HasPrefix(got, "K1ABC  Az 30") || !strings.Contains(got, "United States") || !strings.Contains(got, " km  country") {
		t.Errorf("bar for K1ABC: %q", got)
	}
	if p := v.worldMap.partner; p == nil || !p.OK {
		t.Errorf("K1ABC not located: %+v", p)
	}
	screenshot(t, u, "worldmap.png")

	// The context menu changes and saves the options.
	item := func(path ...string) *fyne.MenuItem {
		items := v.worldMap.menu().Items
		for i, label := range path {
			for _, it := range items {
				if it.Label == label {
					if i == len(path)-1 {
						return it
					}
					items = it.ChildMenu.Items
				}
			}
		}
		t.Fatalf("no menu item %v", path)
		return nil
	}
	if !item("Day and night", "Shade the night side").Checked || !item("Day and night", "Twilight", "Nautical (sun 12° down)").Checked {
		t.Error("defaults not checked")
	}
	// A station nearby: the map zooms to it and home ("Zoom to worked
	// station", on by default); the option toggles and is saved.
	if !item("Zoom to worked station").Checked {
		t.Error("Zoom to worked station not checked by default")
	}
	v.entry.call.SetText("OH2BH")
	// The map moved from the K1ABC view to the OH2BH one and ends on it.
	if pic := v.worldMap.pic; pic.Image != view.img.Image || pic.Frame().LatSpan > 10 {
		t.Errorf("after the move: frame %+v, shown %v", pic.Frame(), pic.Image == view.img.Image)
	}
	screenshot(t, u, "worldmap-near.png")
	item("Zoom to worked station").Action()
	if m.Settings().WorldMap.FitStation || item("Zoom to worked station").Checked {
		t.Error("Zoom to worked station not switched off")
	}
	item("Zoom to worked station").Action()
	item("Projection", "Azimuthal").Action()
	if b := view.img.Image.Bounds(); b.Dx() != b.Dy() || m.Settings().WorldMap.Projection != "azimuthal" {
		t.Errorf("azimuthal map %v, projection %q", b, m.Settings().WorldMap.Projection)
	}
	if !item("Projection", "Azimuthal").Checked {
		t.Error("Azimuthal not checked")
	}
	item("Zoom in").Action()
	view.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.Delta{DY: 1}})
	if z := m.Settings().WorldMap.Zoom; z < 1.25 || z > 1.27 {
		t.Errorf("zoom %v, want 1.2 × 1.05", z)
	}
	item("Day and night", "Day/night line only").Action()
	if !m.Settings().WorldMap.TerminatorOnly {
		t.Error("terminator line only not saved")
	}
	screenshot(t, u, "worldmap-azimuthal.png")
	v.wm.hide(winWorldMap)
	u.closeView()
}

// testMessages checks the function key message editor: one row per key,
// CQ (run) on the left and S&P on the right.
func testMessages(t *testing.T, u *UI) {
	msgs := u.view.ses.Messages()
	rows, entries := messageRows(msgs)
	if len(rows.Objects) != 1+len(app.MessageKeys) || len(entries) != 2*len(app.MessageKeys) {
		t.Fatalf("%d rows, %d entries", len(rows.Objects), len(entries))
	}
	for i, mk := range app.MessageKeys {
		cols := rows.Objects[i+1].(*fyne.Container).Objects[0].(*fyne.Container).Objects // the two entry columns
		run, sp := cols[0].(*fieldEntry), cols[1].(*fieldEntry)
		if run != entries[mk.RunID()] || sp != entries[mk.SPID()] {
			t.Errorf("%s: columns are not CQ, S&P", mk.Name)
		}
		if run.Text != msgs[mk.RunID()] || sp.Text != msgs[mk.SPID()] {
			t.Errorf("%s: texts %q / %q", mk.Name, run.Text, sp.Text)
		}
	}
	u.view.messagesDialog()
	screenshot(t, u, "messages.png")
	u.Window.Canvas().Overlays().Top().Hide()

	// Enter in a message saves the set, and in the note dialog the note.
	c := u.Window.Canvas()
	u.view.messagesDialog()
	top := c.Overlays().Top()
	var f1 *fieldEntry
	for _, o := range test.LaidOutObjects(top) {
		if e, ok := o.(*fieldEntry); ok && f1 == nil {
			f1 = e
		}
	}
	f1.SetText("CQ TEST {mycall}")
	f1.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if got := u.view.ses.Messages()[app.MessageKeys[0].RunID()]; got != "CQ TEST {mycall}" || c.Overlays().Top() == top {
		t.Errorf("Enter in the messages: F1 %q, dialog open %v", got, c.Overlays().Top() == top)
	}
	q := u.view.lastQSO()
	u.view.noteDialog(q)
	top = c.Overlays().Top()
	note := c.Focused().(*fieldEntry)
	test.Type(note, "weak signal")
	note.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if now, _ := u.view.ses.QSO(q.ID); now.Note != "weak signal" || c.Overlays().Top() == top {
		t.Errorf("Enter in the note: note %q, dialog open %v", now.Note, c.Overlays().Top() == top)
	}
}

// TestSolar opens the Solar data window on a stand-in for the feed and
// checks its values, colours and HF table.
func TestSolar(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<solar><solardata><source>N0NBH</source><updated> 05 Nov 2026 1307 GMT</updated>
<solarflux>111</solarflux><aindex> 10</aindex><kindex> 5</kindex><xray>B6.7</xray><sunspots>64</sunspots>
<heliumline>116.2</heliumline><protonflux>12</protonflux><electonflux>2200</electonflux><aurora> 2</aurora>
<latdegree>66.5</latdegree><solarwind>346.9</solarwind><magneticfield>  2.1</magneticfield>
<calculatedconditions><band name="80m-40m" time="day">Fair</band><band name="30m-20m" time="day">Good</band>
<band name="17m-15m" time="day">Fair</band><band name="12m-10m" time="day">Poor</band>
<band name="80m-40m" time="night">Good</band><band name="30m-20m" time="night">Good</band>
<band name="17m-15m" time="night">Fair</band><band name="12m-10m" time="night">Poor</band></calculatedconditions>
<calculatedvhfconditions><phenomenon name="vhf-aurora" location="northern_hemi">Band Closed</phenomenon>
<phenomenon name="E-Skip" location="europe">Band Closed</phenomenon><phenomenon name="E-Skip" location="europe_6m">50MHz ES</phenomenon>
</calculatedvhfconditions><geomagfield>VR QUIET</geomagfield><signalnoise>S0-S1</signalnoise><muf>NoRpt</muf>
</solardata></solar>`))
	}))
	defer feed.Close()
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Solar().URL = feed.URL
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))
	if err := m.Create(filepath.Join(dir, "cq.opl"), "CQWW", scoring.Station{Call: "ES5TV", Exchange: "15"}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v := u.view
	found := false
	for _, it := range v.viewMenu().Items {
		found = found || it.Label == "Solar data"
	}
	if !found {
		t.Error("View menu has no Solar data")
	}
	v.wm.show(winSolar)
	texts := map[string]*canvas.Text{}
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *canvas.Text:
			texts[x.Text] = x
		case *fyne.Container:
			for _, c := range x.Objects {
				walk(c)
			}
		}
	}
	walk(v.solar.box)
	for _, s := range []string{"Solar flux", "111", "K index", "HF conditions", "80-40m", "Sporadic E, Europe 6 m", "Updated 2026-11-05 13:07Z · Data: N0NBH, hamqsl.com"} {
		if texts[s] == nil {
			t.Errorf("no %q in the window", s)
		}
	}
	if k := texts["5"]; k == nil || k.Color != levelColor("poor") {
		t.Error("K index 5 not shown as poor")
	}
	screenshot(t, u, "solar.png")
}

// editID is the id of the QSO being edited in the entry line, or 0.
func editID(v *logView) int {
	if v.entry.editing == nil {
		return 0
	}
	return v.entry.editing.ID
}

// clickTarget is the object a mouse click at pos reaches with the real
// (GLFW) driver: the deepest visible object that takes taps, focus or
// mouse events of any kind. (The test driver looks for one that takes
// the event in question, so it would not catch a right-click that the
// real program never delivers.)
func clickTarget(c fyne.Canvas, pos fyne.Position) fyne.CanvasObject {
	var found fyne.CanvasObject
	var walk func(o fyne.CanvasObject, origin fyne.Position)
	walk = func(o fyne.CanvasObject, origin fyne.Position) {
		if o == nil || !o.Visible() {
			return
		}
		p, sz := origin.Add(o.Position()), o.Size()
		if pos.X < p.X || pos.Y < p.Y || pos.X >= p.X+sz.Width || pos.Y >= p.Y+sz.Height {
			return
		}
		switch o.(type) {
		case fyne.Tappable, fyne.SecondaryTappable, fyne.DoubleTappable, fyne.Focusable, desktop.Mouseable:
			found = o
		}
		var kids []fyne.CanvasObject
		switch x := o.(type) {
		case *fyne.Container:
			kids = x.Objects
		case fyne.Widget:
			kids = test.WidgetRenderer(x).Objects()
		}
		for _, k := range kids {
			walk(k, p)
		}
	}
	walk(c.Content(), fyne.Position{})
	return found
}
