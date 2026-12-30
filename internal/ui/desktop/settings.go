package desktop

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/transport"
)

// settingsEditor builds the settings dialog from app.SettingsLayout and
// copies the widgets back into the settings on Save.
type settingsEditor struct {
	w       fyne.Window
	cfg     reflect.Value // the config.Settings being edited
	models  []string
	ports   []string
	audio   []string                       // capture devices for the recorder
	apply   []func() error                 // copy the widgets back into the settings
	rows    map[string][]fyne.CanvasObject // label and input of each setting, by path
	value   map[string]func() string       // a setting's value as the widgets have it, by path
	selects map[string]*widget.Select      // enumerated settings, by path
	checks  map[string]*escCheck           // on/off settings, by path
	keys    map[string]*keyBox             // Settings → Keyboard, by action id
	keyNote *widget.Label                  // what is wrong with the keys there
	// keyProblems are the red lines under the key boxes, by action id.
	keyProblems map[string]*widget.Label
	// mute takes the shortcuts off the menu while a key box has the
	// keyboard, so that it gets every key; unmute puts them back. nil
	// mute: nothing to take off (tests).
	mute    func() func()
	unmute  func()
	entries map[string]*fieldEntry       // CI-V addresses, by path
	listen  map[string][]func()          // run when the setting at path changes
	heads   map[string]fyne.CanvasObject // each section's top, by section title
	folds   map[string]*widget.Button    // the advanced sections' open/close buttons, by title
	scrolls map[string]*container.Scroll // each page, by page title
	pages   *container.AppTabs
}

// newSettingsEditor is an editor of cfg (a *config.Settings) without
// widgets yet: page adds them, wire connects them.
func newSettingsEditor(w fyne.Window, cfg *config.Settings) *settingsEditor {
	ed := &settingsEditor{
		w: w, cfg: reflect.ValueOf(cfg).Elem(), models: []string{""},
		rows: map[string][]fyne.CanvasObject{}, value: map[string]func() string{},
		selects: map[string]*widget.Select{}, checks: map[string]*escCheck{}, entries: map[string]*fieldEntry{}, keys: map[string]*keyBox{},
		listen: map[string][]func(){}, heads: map[string]fyne.CanvasObject{}, folds: map[string]*widget.Button{}, scrolls: map[string]*container.Scroll{},
	}
	for _, m := range radio.Models() {
		ed.models = append(ed.models, m.Name)
	}
	return ed
}

// showSettings is the settings dialog, opened on the page or section
// named (app.SettingsPageFor: the Settings menu items, KEYER), or on the
// first page. Saving restarts the radios, keyer and services of the open
// log.
func (u *UI) showSettings(open string) {
	cfg := u.Manager.Settings()
	ed := newSettingsEditor(u.Window, &cfg)
	if ports, err := transport.ListSerial(); err == nil {
		for _, p := range ports {
			ed.ports = append(ed.ports, "serial:"+p)
		}
	}
	ed.audio, _ = audio.ListInputs("") // none listed: the names are typed
	ed.build()

	// Save checks the settings before closing the dialog: what is wrong
	// is shown over it, and nothing typed is lost.
	d := dialog.NewCustomWithoutButtons("Settings", ed.pages, u.Window)
	confirm := func() {
		if err := ed.save(); err != nil {
			var keys keysError
			if errors.As(err, &keys) {
				ed.revealKeys(keys)
			}
			u.showError(err)
			return
		}
		d.Hide()
		if err := u.Manager.SetSettings(cfg); err != nil {
			u.showError(err)
			return
		}
		if u.view != nil {
			u.showLog() // the station was restarted with the new settings
		} else {
			u.showChooser() // the data folder may have changed
		}
	}
	cancel := widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), d.Hide)
	save := widget.NewButtonWithIcon("Save", theme.ConfirmIcon(), confirm)
	save.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{cancel, save})
	enterConfirms(ed.pages, confirm)
	d.Resize(fyne.NewSize(820, 640))
	ed.mute = u.muteMenuShortcuts
	d.SetOnClosed(func() {
		ed.menuKeys(true)
		u.focusCall()
	})
	showDialog(d, u.Window)
	ed.open(open)
}

