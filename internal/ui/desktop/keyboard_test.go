package desktop

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/config"
)

// TestParseKey checks that keys are read in any case and with other
// names, and written one way.
func TestParseKey(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Alt+F10", "Alt+F10"},
		{"alt+pageup", "Alt+PgUp"},
		{"Option+Prior", "Alt+PgUp"},
		{"shift+control+f12", "Ctrl+Shift+F12"},
		{"Ctrl+Return", "Ctrl+Enter"},
		{"Ctrl++", "Ctrl++"},
		{"Ctrl+,", "Ctrl+,"},
		{"Cmd+1", superWord() + "+1"},
	} {
		cs, err := parseKey(tc.in)
		if err != nil {
			t.Errorf("parseKey(%q): %v", tc.in, err)
			continue
		}
		if got := keyText(cs); got != tc.want {
			t.Errorf("parseKey(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "Ctrl+", "Hyper+A", "Ctrl+F13", "Alt+Banana"} {
		if _, err := parseKey(bad); err == nil {
			t.Errorf("parseKey(%q) took it", bad)
		}
	}
	keypad := &desktop.CustomShortcut{KeyName: fyne.KeyEnter, Modifier: fyne.KeyModifierControl}
	if got := keyText(keypad); got != "Ctrl+Enter" {
		t.Errorf("keypad Enter written %s", got)
	}

	copyMod := "Ctrl"
	if runtime.GOOS == "darwin" {
		copyMod = superWord()
	}
	for _, k := range []string{"Shift+F3", "F5", copyMod + "+C", copyMod + "+V"} {
		cs, _ := parseKey(k)
		if checkKey(cs) == nil {
			t.Errorf("%s can be bound", k)
		}
	}
}

// TestKeyBindings checks the defaults, the operator's keys replacing
// them, an empty list taking them away, and that a key is never bound
// twice.
func TestKeyBindings(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range keyActions {
		if ids[a.id] {
			t.Errorf("action %s twice", a.id)
		}
		ids[a.id] = true
		if a.entry && a.run == nil && a.menu == menuEntry {
			t.Errorf("%s: an entry-line action without a menu item needs run", a.id)
		}
	}
	if err := checkKeySet(nil); err != nil {
		t.Errorf("the defaults: %v", err)
	}

	def := keyBindings(nil)
	alt10 := &desktop.CustomShortcut{KeyName: fyne.KeyF10, Modifier: fyne.KeyModifierAlt}
	altPgUp := &desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: fyne.KeyModifierAlt}
	if def.action(alt10) != "cw_faster" || def.action(altPgUp) != "cw_faster" {
		t.Errorf("Alt+F10 is %q, Alt+PgUp %q", def.action(alt10), def.action(altPgUp))
	}
	keypad := &desktop.CustomShortcut{KeyName: fyne.KeyEnter, Modifier: fyne.KeyModifierControl}
	if def.action(keypad) != "log_only" {
		t.Errorf("Ctrl+keypad Enter is %q", def.action(keypad))
	}

	set := map[string][]string{"cw_faster": {"ctrl+shift+f"}, "band_up": {}, "band_down": {"Alt+F2"}}
	m := keyBindings(set)
	if m.action(alt10) != "" || m.action(altPgUp) != "" || strings.Join(m.texts("cw_faster"), " ") != "Ctrl+Shift+F" {
		t.Errorf("cw_faster bound to %v", m.texts("cw_faster"))
	}
	if len(m.of("band_up")) != 0 || strings.Join(m.texts("band_down"), " ") != "Alt+F2" {
		t.Errorf("band up %v, band down %v", m.texts("band_up"), m.texts("band_down"))
	}
	if err := checkKeySet(set); err != nil {
		t.Errorf("moving band down to Alt+F2: %v", err)
	}
	twice := map[string][]string{"band_down": {"Alt+F2"}} // band up keeps Alt+F2 too
	if err := checkKeySet(twice); err == nil || !strings.Contains(err.Error(), "Alt+F2") {
		t.Errorf("Alt+F2 twice: %v", err)
	}
	if got := keyBindings(twice).texts("band_up"); len(got) != 0 {
		t.Errorf("a key bound twice goes to the first action only; band up has %v", got)
	}
}

