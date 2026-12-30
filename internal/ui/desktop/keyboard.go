package desktop

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
)

// Settings → Keyboard: a key box for every action of the key table
// (keys.go), grouped by menu.

// keyBox shows an action's keys and takes new ones. The first key pressed
// after it gets the keyboard replaces the keys shown, the next ones are
// added; Backspace or Delete takes them all away. Nothing can be typed in.
type keyBox struct {
	widget.Entry
	keys      []string
	fresh     bool       // no key pressed since it got the keyboard
	onChanged func()     // after the keys change
	onFocus   func(bool) // it got (true) or lost the keyboard
}

func newKeyBox(keys []string) *keyBox {
	b := &keyBox{}
	b.Wrapping = fyne.TextWrapOff
	b.Scroll = container.ScrollNone // the keys fit: no scroller clipping the text
	b.ExtendBaseWidget(b)
	b.SetPlaceHolder("None")
	b.set(keys)
	return b
}

// set shows keys as the box's keys.
func (b *keyBox) set(keys []string) {
	b.keys = slices.Clone(keys)
	b.SetText(strings.Join(b.keys, ", "))
	if b.onChanged != nil {
		b.onChanged()
	}
}

func (b *keyBox) FocusGained() {
	b.fresh = true
	if b.onFocus != nil {
		b.onFocus(true)
	}
	b.Entry.FocusGained()
}

func (b *keyBox) FocusLost() {
	if b.onFocus != nil {
		b.onFocus(false)
	}
	b.Entry.FocusLost()
}

// TypedShortcut takes the key pressed: every key with a modifier but
// Shift alone arrives here (the menus have no shortcuts while the
// settings are open), the editing keys as Fyne's own shortcuts.
func (b *keyBox) TypedShortcut(s fyne.Shortcut) {
	cs, ok := customOf(s)
	if !ok {
		return
	}
	text := keyText(cs)
	keys := b.keys
	if b.fresh {
		keys, b.fresh = nil, false
	}
	if !slices.Contains(keys, text) {
		keys = append(slices.Clone(keys), text)
	}
	b.set(keys)
}

// TypedKey clears the box on Backspace or Delete; Esc closes the dialog,
// Tab moves on. Other keys do nothing.
func (b *keyBox) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyBackspace, fyne.KeyDelete:
		b.fresh = false
		b.set(nil)
	default:
		escapeFrom(b, k)
	}
}

func (b *keyBox) TypedRune(rune) {}

// TappedSecondary offers no Paste menu: keys are pressed, not typed.
func (b *keyBox) TappedSecondary(*fyne.PointEvent) {}

// keysEditor is the Keyboard page's list of actions, and copies their
// keys back into the settings on Save: only those that differ from the
// defaults, so that new defaults reach the others.
func (ed *settingsEditor) keysEditor(f app.Setting) fyne.CanvasObject {
	v, ok := app.SettingField(ed.cfg, f.Path)
	if !ok {
		return widget.NewLabel("")
	}
	set, _ := v.Interface().(map[string][]string)
	ed.keyNote = problemLabel()
	ed.keyProblems = map[string]*widget.Label{}
	form := container.New(layout.NewFormLayout()) // one form: one label column
	group := ""
	for _, a := range keyActions {
		if a.menu != group {
			group = a.menu
			title := group + " menu"
			if group == menuEntry {
				title = group
			}
			form.Add(widget.NewRichText(&widget.TextSegment{Text: title,
				Style: widget.RichTextStyle{ColorName: theme.ColorNamePrimary, TextStyle: fyne.TextStyle{Bold: true}}}))
			form.Add(layout.NewSpacer())
		}
		kb := newKeyBox(normalKeys(actionKeys(set, a)))
		kb.onChanged = ed.checkKeys
		kb.onFocus = func(focused bool) { ed.menuKeys(!focused) }
		ed.keys[a.id] = kb
		reset := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() { kb.set(normalKeys(a.defaults())) })
		reset.Importance = widget.LowImportance
		problem := problemLabel()
		ed.keyProblems[a.id] = problem
		form.Add(formLabel(a.label))
		form.Add(container.NewVBox(container.NewBorder(nil, nil, nil, reset, kb), problem))
	}
	box := container.NewVBox(ed.keyNote, form)
	ed.apply = append(ed.apply, func() error {
		out := ed.keySet(set)
		if err := checkKeySet(out); err != nil {
			return err
		}
		if len(out) == 0 {
			out = nil
		}
		v.Set(reflect.ValueOf(out))
		return nil
	})
	return box
}