// build makes every page, then wires the widgets.
func (ed *settingsEditor) build() {
	ed.pages = container.NewAppTabs()
	for _, p := range app.SettingsLayout() {
		ed.pages.Append(container.NewTabItem(p.Title, ed.page(p)))
	}
	ed.pages.SetTabLocation(container.TabLocationLeading)
	ed.wire()
}

// open shows the page named, scrolled to the section named.
func (ed *settingsEditor) open(name string) {
	page, section, ok := app.SettingsPageFor(name)
	if !ok {
		return
	}
	for _, t := range ed.pages.Items {
		if t.Text == page {
			ed.pages.Select(t)
		}
	}
	if head := ed.heads[section]; head != nil && section != "" {
		s := ed.scrolls[page]
		s.ScrollToOffset(fyne.NewPos(0, head.Position().Y))
	}
}

// save copies the widgets back into the settings.
func (ed *settingsEditor) save() error {
	for _, apply := range ed.apply {
		if err := apply(); err != nil {
			return err
		}
	}
	return nil
}

// page lays out one page: its sections one below the other, the advanced
// ones folded.
func (ed *settingsEditor) page(p app.SettingsPage) fyne.CanvasObject {
	box := container.NewVBox()
	for i, s := range p.Sections {
		form := container.New(layout.NewFormLayout())
		var keys fyne.CanvasObject
		for _, f := range s.Fields {
			if f.Kind == app.SettingKeys {
				keys = ed.keysEditor(f)
				continue
			}
			ed.add(form, f)
		}
		body := container.NewVBox()
		if s.Hint != "" {
			body.Add(hintText(s.Hint))
		}
		body.Add(form)
		if keys != nil {
			body.Add(keys)
		}
		var sec fyne.CanvasObject
		if s.Advanced {
			sec = ed.fold(p.Title, s.Title, body)
		} else {
			head := widget.NewRichText(&widget.TextSegment{Text: s.Title,
				Style: widget.RichTextStyle{SizeName: theme.SizeNameSubHeadingText, TextStyle: fyne.TextStyle{Bold: true}}})
			if i > 0 {
				sec = container.NewVBox(widget.NewSeparator(), head, body)
			} else {
				sec = container.NewVBox(head, body)
			}
		}
		ed.heads[s.Title] = sec
		if len(s.HideWhen) > 0 {
			ed.hideWhen(s.HideWhen, sec)
		}
		box.Add(sec)
	}
	scroll := container.NewVScroll(box)
	ed.scrolls[p.Title] = scroll
	return scroll
}

// fold is an advanced section: a button that shows and hides body.
func (ed *settingsEditor) fold(page, title string, body fyne.CanvasObject) fyne.CanvasObject {
	body.Hide()
	var toggle *widget.Button
	toggle = widget.NewButtonWithIcon(title, theme.MenuExpandIcon(), func() {
		if body.Visible() {
			body.Hide()
			toggle.SetIcon(theme.MenuExpandIcon())
		} else {
			body.Show()
			toggle.SetIcon(theme.MenuDropDownIcon())
		}
		if s := ed.scrolls[page]; s != nil {
			s.Content.Refresh()
			s.Refresh()
		}
	})
	toggle.Alignment = widget.ButtonAlignLeading
	toggle.Importance = widget.LowImportance
	ed.folds[title] = toggle
	return container.NewVBox(toggle, body)
}

// hintText is the small text under a setting or a section title.
func hintText(text string) *widget.RichText {
	t := widget.NewRichText(&widget.TextSegment{Text: text,
		Style: widget.RichTextStyle{SizeName: theme.SizeNameCaptionText, ColorName: theme.ColorNamePlaceHolder}})
	t.Wrapping = fyne.TextWrapWord
	return t
}

