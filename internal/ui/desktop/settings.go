package desktop

import (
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

	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/transport"
)

// settingsOptions are the choices for enumerated settings, by JSON path
// (array indexes left out).
var settingsOptions = map[string][]string{
	"keyer.type":     {"none", "winkeyer", "serial", "cat"},
	"keyer.paddle":   {"Iambic A", "Iambic B", "Ultimatic", "Bug"},
	"so2r.type":      {"none", "otrsp"},
	"rotator.type":   {"none", "pstrotator", "gs232"},
	"lookup.service": {"none", "qrz", "hamqth"},
	"radios.parity":  {"none", "even", "odd"},
	"radios.rts":     {"default", "on", "off"},
	"radios.dtr":     {"default", "on", "off"},
}

// settingsIntOptions are the choices for enumerated whole-number settings;
// 0 shows as "default".
var settingsIntOptions = map[string][]int{
	"radios.baud":           {0, 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200},
	"radios.data_bits":      {0, 7, 8},
	"radios.stop_bits":      {0, 1, 2},
	"recorder.bitrate_kbps": audio.Bitrates,
}

// intOption is the text an integer choice shows.
func intOption(n int) string {
	if n == 0 {
		return "default"
	}
	return strconv.Itoa(n)
}

// settingsHiddenFor hides settings that do not apply to a choice: by the
// choice's JSON path and value, the paths of the settings hidden. A CAT
// keyer sends through radio 1, so it has no port, PTT or paddle of its own.
var settingsHiddenFor = map[string]map[string][]string{
	"keyer.type": {"cat": {"keyer.port", "keyer.key_rts", "keyer.ptt", "keyer.paddle", "keyer.swap", "keyer.ptt_lead_ms", "keyer.ptt_tail_ms"}},
}

// Settings the log chooser maintains, and folders that get a chooser.
var (
	settingsHidden  = map[string]bool{"last_log": true, "recent_logs": true, "last_call": true}
	settingsFolders = map[string]bool{"data_dir": true, "log_dir": true, "auto_backup.dir": true, "dvk.dir": true, "recorder.dir": true}
)

// settingsLabels override the labels derived from JSON names.
var settingsLabels = map[string]string{
	"esm": "Enter sends message", "dvk": "Voice keyer", "so2r": "SO2R", "ui": "Browser UI",
	"url": "URL", "addr": "Address", "civ_addr": "CI-V address", "wpm": "WPM", "ptt": "PTT",
	"key_rts": "Key on RTS", "baud": "Baud rate", "rts": "RTS", "dtr": "DTR", "poll_ms": "Poll interval (ms)", "ptt_lead_ms": "PTT lead (ms)",
	"ptt_tail_ms": "PTT tail (ms)", "interval_min": "Interval (min)", "spot_age_min": "Spot age (min)",
	"transverter_offset_khz": "Transverter offset (kHz)", "livescore": "Live score",
	"qso": "QSO number", "freq": "Frequency", "period": "Period", "az": "Beam heading (Az.)", "lines": "Log lines", "data_dir": "Data folder", "log_dir": "Log folder",
	"check_updates": "Check for updates at start", "update_reference_data": "Keep country files and call database up to date", "contest_calendar": "Contest calendar on the start screen", "station_id": "Station ID", "last_server": "Last server",
	"radio_device": "Radio audio", "mic_device": "Microphone", "bitrate_kbps": "Bitrate (kbps)",
	"file_minutes": "New file every (min)", "auto_start": "Start recording when the log opens",
}

func settingsLabel(name string) string {
	if l, ok := settingsLabels[name]; ok {
		return l
	}
	name = strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(name[:1]) + name[1:]
}

// settingsEditor builds form rows for config.Settings by reflection, so
// every setting is editable without a hand-written form per option.
type settingsEditor struct {
	w       fyne.Window
	models  []string
	ports   []string
	audio   []string                       // capture devices for the recorder
	apply   []func() error                 // copy the widgets back into the settings
	rows    map[string][]fyne.CanvasObject // label and input of each setting, by JSON path
	selects map[string]*escSelect          // enumerated settings, by JSON path
	scrolls []*container.Scroll            // the tabs, refreshed when rows hide or show
}

