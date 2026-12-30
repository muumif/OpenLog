package desktop

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

var escKey = &fyne.KeyEvent{Name: fyne.KeyEscape}

// TestEscapeClosesDialogs closes dialogs with Esc: with nothing focused
// (the window's key handler), from a text field, a password field, a
// check box and a drop-down, and only the top one of two.
func TestEscapeClosesDialogs(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("esc")
	w.Resize(fyne.NewSize(800, 600))
	c := w.Canvas()
	escapeKeys(c)

	text, pw, check, sel := newTextEntry(), newPasswordEntry(), newEscCheck("check", nil), newEscSelect([]string{"a", "b"}, nil)
	for _, input := range []fyne.Focusable{nil, text, pw, check, sel} {
		cancelled := false
		d := dialog.NewCustomConfirm("Test", "OK", "Cancel", container.NewVBox(text, pw, check, sel), func(ok bool) { cancelled = !ok }, w)
		showDialog(d, w)
		if input == nil {
			c.OnTypedKey()(escKey)
		} else {
			c.Focus(input)
			input.TypedKey(escKey)
		}
		if c.Overlays().Top() != nil || !cancelled {
			t.Errorf("%T: Esc did not cancel the dialog", input)
		}
	}

	// Two dialogs: Esc closes the one on top, then the other.
	showDialog(dialog.NewInformation("Below", "", w), w)
	showDialog(dialog.NewInformation("Above", "", w), w)
	c.OnTypedKey()(escKey)
	if n := len(c.Overlays().List()); n != 1 {
		t.Fatalf("after one Esc %d dialogs open, want 1", n)
	}
	c.OnTypedKey()(escKey)
	if c.Overlays().Top() != nil {
		t.Error("second Esc left a dialog open")
	}

	// A typed key other than Esc still types.
	test.Type(text, "abc")
	if text.Text != "abc" {
		t.Errorf("text field %q", text.Text)
	}
}

// TestEnterConfirms confirms dialogs with Enter: from a text field in a
// form, a password field, a field in a scrolling tab, a combo box, and
// from the fields of formDialog. A multi-line field and one with its
// own Enter action keep theirs.
func TestEnterConfirms(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("enter")
	w.Resize(fyne.NewSize(800, 600))
	enter := &fyne.KeyEvent{Name: fyne.KeyReturn}

	text, pw, tabbed, combo := newTextEntry(), newPasswordEntry(), newTextEntry(), widget.NewSelectEntry([]string{"a"})
	multi, own := newTextEntry(), newTextEntry()
	multi.MultiLine = true
	ownRan := false
	own.OnSubmitted = func(string) { ownRan = true }
	tabs := container.NewAppTabs(container.NewTabItem("Page", container.NewVScroll(container.NewVBox(tabbed))))
	content := container.NewVBox(widget.NewForm(widget.NewFormItem("Text", text), widget.NewFormItem("Password", pw)),
		tabs, combo, multi, own)
	w.SetContent(content)
	confirmed := 0
	enterConfirms(content, func() { confirmed++ })
	for i, e := range []fyne.Focusable{text, pw, tabbed, combo} {
		before := confirmed
		e.TypedKey(enter)
		if confirmed != before+1 {
			t.Errorf("field %d (%T): Enter did not confirm", i, e)
		}
	}
	confirmed = 0
	multi.TypedKey(enter)
	own.TypedKey(enter)
	if confirmed != 0 || !ownRan || multi.Text != "\n" {
		t.Errorf("multi-line %q, own action %v, confirmed %d", multi.Text, ownRan, confirmed)
	}

	// formDialog: Enter saves and closes, as its confirm button does.
	w.SetContent(widget.NewLabel(""))
	field := newTextEntry()
	saved := ""
	formDialog(w, "Note", "Save", []*widget.FormItem{widget.NewFormItem("Note", field)}, fyne.NewSize(400, 160), func() { saved = field.Text })
	test.Type(field, "worked on 2nd try")
	field.TypedKey(enter)
	if saved != "worked on 2nd try" || w.Canvas().Overlays().Top() != nil {
		t.Errorf("formDialog Enter: saved %q, dialog open %v", saved, w.Canvas().Overlays().Top() != nil)
	}
}

