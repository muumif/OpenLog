package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// formDialog shows form items in a scrolling confirm dialog; Enter in one
// of its text fields confirms it.
func formDialog(w fyne.Window, title, confirm string, items []*widget.FormItem, size fyne.Size, ok func()) {
	form := widget.NewForm(items...)
	d := dialog.NewCustomConfirm(title, confirm, "Cancel", container.NewVScroll(form), func(yes bool) {
		if yes {
			ok()
		}
	}, w)
	enterConfirms(form, d.Confirm)
	d.Resize(size)
	showDialog(d, w)
}

// enterConfirms makes Enter in the one-line text fields of a dialog's
// content do what its confirm button does (Save, Send, Connect…), as Esc
// does its Cancel. A field with an Enter action of its own keeps it.
func enterConfirms(content fyne.CanvasObject, confirm func()) {
	submit := func(string) { confirm() }
	set := func(e *widget.Entry) {
		if !e.MultiLine && e.OnSubmitted == nil {
			e.OnSubmitted = submit
		}
	}
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch o := o.(type) {
		case *fieldEntry:
			set(&o.Entry)
		case *widget.SelectEntry:
			set(&o.Entry)
		case *widget.Form:
			for _, it := range o.Items {
				walk(it.Widget)
			}
		case *container.Scroll:
			walk(o.Content)
		case *container.AppTabs:
			for _, it := range o.Items {
				walk(it.Content)
			}
		case *fyne.Container:
			for _, c := range o.Objects {
				walk(c)
			}
		}
	}
	walk(content)
}

// listerFor returns a dialog start location for dir, or nil if it does
// not exist.
func listerFor(dir string) fyne.ListableURI {
	l, err := storage.ListerForURI(storage.NewFileURI(dir))
	if err != nil {
		return nil
	}
	return l
}

// showFileDialog shows a file or folder dialog at the size every file
// dialog uses, starting in dir when it exists and listing only files with
// one of exts (all files for none).
func showFileDialog(d *dialog.FileDialog, w fyne.Window, dir string, exts []string) {
	if len(exts) > 0 {
		d.SetFilter(storage.NewExtensionFileFilter(exts))
	}
	if l := listerFor(dir); l != nil {
		d.SetLocation(l)
	}
	d.Resize(fyne.NewSize(900, 600))
	showDialog(d, w)
}

// openLogDialog asks for a log, an .opl or a .dxn/.dxl (opened as an
// .opl copy), and opens it.
func (u *UI) openLogDialog() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			u.showError(err)
			return
		}
		if r == nil {
			return
		}
		path := r.URI().Path()
		r.Close()
		u.openLog(path)
	}, u.Window)
	showFileDialog(d, u.Window, u.Manager.LogDir(), append([]string{app.LogExt}, app.ForeignExts...))
}

// stationDialog edits the log's own station (Settings → Contest and
// station…), in the sections of app.StationLayout.
func (v *logView) stationDialog() {
	st := v.ses.Station()
	content, apply := stationForm(&st)
	d := dialog.NewCustomConfirm("Contest and station", "Save", "Cancel", content, func(ok bool) {
		if !ok {
			return
		}
		apply()
		st.Call = strings.ToUpper(st.Call)
		if err := v.ses.SetStation(st); err != nil {
			v.u.showError(err)
			return
		}
		v.u.showLog() // exchange fields and header follow the new configuration
	}, v.u.Window)
	enterConfirms(content, d.Confirm)
	d.Resize(fyne.NewSize(600, 660))
	d.SetOnClosed(v.u.focusCall)
	showDialog(d, v.u.Window)
}

// stationForm lays out the station's fields by app.StationLayout; apply
// copies the entries back into st.
func stationForm(st *scoring.Station) (content fyne.CanvasObject, apply func()) {
	rv := reflect.ValueOf(st).Elem()
	var applies []func()
	box := container.NewVBox()
	for i, sec := range app.StationLayout {
		if i > 0 {
			box.Add(widget.NewSeparator())
		}
		box.Add(widget.NewRichText(&widget.TextSegment{Text: sec.Title,
			Style: widget.RichTextStyle{SizeName: theme.SizeNameSubHeadingText, TextStyle: fyne.TextStyle{Bold: true}}}))
		form := container.New(layout.NewFormLayout())
		for _, f := range sec.Fields {
			fv, ok := app.SettingField(rv, f.Name)
			if !ok {
				continue
			}
			e := newTextEntry()
			e.SetText(fv.String())
			var input fyne.CanvasObject = e
			if f.Hint != "" {
				input = container.NewVBox(e, hintText(f.Hint))
			}
			form.Add(formLabel(f.Label))
			form.Add(input)
			applies = append(applies, func() { fv.SetString(strings.TrimSpace(e.Text)) })
		}
		box.Add(form)
	}
	return container.NewVScroll(box), func() {
		for _, a := range applies {
			a()
		}
	}
}

