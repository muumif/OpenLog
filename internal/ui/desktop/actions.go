package desktop

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/qso"
)

// Menu commands of the logging window that are not entry-line keys.

func (v *logView) lastQSO() *qso.QSO {
	qsos := v.ses.QSOs()
	if len(qsos) == 0 {
		v.entry.setStatus("the log is empty")
		return nil
	}
	return qsos[len(qsos)-1]
}

// editLastQSO opens the last QSO in the editor (Alt+F).
func (v *logView) editLastQSO() {
	if q := v.lastQSO(); q != nil {
		v.editQSO(q)
	}
}

// noteQSO adds, changes or removes the note on the QSO selected in the log
// (Alt+N): the one being edited in the entry line, else the last QSO.
func (v *logView) noteQSO() {
	q := v.entry.editing
	if q == nil {
		q = v.lastQSO()
	}
	if q != nil {
		v.noteDialog(q)
	}
}

// noteDialog edits the note on q; an empty note removes it.
func (v *logView) noteDialog(q *qso.QSO) {
	base := *q
	e := newTextEntry()
	e.SetText(q.Note)
	e.SetPlaceHolder("empty: no note")
	title := fmt.Sprintf("Note on QSO %d with %s", q.ID, q.Call)
	formDialog(v.u.Window, title, "Save", []*widget.FormItem{widget.NewFormItem("Note", e)}, fyne.NewSize(480, 160), func() {
		edit := base
		edit.Note = strings.TrimSpace(e.Text)
		if err := v.ses.UpdateFrom(&base, &edit); err != nil {
			v.entry.setStatus(err.Error())
			v.entry.focusCall()
			return
		}
		if l := v.entry; l.editing != nil && l.editing.ID == q.ID {
			// The in-line edit saves against what it loaded: give it the
			// note as saved, signed and timed, or Enter there would see a
			// change made meanwhile.
			if now, ok := v.ses.QSO(q.ID); ok {
				l.editing.Note, l.editing.NoteBy, l.editing.NoteTime = now.Note, now.NoteBy, now.NoteTime
			}
			l.showEditInfo()
		}
		v.entry.setStatus(fmt.Sprintf("QSO %d with %s: %s", q.ID, q.Call, map[bool]string{true: "note removed", false: "note saved"}[edit.Note == ""]))
		v.entry.focusCall()
	})
	v.u.Window.Canvas().Focus(e)
}

// toggleXQSO excludes or re-includes the last QSO (Ctrl+X).
func (v *logView) toggleXQSO() {
	if q := v.lastQSO(); q != nil {
		v.setXQSO(q, !q.XQSO)
	}
}

// gotoQSODialog opens a QSO by its number (Ctrl+G).
func (v *logView) gotoQSODialog() {
	e := newTextEntry()
	formDialog(v.u.Window, "Go to QSO number", "Go", []*widget.FormItem{widget.NewFormItem("QSO number", e)}, fyne.NewSize(320, 160), func() {
		id, _ := strconv.Atoi(strings.TrimSpace(e.Text))
		q, ok := v.ses.QSO(id)
		if !ok {
			v.u.showError(fmt.Errorf("no QSO number %q", e.Text))
			return
		}
		v.editQSO(q)
	})
	v.u.Window.Canvas().Focus(e)
}

// gotoLastQSO scrolls the log to the newest QSO (Ctrl+Q).
func (v *logView) gotoLastQSO() {
	v.log.list.ScrollToBottom()
	v.entry.focusCall()
}

func (v *logView) deleteAllDialog() {
	n := len(v.ses.QSOs())
	showDialog(dialog.NewConfirm("Delete all QSO", fmt.Sprintf("Delete all %d QSOs from this log? This cannot be undone.", n), func(yes bool) {
		if yes {
			if err := v.ses.DeleteAll(); err != nil {
				v.u.showError(err)
			}
		}
	}, v.u.Window), v.u.Window)
}

// contestBands returns the contest's bands from low to high.
func (v *logView) contestBands() []band.Band {
	var out []band.Band
	for _, name := range v.ses.Def.Bands() {
		if b, ok := band.ByName(name); ok {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LowerKHz < out[j].LowerKHz })
	return out
}

// qsyBand moves to the next lower (-1) or higher (+1) contest band,
// returning to the frequency last used there (Alt+F1 / Alt+F2).
func (v *logView) qsyBand(dir int) {
	bands := v.contestBands()
	if len(bands) == 0 {
		return
	}
	khz := v.entry.entry().FreqKHz
	cur := -1
	for i, b := range bands {
		if khz >= b.LowerKHz && khz <= b.UpperKHz {
			cur = i
		}
	}
	next := cur + dir
	if cur < 0 {
		next = 0
	}
	if next < 0 || next >= len(bands) {
		v.entry.setStatus("no other band in this contest")
		return
	}
	if cur >= 0 {
		v.bandFreq[bands[cur].Name] = khz
	}
	target, ok := v.bandFreq[bands[next].Name]
	if !ok {
		target, _ = v.ses.Data.Plan.DefaultKHz(bands[next].Name, v.entry.entry().Mode)
	}
	v.entry.qsy(target)
}

// turnAntenna points the rotator at the call in the entry line, or the
// last logged call (Ctrl+F12 short path, Alt+F12 long path).
func (v *logView) turnAntenna(longPath bool) {
	call := v.entry.entry().Call
	if call == "" {
		if q := v.lastQSO(); q != nil {
			call = q.Call
		}
	}
	if call == "" {
		return
	}
	az, _, _, ok := v.ses.Bearing(call)
	if !ok {
		v.entry.setStatus("unknown country for " + call)
		return
	}
	if longPath {
		az = math.Mod(az+180, 360)
	}
	if err := v.st.Turn(az); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.setStatus(fmt.Sprintf("turning antenna to %.0f° (%s)", az, call))
}

