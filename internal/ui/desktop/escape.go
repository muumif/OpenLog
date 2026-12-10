package desktop

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Esc closes the dialog or pop-up on top of a window, as its Cancel or
// Close button would. Fyne hands a key only to the focused widget, or to
// the window when none has focus, so both pass Esc on to escape: the
// window's key handler (captureKeys) and the inputs dialogs are built
// from (fieldEntry, newTextEntry, newPasswordEntry, escCheck,
// escSelect). Fyne's own pop-up menus close on Esc themselves.

// escClosers are what Esc does while an overlay is on top, by overlay.
// Only touched on the UI goroutine.
var escClosers = map[fyne.CanvasObject]func(){}

// closable is a dialog Esc can close: dialog.Dialog and *dialog.FileDialog.
type closable interface {
	Show()
	Dismiss()
	SetOnClosed(func())
}

// showDialog shows d over w; Esc dismisses it like its Cancel or Close
// button.
func showDialog(d closable, w fyne.Window) {
	c := w.Canvas()
	below := c.Overlays().Top()
	d.Show()
	top := c.Overlays().Top()
	if top == nil || top == below { // a native file dialog: no overlay of ours
		return
	}
	escClosers[top] = d.Dismiss
	d.SetOnClosed(func() { delete(escClosers, top) })
}

// onEscape makes Esc run close while the overlay just shown on c (a
// pop-up of our own) is on top; forget removes it again.
func onEscape(c fyne.Canvas, close func()) (forget func()) {
	top := c.Overlays().Top()
	if top == nil {
		return func() {}
	}
	escClosers[top] = close
	return func() { delete(escClosers, top) }
}

// escape closes what is on top of c, if Esc closes it, and reports
// whether it did.
func escape(c fyne.Canvas) bool {
	if c == nil {
		return false
	}
	top := c.Overlays().Top()
	if top == nil {
		return false
	}
	if close, ok := escClosers[top]; ok {
		close()
		return true
	}
	return false
}

// escapeKeys makes the window c pass Esc to escape when nothing in it has
// the keyboard (the log chooser; the log view has its own key handler).
func escapeKeys(c fyne.Canvas) {
	c.SetOnTypedKey(func(k *fyne.KeyEvent) {
		if k.Name == fyne.KeyEscape {
			escape(c)
		}
	})
}

// escapeFrom passes Esc typed into obj to escape.
func escapeFrom(obj fyne.CanvasObject, k *fyne.KeyEvent) bool {
	if k.Name != fyne.KeyEscape {
		return false
	}
	app := fyne.CurrentApp()
	if app == nil {
		return false
	}
	return escape(app.Driver().CanvasForObject(obj))
}

// newTextEntry is a plain text input for dialogs: what is typed is kept
// as typed, and Esc closes the dialog.
func newTextEntry() *fieldEntry {
	e := &fieldEntry{keepCase: true}
	e.Wrapping = fyne.TextWrapOff
	e.ExtendBaseWidget(e)
	return e
}

// newPasswordEntry is a password input for dialogs, with a button that
// shows the password, as widget.NewPasswordEntry has.
func newPasswordEntry() *fieldEntry {
	e := newTextEntry()
	e.Password = true
	var reveal *widget.Button
	reveal = widget.NewButtonWithIcon("", theme.VisibilityOffIcon(), func() {
		e.Password = !e.Password
		if e.Password {
			reveal.SetIcon(theme.VisibilityOffIcon())
		} else {
			reveal.SetIcon(theme.VisibilityIcon())
		}
		e.Refresh()
	})
	reveal.Importance = widget.LowImportance
	e.ActionItem = reveal
	return e
}

// escCheck is a check box for dialogs: Esc closes the dialog when the box
// has the keyboard.
type escCheck struct{ widget.Check }

func newEscCheck(label string, changed func(bool)) *escCheck {
	c := &escCheck{}
	c.Text, c.OnChanged = label, changed
	c.ExtendBaseWidget(c)
	return c
}

func (c *escCheck) TypedKey(k *fyne.KeyEvent) {
	if !escapeFrom(c, k) {
		c.Check.TypedKey(k)
	}
}

// escSelect is a drop-down for dialogs: Esc closes the dialog when it has
// the keyboard (its open list closes on Esc by itself).
type escSelect struct{ widget.Select }

func newEscSelect(options []string, changed func(string)) *escSelect {
	s := &escSelect{}
	s.Options, s.OnChanged = options, changed
	s.PlaceHolder = widget.NewSelect(nil, nil).PlaceHolder // Fyne's own, translated
	s.ExtendBaseWidget(s)
	return s
}

func (s *escSelect) TypedKey(k *fyne.KeyEvent) {
	if !escapeFrom(s, k) {
		s.Select.TypedKey(k)
	}
}