// menuKeys takes the shortcuts off the menu (off false) or puts them
// back: a menu shortcut would take the key before the key box does.
func (ed *settingsEditor) menuKeys(on bool) {
	switch {
	case !on && ed.unmute == nil && ed.mute != nil:
		ed.unmute = ed.mute()
	case on && ed.unmute != nil:
		ed.unmute()
		ed.unmute = nil
	}
}

// keySet is the key settings as the boxes have them: the actions whose
// keys differ from the defaults, and the actions of old (another
// version's) in set.
func (ed *settingsEditor) keySet(set map[string][]string) map[string][]string {
	out := map[string][]string{}
	for id, k := range set {
		if keyActionByID(id) == nil {
			out[id] = k
		}
	}
	for _, a := range keyActions {
		kb := ed.keys[a.id]
		if kb == nil || slices.Equal(kb.keys, normalKeys(a.defaults())) {
			continue
		}
		out[a.id] = append([]string{}, kb.keys...)
	}
	return out
}

// problemLabel is the red text of what is wrong with keys, hidden while
// nothing is.
func problemLabel() *widget.Label {
	l := widget.NewLabel("")
	l.Importance = widget.DangerImportance
	l.Wrapping = fyne.TextWrapWord
	l.Hide()
	return l
}

// showProblem shows text in l, or hides l for "".
func showProblem(l *widget.Label, text string) {
	l.SetText(text)
	if text == "" {
		l.Hide()
	} else {
		l.Show()
	}
}

// checkKeys shows what is wrong with the keys as they are now: every
// issue in the list above them, and under each box what is wrong with
// its keys, so that a clash shows at both boxes.
func (ed *settingsEditor) checkKeys() {
	if ed.keyNote == nil || len(ed.keys) < len(keyActions) || len(ed.keyProblems) < len(keyActions) {
		return // still being built
	}
	issues := keyIssues(ed.keySet(nil))
	rows := map[string][]string{}
	var list []string
	for _, is := range issues {
		list = append(list, "• "+is.text())
		for _, id := range is.ids {
			rows[id] = append(rows[id], is.rowText(id))
		}
	}
	head := ""
	switch len(issues) {
	case 0:
	case 1:
		head = "Fix this before saving:\n"
	default:
		head = fmt.Sprintf("Fix these %d before saving:\n", len(issues))
	}
	if len(list) > 0 {
		showProblem(ed.keyNote, head+strings.Join(list, "\n"))
	} else {
		showProblem(ed.keyNote, "")
	}
	for id, l := range ed.keyProblems {
		showProblem(l, strings.Join(rows[id], "\n"))
	}
	if s := ed.scrolls["Keyboard"]; s != nil {
		s.Content.Refresh()
		s.Refresh()
	}
}

// revealKeys shows the Keyboard page scrolled to the first action with
// a problem, after Save found issues.
func (ed *settingsEditor) revealKeys(issues keysError) {
	ed.open("Keyboard")
	ed.checkKeys()
	if len(issues) == 0 {
		return
	}
	kb, s := ed.keys[issues[0].ids[0]], ed.scrolls["Keyboard"]
	if kb == nil || s == nil {
		return
	}
	d := fyne.CurrentApp().Driver()
	y := d.AbsolutePositionForObject(kb).Y - d.AbsolutePositionForObject(s.Content).Y
	s.ScrollToOffset(fyne.NewPos(0, max(0, y-s.Size().Height/3)))
}

// normalKeys are keys as keyText writes them; one that does not parse is
// kept as it is.
func normalKeys(keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		if cs, err := parseKey(k); err == nil {
			out[i] = keyText(cs)
		} else {
			out[i] = k
		}
	}
	return out
}