// formLabel is a form label as widget.Form draws it: bold, right-aligned.
func formLabel(text string) *widget.RichText {
	l := widget.NewRichTextWithText(text)
	seg := l.Segments[0].(*widget.TextSegment)
	seg.Style.Alignment = fyne.TextAlignTrailing
	seg.Style.TextStyle.Bold = true
	return l
}

// add appends one setting's label and input to form. A check box carries
// its own label, so its row's label is empty.
func (ed *settingsEditor) add(form *fyne.Container, f app.Setting) {
	v, ok := app.SettingField(ed.cfg, f.Path)
	if !ok {
		return
	}
	label := f.Label
	input := ed.input(v, f)
	if f.Kind == app.SettingCheck {
		label = ""
	}
	if f.Hint != "" {
		input = container.NewVBox(input, hintText(f.Hint))
	}
	l := formLabel(label)
	form.Add(l)
	form.Add(input)
	ed.rows[f.Path] = []fyne.CanvasObject{l, input}
	if len(f.HideWhen) > 0 {
		ed.hideWhen(f.HideWhen, l, input)
	}
}

// input makes the widget that edits v.
func (ed *settingsEditor) input(v reflect.Value, f app.Setting) fyne.CanvasObject {
	switch f.Kind {
	case app.SettingCheck:
		c := newEscCheck(f.Label, nil)
		c.SetChecked(v.Bool())
		ed.checks[f.Path] = c
		ed.value[f.Path] = func() string { return strconv.FormatBool(c.Checked) }
		ed.apply = append(ed.apply, func() error { v.SetBool(c.Checked); return nil })
		return c
	case app.SettingNumber:
		return ed.numberInput(v, f)
	case app.SettingCIVAddr:
		e := newTextEntry()
		e.SetPlaceHolder(f.Placeholder)
		e.SetText(app.FormatCIVAddr(int(v.Int())))
		ed.entries[f.Path] = e
		ed.apply = append(ed.apply, func() error {
			n, err := app.ParseCIVAddr(e.Text)
			if err != nil {
				return fmt.Errorf("%s: %w", f.Label, err)
			}
			v.SetInt(int64(n))
			return nil
		})
		return e
	case app.SettingChoose:
		return ed.chooseInput(v, f)
	case app.SettingModel: // a long list: searchable
		models := ed.models
		if !slices.Contains(models, v.String()) { // a model this version does not know: kept
			models = append(slices.Clone(models), v.String())
		}
		s := newSearchSelect(models, nil)
		s.PlaceHolder = "None"
		s.SetSelected(v.String())
		ed.selects[f.Path] = &s.Select
		ed.value[f.Path] = func() string { return s.Selected }
		ed.apply = append(ed.apply, func() error { v.SetString(s.Selected); return nil })
		return s
	case app.SettingCombo, app.SettingPort, app.SettingAudioIn:
		var options []string
		switch f.Kind {
		case app.SettingPort:
			options = ed.ports
		case app.SettingAudioIn:
			options = ed.audio
		}
		for _, c := range f.Choices {
			options = append(options, c.Value)
		}
		se := widget.NewSelectEntry(options)
		se.SetPlaceHolder(f.Placeholder)
		se.SetText(v.String())
		ed.apply = append(ed.apply, func() error { v.SetString(strings.TrimSpace(se.Text)); return nil })
		return se
	}
	e := newTextEntry()
	if f.Kind == app.SettingPassword {
		e = newPasswordEntry()
	}
	e.SetPlaceHolder(f.Placeholder)
	e.SetText(v.String())
	ed.apply = append(ed.apply, func() error { v.SetString(strings.TrimSpace(e.Text)); return nil })
	if f.Kind != app.SettingFolder {
		return e
	}
	choose := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		d := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
			if err == nil && dir != nil {
				e.SetText(dir.Path())
			}
		}, ed.w)
		if l := listerFor(e.Text); l != nil {
			d.SetLocation(l)
		}
		d.Resize(fyne.NewSize(800, 520))
		showDialog(d, ed.w)
	})
	return container.NewBorder(nil, nil, nil, choose, e)
}