// TestKeyboardSettings presses keys in Settings → Keyboard: the first
// replaces, the next add, Backspace clears, the arrow restores; Save
// keeps only the changes and refuses a key bound twice.
func TestKeyboardSettings(t *testing.T) {
	a := test.NewTempApp(t)
	cfg := config.Defaults()
	cfg.Keys = map[string][]string{"spot_myself": {}, "some_future_action": {"Ctrl+F9"}}
	ed := newSettingsEditor(a.NewWindow("s"), &cfg)
	ed.build()
	ed.open("Keyboard")
	if got := ed.pages.Selected().Text; got != "Keyboard" {
		t.Fatalf("opened on %q", got)
	}
	faster, spot := ed.keys["cw_faster"], ed.keys["spot_myself"]
	if faster.Text != "Alt+F10, Alt+PgUp" || spot.Text != "" {
		t.Errorf("faster shows %q, spot myself %q", faster.Text, spot.Text)
	}

	press := func(b *keyBox, s fyne.Shortcut) { b.TypedShortcut(s) }
	faster.FocusGained()
	press(faster, &desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift})
	press(faster, &desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: fyne.KeyModifierAlt})
	if faster.Text != "Ctrl+Shift+F, Alt+PgUp" {
		t.Errorf("after two keys: %q", faster.Text)
	}
	faster.FocusLost()

	band := ed.keys["band_down"]
	band.FocusGained()
	band.TypedKey(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	if band.Text != "" {
		t.Errorf("Backspace left %q", band.Text)
	}
	band.TypedRune('x')
	if band.Text != "" {
		t.Errorf("typing put %q in a key box", band.Text)
	}

	// Alt+F2 is band up's: both boxes say so, as does the list, with
	// every other problem; Save refuses until they are gone.
	press(band, &desktop.CustomShortcut{KeyName: fyne.KeyF2, Modifier: fyne.KeyModifierAlt})
	if p := ed.keyProblems["band_down"]; !p.Visible() || p.Text != "Alt+F2 is also the key of Band up" {
		t.Errorf("under band down: %q (shown %v)", p.Text, p.Visible())
	}
	if p := ed.keyProblems["band_up"]; !p.Visible() || p.Text != "Alt+F2 is also the key of Band down" {
		t.Errorf("under band up: %q (shown %v)", p.Text, p.Visible())
	}
	if p := ed.keyProblems["band_down"]; ed.keyProblems["cw_faster"].Visible() {
		t.Errorf("a box without a problem is marked: %q", p.Text)
	}
	rate := ed.keys["view_"+winRate]
	rate.FocusGained()
	press(rate, &desktop.CustomShortcut{KeyName: fyne.KeyM, Modifier: fyne.KeyModifierControl}) // ESM's
	press(rate, &desktop.CustomShortcut{KeyName: fyne.KeyInsert, Modifier: fyne.KeyModifierShift})
	note := ed.keyNote.Text
	for _, want := range []string{"Fix these 3", "Alt+F2 is the key of both Band down and Band up", "Ctrl+M is the key of both", "Rate: Shift+Ins: a shortcut needs"} {
		if !strings.Contains(note, want) {
			t.Errorf("the list lacks %q:\n%s", want, note)
		}
	}
	if p := ed.keyProblems["view_"+winRate]; !strings.Contains(p.Text, "also the key of Enter sends messages") || !strings.Contains(p.Text, "needs Ctrl") {
		t.Errorf("under rate: %q", p.Text)
	}
	err := ed.save()
	var issues keysError
	if !errors.As(err, &issues) || len(issues) != 3 {
		t.Errorf("Save with three problems: %v", err)
	}
	band.set(nil)
	rate.set(normalKeys(keyActionByID("view_" + winRate).defaults()))
	if ed.keyNote.Visible() || ed.keyProblems["band_up"].Visible() || ed.keyProblems["view_"+winRate].Visible() {
		t.Errorf("problems stay: %q", ed.keyNote.Text)
	}

	// Ctrl+A reaches the box as Fyne's Select All.
	add := ed.keys["add_to_bandmap"]
	add.FocusGained()
	press(add, &fyne.ShortcutSelectAll{})
	if want := keyText(&desktop.CustomShortcut{KeyName: fyne.KeyA, Modifier: map[bool]fyne.KeyModifier{true: fyne.KeyModifierSuper, false: fyne.KeyModifierControl}[runtime.GOOS == "darwin"]}); add.Text != want {
		t.Errorf("Select All recorded as %q, want %q", add.Text, want)
	}
	ed.keys["add_to_bandmap"].set(normalKeys(keyActionByID("add_to_bandmap").defaults()))

	if err := ed.save(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"cw_faster": "Ctrl+Shift+F Alt+PgUp", "band_down": "", "spot_myself": "", "some_future_action": "Ctrl+F9"}
	if len(cfg.Keys) != len(want) {
		t.Errorf("saved %v", cfg.Keys)
	}
	for id, k := range want {
		got, ok := cfg.Keys[id]
		if !ok || strings.Join(got, " ") != k {
			t.Errorf("saved %s = %v (%v), want %q", id, got, ok, k)
		}
	}

	// The arrow puts the default back; with every default, nothing is saved
	// but the other version's action.
	for _, id := range []string{"cw_faster", "band_down", "spot_myself"} {
		b := ed.keys[id]
		b.set(normalKeys(keyActionByID(id).defaults()))
	}
	if err := ed.save(); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Keys) != 1 || cfg.Keys["some_future_action"] == nil {
		t.Errorf("all defaults saved as %v", cfg.Keys)
	}
}