// messagesDialog edits the function key messages side by side: one row
// per key, the CQ (run) message on the left and the S&P one on the right.
func (v *logView) messagesDialog() {
	rows, entries := messageRows(v.ses.Messages())
	hint := widget.NewLabel("Placeholders: {call} {rst} {serial} {exchange} {mycall} {log} {f1}… — HELP lists them all")
	hint.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm("Function key messages", "Save", "Cancel", container.NewBorder(hint, nil, nil, nil, container.NewVScroll(rows)), func(save bool) {
		if !save {
			return
		}
		out := map[string]string{}
		for k, e := range entries {
			out[k] = e.Text
		}
		if err := v.ses.Store.SetMessages(out); err != nil {
			v.u.showError(err)
		}
	}, v.u.Window)
	enterConfirms(rows, d.Confirm)
	d.Resize(fyne.NewSize(960, 560))
	showDialog(d, v.u.Window)
}

// messageRows lays out the message entries: a header row, then per key
// its name, the CQ entry and the S&P entry. entries is by message key.
func messageRows(msgs map[string]string) (rows *fyne.Container, entries map[string]*fieldEntry) {
	entries = map[string]*fieldEntry{}
	entry := func(k string) *fieldEntry {
		e := newTextEntry()
		e.SetText(msgs[k])
		entries[k] = e
		return e
	}
	keyWidth := widget.NewLabel("Ins").MinSize().Width + theme.Padding()
	row := func(key fyne.CanvasObject, run, sp fyne.CanvasObject) fyne.CanvasObject {
		h := max(key.MinSize().Height, run.MinSize().Height)
		return container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(keyWidth, h), key), nil,
			container.NewGridWithColumns(2, run, sp))
	}
	header := func(text string) *widget.Label {
		return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	rows = container.NewVBox(row(widget.NewLabel(""), header("Running (CQ)"), header("S&P")))
	for _, mk := range app.MessageKeys {
		key := widget.NewLabelWithStyle(mk.Name, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true, Bold: true})
		rows.Add(row(key, entry(mk.RunID()), entry(mk.SPID())))
	}
	return rows, entries
}

// messageLabel turns CWMessage1 / SP_CWMessagePLUS into "F1 · Running" /
// "+ · S&P".
func messageLabel(key string) string {
	mode := "Running"
	if strings.HasPrefix(key, "SP_") {
		mode, key = "S&P", strings.TrimPrefix(key, "SP_")
	}
	k := strings.TrimPrefix(key, "CWMessage")
	switch k {
	case "PLUS":
		k = "+"
	case "INS":
		k = "Ins"
	default:
		k = "F" + k
	}
	return k + " · " + mode
}

// operatorDialog changes the current operator (OP).
func (v *logView) operatorDialog() {
	e := newTextEntry()
	e.SetText(v.ses.Operator())
	formDialog(v.u.Window, "Operator", "OK", []*widget.FormItem{widget.NewFormItem("Callsign", e)}, fyne.NewSize(360, 160), func() {
		v.ses.SetOperator(e.Text)
		v.updateOperator()
	})
}

func (v *logView) rescore() {
	if err := v.ses.Rescore(); err != nil {
		v.u.showError(err)
	}
}