// showSettings is the settings window: one tab per group,
// opened on the tab named (the Settings menu items), or General.
// Saving restarts the radios, keyer and services of the open log.
func (u *UI) showSettings(open string) {
	cfg := u.Manager.Settings()
	ed := &settingsEditor{w: u.Window, models: []string{""}, rows: map[string][]fyne.CanvasObject{}, selects: map[string]*escSelect{}}
	for _, m := range radio.Models() {
		ed.models = append(ed.models, m.Name)
	}
	if ports, err := transport.ListSerial(); err == nil {
		for _, p := range ports {
			ed.ports = append(ed.ports, "serial:"+p)
		}
	}
	ed.audio, _ = audio.ListInputs("") // none listed: the names are typed

	general := newSettingsForm()
	tabs := container.NewAppTabs(container.NewTabItem("General", ed.scroll(general)))
	rv := reflect.ValueOf(&cfg).Elem()
	for i := 0; i < rv.NumField(); i++ {
		name := jsonName(rv.Type().Field(i))
		if settingsHidden[name] {
			continue
		}
		f := rv.Field(i)
		switch f.Kind() {
		case reflect.Struct:
			tabs.Append(container.NewTabItem(settingsLabel(name), ed.scroll(ed.form(f, name))))
		case reflect.Array:
			for j := 0; j < f.Len(); j++ {
				tab := fmt.Sprintf("%s %d", strings.TrimSuffix(settingsLabel(name), "s"), j+1)
				tabs.Append(container.NewTabItem(tab, ed.scroll(ed.form(f.Index(j), name))))
			}
		default:
			ed.add(general, f, name, name)
		}
	}
	ed.wireHiding()
	tabs.SetTabLocation(container.TabLocationLeading)
	for _, t := range tabs.Items {
		if t.Text == open {
			tabs.Select(t)
		}
	}

	d := dialog.NewCustomConfirm("Settings", "Save", "Cancel", tabs, func(ok bool) {
		if !ok {
			return
		}
		for _, apply := range ed.apply {
			if err := apply(); err != nil {
				u.showError(err)
				return
			}
		}
		if err := u.Manager.SetSettings(cfg); err != nil {
			u.showError(err)
			return
		}
		if u.view != nil {
			u.showLog() // the station was restarted with the new settings
		} else {
			u.showChooser() // the data folder may have changed
		}
	}, u.Window)
	d.Resize(fyne.NewSize(780, 660))
	d.SetOnClosed(u.focusCall)
	showDialog(d, u.Window)
}

func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		return strings.ToLower(f.Name)
	}
	return name
}

// newSettingsForm is a two-column form like widget.Form, but each row is
// a label and an input of our own, so a row can be hidden (the form
// layout skips rows whose label and input are both hidden).
func newSettingsForm() *fyne.Container { return container.New(layout.NewFormLayout()) }

// formLabel is a form label as widget.Form draws it: bold, right-aligned.
func formLabel(text string) *widget.RichText {
	l := widget.NewRichTextWithText(text)
	seg := l.Segments[0].(*widget.TextSegment)
	seg.Style.Alignment = fyne.TextAlignTrailing
	seg.Style.TextStyle.Bold = true
	return l
}

// row appends a setting's label and input to form.
func (ed *settingsEditor) row(form *fyne.Container, path, label string, input fyne.CanvasObject) {
	l := formLabel(label)
	form.Add(l)
	form.Add(input)
	ed.rows[path] = append(ed.rows[path], l, input)
}

// scroll wraps a tab's form.
func (ed *settingsEditor) scroll(form *fyne.Container) *container.Scroll {
	s := container.NewVScroll(form)
	ed.scrolls = append(ed.scrolls, s)
	return s
}

// wireHiding hides the settings that do not apply to the current choices
// (settingsHiddenFor) and again whenever a choice changes. Called once all
// widgets exist: SetSelected fires OnChanged.
func (ed *settingsEditor) wireHiding() {
	for path, byValue := range settingsHiddenFor {
		sel := ed.selects[path]
		if sel == nil {
			continue
		}
		update := func(value string) {
			hide := map[string]bool{}
			for _, p := range byValue[value] {
				hide[p] = true
			}
			for _, paths := range byValue {
				for _, p := range paths {
					for _, o := range ed.rows[p] {
						if hide[p] {
							o.Hide()
						} else {
							o.Show()
						}
					}
				}
			}
			for _, s := range ed.scrolls {
				s.Content.Refresh()
				s.Refresh()
			}
		}
		sel.OnChanged = update
		update(sel.Selected)
	}
}

// form lays out the fields of one settings group.
func (ed *settingsEditor) form(v reflect.Value, group string) *fyne.Container {
	form := newSettingsForm()
	for i := 0; i < v.NumField(); i++ {
		name := jsonName(v.Type().Field(i))
		ed.add(form, v.Field(i), group+"."+name, name)
	}
	return form
}