// numberInput is a text entry for a whole or decimal number.
func (ed *settingsEditor) numberInput(v reflect.Value, f app.Setting) fyne.CanvasObject {
	e := newTextEntry()
	e.SetPlaceHolder(f.Placeholder)
	e.SetText(app.SettingValue(v))
	ed.apply = append(ed.apply, func() error {
		text := strings.TrimSpace(e.Text)
		if v.Kind() == reflect.Float64 {
			n, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return fmt.Errorf("%s: %q is not a number", f.Label, e.Text)
			}
			v.SetFloat(n)
			return nil
		}
		n, err := strconv.Atoi(text)
		if err != nil {
			return fmt.Errorf("%s: %q is not a whole number", f.Label, e.Text)
		}
		v.SetInt(int64(n))
		return nil
	})
	return e
}

// chooseInput is a select of the setting's choices. An empty value shows
// as the first choice; another value not among them (typed into
// settings.json) is kept as an extra choice.
func (ed *settingsEditor) chooseInput(v reflect.Value, f app.Setting) fyne.CanvasObject {
	choices := f.Choices
	cur := app.SettingValue(v)
	i := slices.IndexFunc(choices, func(c app.SettingChoice) bool { return c.Value == cur })
	switch {
	case i < 0 && cur == "":
		i = 0
	case i < 0:
		choices = append([]app.SettingChoice{{Value: cur, Text: cur}}, choices...)
		i = 0
	}
	texts := make([]string, len(choices))
	for j, c := range choices {
		texts[j] = c.Text
	}
	s := newEscSelect(texts, nil)
	s.SetSelected(texts[i])
	selected := func() string {
		if j := slices.Index(texts, s.Selected); j >= 0 {
			return choices[j].Value
		}
		return cur
	}
	ed.selects[f.Path] = &s.Select
	ed.value[f.Path] = selected
	ed.apply = append(ed.apply, func() error {
		if v.Kind() == reflect.String {
			v.SetString(selected())
			return nil
		}
		n, err := strconv.Atoi(selected())
		if err != nil {
			return fmt.Errorf("%s: %q is not a whole number", f.Label, selected())
		}
		v.SetInt(int64(n))
		return nil
	})
	if f.Path == "recorder.bitrate_kbps" {
		return ed.bitrateInput(f.Path, s)
	}
	return s
}

// bitrateInput is the recorder's bitrate choice with the disk space an
// hour takes at it, updated as the choice changes.
func (ed *settingsEditor) bitrateInput(path string, sel *escSelect) fyne.CanvasObject {
	est := widget.NewLabel("")
	est.Importance = widget.LowImportance
	update := func() {
		n, _ := strconv.Atoi(ed.value[path]())
		est.SetText(diskPerHour(n))
	}
	update()
	ed.listen[path] = append(ed.listen[path], update)
	return container.NewBorder(nil, nil, nil, est, sel)
}

// hideWhen hides objs while any of the conditions holds, now and as the
// settings they name change. Hidden settings keep their values.
func (ed *settingsEditor) hideWhen(conds []app.SettingCond, objs ...fyne.CanvasObject) {
	update := func() {
		hide := false
		for _, c := range conds {
			if get := ed.value[c.Path]; get != nil && slices.Contains(c.Values, get()) {
				hide = true
			}
		}
		for _, o := range objs {
			if hide {
				o.Hide()
			} else {
				o.Show()
			}
		}
	}
	for _, c := range conds {
		ed.listen[c.Path] = append(ed.listen[c.Path], update)
	}
}

// wire calls the listeners of a setting when its widget changes, and
// once now. Called once all widgets exist: SetSelected fires OnChanged.
func (ed *settingsEditor) wire() {
	changed := func(path string) {
		for _, fn := range ed.listen[path] {
			fn()
		}
		for _, s := range ed.scrolls {
			s.Content.Refresh()
			s.Refresh()
		}
	}
	for path, s := range ed.selects {
		s.OnChanged = func(string) { changed(path) }
	}
	for path, c := range ed.checks {
		c.OnChanged = func(bool) { changed(path) }
	}
	for path := range ed.listen {
		changed(path)
	}
}