// editQSO is the QSO edit window.
func (v *logView) editQSO(q *qso.QSO) {
	edit, base := *q, *q
	text := func(s string) *fieldEntry { e := newTextEntry(); e.SetText(s); return e }
	call, tm := text(q.Call), text(q.Time.UTC().Format("2006-01-02 15:04:05"))
	freq, mode := text(strconv.FormatFloat(q.FreqKHz, 'f', -1, 64)), text(q.Mode)
	rst, rstRcvd, nr, op := text(q.RST), text(q.RSTRcvd), text(strconv.Itoa(q.Nr)), text(q.Operator)
	note := text(q.Note)
	xqso := newEscCheck("not counted (X-QSO)", nil)
	xqso.SetChecked(q.XQSO)
	items := []*widget.FormItem{
		widget.NewFormItem("Call", call), widget.NewFormItem("Time (UTC)", tm),
		widget.NewFormItem("Freq kHz", freq), widget.NewFormItem("Mode", mode),
		widget.NewFormItem("RST sent", rst), widget.NewFormItem("RST rcvd", rstRcvd), widget.NewFormItem("Nr sent", nr),
	}
	exchEntries := map[string]*fieldEntry{}
	for _, name := range exchangeFields {
		label := name
		if f := v.ses.Rules.Fields[name]; f != nil && f.Visible {
			label = f.Label
		} else if edit.Exchange(name) == "" {
			continue
		}
		exchEntries[name] = text(edit.Exchange(name))
		items = append(items, widget.NewFormItem(label, exchEntries[name]))
	}
	items = append(items, widget.NewFormItem("Operator", op), widget.NewFormItem("Note", note), widget.NewFormItem("", xqso))

	var d *dialog.CustomDialog
	save := widget.NewButton("Save", func() {
		t, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(tm.Text))
		if err != nil {
			v.u.showError(fmt.Errorf("time must be YYYY-MM-DD HH:MM:SS"))
			return
		}
		edit.Call, edit.Time, edit.Mode = strings.ToUpper(strings.TrimSpace(call.Text)), t, strings.ToUpper(strings.TrimSpace(mode.Text))
		edit.FreqKHz, _ = strconv.ParseFloat(strings.TrimSpace(freq.Text), 64)
		edit.Nr, _ = strconv.Atoi(strings.TrimSpace(nr.Text))
		edit.RST, edit.RSTRcvd = strings.TrimSpace(rst.Text), strings.TrimSpace(rstRcvd.Text)
		edit.Operator, edit.XQSO = strings.ToUpper(strings.TrimSpace(op.Text)), xqso.Checked
		edit.Note = strings.TrimSpace(note.Text)
		for name, e := range exchEntries {
			*edit.ExchangeRef(name) = v.ses.CleanExchange(name, e.Text)
		}
		if err := v.ses.UpdateFrom(&base, &edit); err != nil {
			var c *app.EditConflict
			if errors.As(err, &c) {
				edit, base = c.Now, c.Now // Save again replaces it
			}
			v.u.showError(err)
			return
		}
		d.Hide()
		v.entry.focusCall()
	})
	save.Importance = widget.HighImportance
	form := widget.NewForm(items...)
	enterConfirms(form, save.OnTapped)
	del := widget.NewButton("Delete", func() {
		showDialog(dialog.NewConfirm("Delete QSO", fmt.Sprintf("Delete QSO %d with %s?", q.ID, q.Call), func(yes bool) {
			if !yes {
				return
			}
			if err := v.ses.Delete(q.ID); err != nil {
				v.u.showError(err)
				return
			}
			d.Hide()
		}, v.u.Window), v.u.Window)
	})
	del.Importance = widget.DangerImportance
	cancel := widget.NewButton("Cancel", func() { d.Hide(); v.entry.focusCall() })
	d = dialog.NewCustomWithoutButtons(fmt.Sprintf("QSO %d", q.ID), form, v.u.Window)
	d.SetButtons([]fyne.CanvasObject{del, cancel, save})
	d.Resize(fyne.NewSize(480, 0))
	d.SetOnClosed(v.entry.focusCall) // Esc
	showDialog(d, v.u.Window)
}

// exportDialog writes the log in a format to a file the operator picks.
func (v *logView) exportDialog(format string) {
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			v.u.showError(err)
			return
		}
		if w == nil {
			return
		}
		err = v.ses.Export(w, format)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			v.u.showError(err)
			return
		}
		v.entry.setStatus("exported " + w.URI().Path())
	}, v.u.Window)
	d.SetFileName(export.FileName(v.ses.Def.ID, format))
	showFileDialog(d, v.u.Window, filepath.Dir(v.ses.Store.Path()), nil)
}

// importDialog merges QSOs from a Cabrillo or ADIF file (Log → Import);
// with no format the file extension decides.
func (v *logView) importDialog(format string) {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			v.u.showError(err)
			return
		}
		if r == nil {
			return
		}
		defer r.Close()
		f := format
		if f == "" {
			f = export.ImportFormatFor(r.URI().Name())
		}
		n, problems, err := v.ses.Import(r, f)
		if err != nil {
			v.u.showError(err)
			return
		}
		msg := fmt.Sprintf("Imported %d QSOs.", n)
		if len(problems) > 0 {
			msg += fmt.Sprintf("\n\n%d problems:\n%s", len(problems), strings.Join(first(problems, 15), "\n"))
		}
		showDialog(dialog.NewInformation("Import", msg, v.u.Window), v.u.Window)
	}, v.u.Window)
	home, _ := os.UserHomeDir()
	showFileDialog(d, v.u.Window, home, export.ImportExts(format))
}

func first(list []string, n int) []string {
	if len(list) > n {
		return append(list[:n:n], "…")
	}
	return list
}