// TestKeysRebound checks that the keys of the settings reach the menus and
// the entry line: CW faster moved, band down taken away, the entry line's
// wipe on another key.
func TestKeysRebound(t *testing.T) {
	v := cwView(t, config.Keyer{})
	u := v.u
	if err := u.Manager.UpdateSettings(func(s *config.Settings) {
		s.Keys = map[string][]string{"cw_faster": {"Ctrl+Shift+F"}, "band_down": {}, "clear_entry": {"Ctrl+Shift+K"}}
	}); err != nil {
		t.Fatal(err)
	}
	u.showLog()
	v = u.view
	menu := u.Window.MainMenu()

	faster := findMenuItem(menu, "Faster")
	if faster == nil {
		t.Fatal("no Faster item")
	}
	if sc, ok := faster.Shortcut.(*desktop.CustomShortcut); !ok || keyText(sc) != "Ctrl+Shift+F" {
		t.Errorf("Faster shortcut %v", faster.Shortcut)
	}
	if it := findMenuItem(menu, "Band down"); it == nil || it.Shortcut != nil {
		t.Errorf("Band down: %+v", it)
	}
	if it := findMenuItem(menu, "Clear entry  (Ctrl+Shift+K, F11)"); it == nil {
		t.Error("Clear entry does not show its keys")
	}

	e := v.entry
	ctrlW := &desktop.CustomShortcut{KeyName: fyne.KeyW, Modifier: fyne.KeyModifierControl}
	e.call.SetText("OH2BH")
	e.call.TypedShortcut(ctrlW)
	if e.call.Text != "OH2BH" {
		t.Error("Ctrl+W still wipes")
	}
	e.call.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift})
	if e.call.Text != "" {
		t.Error("Ctrl+Shift+K does not wipe")
	}
	registered := map[string]bool{}
	for _, sc := range v.chords {
		registered[sc.ShortcutName()] = true
	}
	if registered[ctrlW.ShortcutName()] || !registered[(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift}).ShortcutName()] {
		t.Error("the canvas has the old wipe key, or not the new one")
	}

	// Save with a clash keeps the dialog open on the clashing box, with
	// the error over it; nothing typed is lost.
	u.showSettings("Keyboard")
	c := u.Window.Canvas()
	settings := c.Overlays().Top()
	var boxes []*keyBox
	var scrolls []*container.Scroll
	var tabs *container.AppTabs
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *keyBox:
			boxes = append(boxes, x)
			return
		case *container.Scroll:
			scrolls = append(scrolls, x)
		case *container.AppTabs:
			tabs = x
		case *fyne.Container:
			for _, ch := range x.Objects {
				walk(ch)
			}
			return
		}
		if w, ok := o.(fyne.Widget); ok {
			for _, ch := range test.WidgetRenderer(w).Objects() {
				walk(ch)
			}
		}
	}
	walk(settings)
	if len(boxes) != len(keyActions) {
		t.Fatalf("%d key boxes, want %d", len(boxes), len(keyActions))
	}
	var network *keyBox // near the bottom of the page
	for i, a := range keyActions {
		if a.id == "view_"+winNetwork {
			network = boxes[i]
		}
	}
	network.set([]string{"Ctrl+Q"}) // Jump to newest QSO's
	tabs.SelectIndex(0)
	tapButton(t, c, "Save")
	if n := len(c.Overlays().List()); n != 2 || c.Overlays().List()[0] != settings {
		t.Fatalf("after Save with a clash: %d overlays, want the settings and the error", n)
	}
	if got := tabs.Selected().Text; got != "Keyboard" {
		t.Errorf("Save with a clash shows page %q", got)
	}
	scrolled := false
	for _, sc := range scrolls {
		scrolled = scrolled || sc.Visible() && sc.Offset.Y > 0
	}
	if !scrolled {
		t.Error("the page is not scrolled to the clash")
	}
	if network.Text != "Ctrl+Q" {
		t.Errorf("the key typed is lost: %q", network.Text)
	}
	c.Overlays().Remove(c.Overlays().Top()) // the error
	network.set(normalKeys(keyActionByID("view_" + winNetwork).defaults()))
	tapButton(t, c, "Save")
	if c.Overlays().Top() != nil {
		t.Error("Save without problems leaves the dialog open")
	}
	menu = u.Window.MainMenu()
	faster = findMenuItem(menu, "Faster")

	// While a key box has the keyboard the menu has no shortcuts.
	restore := u.muteMenuShortcuts()
	if faster.Shortcut != nil {
		t.Error("shortcut not taken off")
	}
	restore()
	if faster.Shortcut == nil {
		t.Error("shortcut not put back")
	}
}