// TestSearchSelect searches the radio models: the list narrows to the
// options with every word, Enter picks the first, Esc closes the list
// without changing the choice.
func TestSearchSelect(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("search")
	models := []string{"", "Icom IC-7300", "Icom IC-7610", "Kenwood TS-590S", "Yaesu FTDX101D"}
	s := newSearchSelect(models, nil)
	s.SetSelected("Icom IC-7610")
	w.SetContent(container.NewVBox(s))
	w.Resize(fyne.NewSize(600, 500))

	test.Tap(s)
	if s.popup == nil || !s.popup.Visible() || w.Canvas().Focused() != s.search {
		t.Fatal("tapping did not open the list with the search focused")
	}
	test.Type(s.search, "icom 73")
	if len(s.shown) != 1 || s.shown[0] != "Icom IC-7300" {
		t.Fatalf("search icom 73: %v", s.shown)
	}
	s.search.TypedKey(escKey)
	if s.popup.Visible() || s.Selected != "Icom IC-7610" {
		t.Errorf("Esc: list open %v, selected %q", s.popup.Visible(), s.Selected)
	}

	s.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace}) // the keyboard opens it too
	if !s.popup.Visible() || len(s.shown) != len(models) {
		t.Fatalf("Space: open %v, %d shown", s.popup.Visible(), len(s.shown))
	}
	test.Type(s.search, "ken")
	s.search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if s.popup.Visible() || s.Selected != "Kenwood TS-590S" {
		t.Errorf("Enter: list open %v, selected %q", s.popup.Visible(), s.Selected)
	}
	if optionText("") != "none" {
		t.Error("the empty model is not listed as none")
	}
}

// TestKeyHelpSearch narrows Help → Keyboard and commands to the rows with
// every word, under their section titles.
func TestKeyHelpSearch(t *testing.T) {
	keys := keyBindings(nil)
	all := keyHelp(keys, "")
	for _, want := range []string{"Entry line", "Ctrl+Tab", "Alt+F10  Alt+PgUp", "Ctrl+W  Alt+W", "Message placeholders", "On a Mac"} {
		if !strings.Contains(all, want) {
			t.Errorf("help lacks %q", want)
		}
	}
	band := keyHelp(keys, "BAND up")
	if !strings.Contains(band, "Alt+F2") || !strings.HasPrefix(band, "Commands and windows") ||
		strings.Contains(band, "send message") || strings.Contains(band, "Entry line") {
		t.Errorf("search band up:\n%s", band)
	}
	if mac := keyHelp(keys, "on a mac"); !strings.Contains(mac, "Option key") {
		t.Errorf("a matching title shows its whole section:\n%s", mac)
	}
	if got := keyHelp(keys, "zzzz"); got != "" {
		t.Errorf("no match: %q", got)
	}
	// The operator's keys: CW faster on Ctrl+Shift+F, none for band up.
	moved := keyHelp(keyBindings(map[string][]string{"cw_faster": {"Ctrl+Shift+F"}, "band_up": {}}), "")
	if !strings.Contains(moved, "Ctrl+Shift+F") || strings.Contains(moved, "Alt+F10") || strings.Contains(moved, "Band up") {
		t.Errorf("help with changed keys:\n%s", moved)
	}
}

// keyHelpDialog finds the search and text of the open help dialog.
func keyHelpDialog(t *testing.T, c fyne.Canvas) (*fieldEntry, *widget.Label) {
	t.Helper()
	var search *fieldEntry
	var text *widget.Label
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *fieldEntry:
			search = x
		case *widget.Label:
			if x.TextStyle.Monospace {
				text = x
			}
		case *fyne.Container:
			for _, o := range x.Objects {
				walk(o)
			}
		case fyne.Widget:
			for _, o := range test.TempWidgetRenderer(t, x).Objects() {
				walk(o)
			}
		}
	}
	walk(c.Overlays().Top())
	if search == nil || text == nil {
		t.Fatal("help dialog without search or text")
	}
	return search, text
}