func (v *logView) stopAntenna() {
	if v.st.Rotator == nil {
		v.entry.setStatus("no rotator configured")
		return
	}
	if err := v.st.Rotator.Stop(); err != nil {
		v.entry.setStatus(err.Error())
	}
}

// selfSpot spots our own call on the entry frequency (Ctrl+S).
func (v *logView) selfSpot() {
	if err := v.st.Spot(v.ses.Station().Call, v.entry.entry().FreqKHz, ""); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.setStatus("self-spot sent")
}

func (v *logView) clearBandmap() {
	v.st.ClearBandMap()
	v.bandmap.refresh()
}

// gabDialog sends a message to the network chat (Alt+G).
func (v *logView) gabDialog() {
	if v.st.Net == nil {
		v.u.showError(errors.New("this log is not on a network server: join one from the log chooser"))
		return
	}
	to, text := newTextEntry(), newTextEntry()
	to.SetPlaceHolder("all stations")
	formDialog(v.u.Window, "Message to chat", "Send", []*widget.FormItem{
		widget.NewFormItem("To station", to), widget.NewFormItem("Message", text),
	}, fyne.NewSize(460, 200), func() {
		if err := v.st.Net.SendChat(to.Text, text.Text); err != nil {
			v.u.showError(err)
		}
	})
	v.u.Window.Canvas().Focus(text)
}

// speedDialog sets the CW speed (Alt+V).
func (v *logView) speedDialog() {
	k := v.st.Keyer
	if k == nil {
		v.u.showError(errors.New("no CW keyer configured (Settings → Keyer…)"))
		return
	}
	e := newTextEntry()
	e.SetText(strconv.Itoa(k.Speed()))
	formDialog(v.u.Window, "Set speed", "OK", []*widget.FormItem{widget.NewFormItem("WPM", e)}, fyne.NewSize(300, 160), func() {
		wpm, err := strconv.Atoi(strings.TrimSpace(e.Text))
		if err == nil {
			err = k.SetSpeed(wpm)
		}
		if err != nil {
			v.u.showError(err)
		}
	})
}

// resetInterfaces reopens radios, keyer and services (Ctrl+Alt+R).
func (v *logView) resetInterfaces() {
	if err := v.u.Manager.SetSettings(v.u.Manager.Settings()); err != nil {
		v.u.showError(err)
		return
	}
	v.u.showLog()
}

// contestInfo summarises the contest definition (Help → Contest details).
func (v *logView) contestInfo() {
	d := v.ses.Def
	p := v.ses.Rules.Periods
	lines := []string{
		d.Name() + "  (" + d.ID + ")",
		"",
		"Bands:   " + strings.Join(d.Bands(), ", "),
		"Modes:   " + strings.Join(d.Modes(), ", "),
		"Dupes:   " + v.ses.Rules.DoubleQSO,
	}
	if p.LengthMin > 0 {
		lines = append(lines, fmt.Sprintf("Periods: %d minutes", p.LengthMin))
	}
	if names := v.ses.Summary().MultNames; len(names) > 0 {
		lines = append(lines, "Mults:   "+strings.Join(names, ", "))
	}
	for _, k := range []string{"CONTESTRULES", "CONTESTWEB"} {
		if u := d.Get(k); u != "" {
			lines = append(lines, "", u)
		}
	}
	text := widget.NewLabelWithStyle(strings.Join(lines, "\n"), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	text.Wrapping = fyne.TextWrapWord
	d2 := dialog.NewCustom("Contest information", "Close", text, v.u.Window)
	d2.Resize(fyne.NewSize(560, 0))
	showDialog(d2, v.u.Window)
}

// addToBandmap puts the entry call on the band map at the entry frequency
// and clears the entry line (Ctrl+A).
func (v *logView) addToBandmap() {
	e := v.entry.entry()
	if e.Call == "" || e.FreqKHz == 0 {
		v.entry.setStatus("type a call and a frequency to add to the band map")
		return
	}
	if v.st.BandMap.Add(cluster.Spot{Call: e.Call, FreqKHz: e.FreqKHz, Spotter: v.ses.Station().Call,
		Time: time.Now().UTC(), Source: "LOCAL"}) == nil {
		v.entry.setStatus(fmt.Sprintf("%.1f kHz is not in an amateur band", e.FreqKHz))
		return
	}
	v.bandmap.refresh()
	v.entry.wipe()
	v.entry.setStatus(fmt.Sprintf("%s added to the band map at %.1f", e.Call, e.FreqKHz))
}

// editMessage edits one function key message of the current Run or S&P
// set (Shift+F1…F7).
func (v *logView) editMessage(key string) {
	name := "CWMessage" + key
	if !v.st.Running() {
		name = "SP_" + name
	}
	text := newTextEntry()
	text.SetText(v.ses.Messages()[name])
	formDialog(v.u.Window, messageLabel(name), "Save", []*widget.FormItem{widget.NewFormItem("Message", text)}, fyne.NewSize(520, 160), func() {
		msgs := v.ses.Messages() // the store keeps the whole set
		msgs[name] = text.Text
		if err := v.ses.Store.SetMessages(msgs); err != nil {
			v.u.showError(err)
		}
		v.entry.focusCall()
	})
	v.u.Window.Canvas().Focus(text)
}