// add appends one editable setting; path is its JSON path.
func (ed *settingsEditor) add(form *fyne.Container, v reflect.Value, path, name string) {
	label := settingsLabel(name)
	switch v.Kind() {
	case reflect.Bool:
		c := newEscCheck("", nil)
		c.SetChecked(v.Bool())
		ed.apply = append(ed.apply, func() error { v.SetBool(c.Checked); return nil })
		ed.row(form, path, label, c)
	case reflect.Int:
		if options := settingsIntOptions[path]; options != nil {
			sel := ed.intSelect(v, options)
			if path == "recorder.bitrate_kbps" {
				ed.row(form, path, label, bitrateInput(sel))
				return
			}
			ed.row(form, path, label, sel)
			return
		}
		e := newTextEntry()
		e.SetText(strconv.FormatInt(v.Int(), 10))
		ed.apply = append(ed.apply, func() error {
			n, err := strconv.Atoi(strings.TrimSpace(e.Text))
			if err != nil {
				return fmt.Errorf("%s: %q is not a whole number", label, e.Text)
			}
			v.SetInt(int64(n))
			return nil
		})
		ed.row(form, path, label, e)
	case reflect.Float64:
		e := newTextEntry()
		e.SetText(strconv.FormatFloat(v.Float(), 'f', -1, 64))
		ed.apply = append(ed.apply, func() error {
			n, err := strconv.ParseFloat(strings.TrimSpace(e.Text), 64)
			if err != nil {
				return fmt.Errorf("%s: %q is not a number", label, e.Text)
			}
			v.SetFloat(n)
			return nil
		})
		ed.row(form, path, label, e)
	case reflect.String:
		ed.row(form, path, label, ed.stringInput(v, path, name))
	}
}

// intSelect is a select of whole-number choices; a value not among them
// (typed into settings.json) is kept as an extra choice.
func (ed *settingsEditor) intSelect(v reflect.Value, options []int) *escSelect {
	cur := int(v.Int())
	if !slices.Contains(options, cur) {
		options = append([]int{cur}, options...)
	}
	texts := make([]string, len(options))
	for i, n := range options {
		texts[i] = intOption(n)
	}
	s := newEscSelect(texts, nil)
	s.SetSelected(intOption(cur))
	ed.apply = append(ed.apply, func() error {
		if i := slices.Index(texts, s.Selected); i >= 0 {
			v.SetInt(int64(options[i]))
		}
		return nil
	})
	return s
}

// stringInput picks a select for enumerations and radio models, a combo
// box of detected serial ports for ports, and a folder chooser for folders.
func (ed *settingsEditor) stringInput(v reflect.Value, path, name string) fyne.CanvasObject {
	if path == "radios.model" { // a long list: searchable
		s := newSearchSelect(ed.models, nil)
		s.SetSelected(v.String())
		ed.apply = append(ed.apply, func() error { v.SetString(s.Selected); return nil })
		return s
	}
	options := settingsOptions[path]
	if options != nil {
		s := newEscSelect(options, nil)
		s.SetSelected(v.String())
		ed.apply = append(ed.apply, func() error { v.SetString(s.Selected); return nil })
		ed.selects[path] = s
		return s
	}
	if path == "recorder.radio_device" || path == "recorder.mic_device" {
		se := widget.NewSelectEntry(ed.audio)
		se.SetPlaceHolder("none")
		se.SetText(v.String())
		ed.apply = append(ed.apply, func() error { v.SetString(strings.TrimSpace(se.Text)); return nil })
		return se
	}
	if name == "port" {
		se := widget.NewSelectEntry(ed.ports)
		se.SetPlaceHolder("serial:/dev/cu.usbserial:38400 or tcp:host:port")
		se.SetText(v.String())
		ed.apply = append(ed.apply, func() error { v.SetString(strings.TrimSpace(se.Text)); return nil })
		return se
	}
	e := newTextEntry()
	if name == "password" {
		e = newPasswordEntry()
	}
	e.SetText(v.String())
	ed.apply = append(ed.apply, func() error { v.SetString(strings.TrimSpace(e.Text)); return nil })
	if !settingsFolders[path] {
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

// bitrateInput is the recorder's bitrate choice with the disk space an
// hour takes at it, updated as the choice changes.
func bitrateInput(sel *escSelect) fyne.CanvasObject {
	est := widget.NewLabel("")
	est.Importance = widget.LowImportance
	update := func(text string) {
		n, _ := strconv.Atoi(text)
		est.SetText(diskPerHour(n))
	}
	update(sel.Selected)
	sel.OnChanged = update
	return container.NewBorder(nil, nil, nil, est, sel)
}
