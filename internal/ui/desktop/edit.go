package desktop

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/qso"
)

// In-line editing of logged QSOs: Up from the entry line
// highlights the newest QSO and loads it into the entry line; Up and Down
// move through the log, Enter saves, Esc cancels, and Down past the newest
// QSO returns to a new QSO with whatever was being typed.

// entryDraft is the new QSO being typed, kept while a logged one is edited.
type entryDraft struct {
	texts      []string
	freq, mode string
}

// moveCursor moves the edit cursor delta QSOs through the log (Up = -1).
func (v *logView) moveCursor(delta int) {
	rows := v.log.rows
	if len(rows) == 0 {
		return
	}
	i := len(rows) // the entry line, below the newest QSO
	if q := v.entry.editing; q != nil {
		i = indexOfQSO(rows, q.ID)
	}
	i = max(0, i+delta)
	if i >= len(rows) {
		v.entry.endEdit()
		return
	}
	v.entry.beginEdit(rows[i])
}

func indexOfQSO(rows []*qso.QSO, id int) int {
	for i, q := range rows {
		if q.ID == id {
			return i
		}
	}
	return len(rows)
}

// beginEdit loads a logged QSO into the entry line.
func (l *entryLine) beginEdit(q *qso.QSO) {
	if l.editing == nil {
		l.draft = entryDraft{freq: l.freq.Text, mode: l.mode.Selected}
		for _, f := range l.fieldsInOrder() {
			l.draft.texts = append(l.draft.texts, f.Text)
		}
	}
	l.editing, l.prefilled = q, nil
	l.call.SetText(q.Call)
	l.rstSnt.SetText(q.RST)
	l.rstRcv.SetText(q.RSTRcvd)
	for name, f := range l.fields {
		f.SetText(q.Exchange(name))
	}
	l.freq.SetText(strconv.FormatFloat(q.FreqKHz, 'f', 1, 64))
	l.mode.SetSelected(q.Mode)
	l.qsoNr.SetText(strconv.Itoa(q.ID))
	l.band.SetText(q.Band)
	l.clock.SetText(q.Time.UTC().Format("15:04"))
	l.period.SetText(strconv.Itoa(q.Period))
	l.nr.SetText(fmt.Sprintf("%03d", q.Nr))
	text, _ := cellText(column{ID: "mult"}, q, nil)
	l.pts.SetText(strconv.FormatFloat(q.Calc.Points, 'f', -1, 64))
	l.mult.SetText(text)
	l.az.SetText("")
	l.v.showCheck(app.CheckResult{})
	l.showEditInfo()
	l.v.log.highlight(q.ID)
	l.focusCall()
}

// showEditInfo shows the keys of the in-line edit, and the QSO's note.
func (l *entryLine) showEditInfo() {
	q := l.editing
	if q == nil {
		return
	}
	text := fmt.Sprintf("Editing QSO %d  ·  Enter saves  ·  Esc cancels  ·  Up/Down moves  ·  Alt+N note", q.ID)
	if q.Note != "" {
		text += "  ·  Note: " + q.Note
	}
	l.showInfo(text)
}

// endEdit leaves edit mode without saving and restores the new QSO that
// was being typed.
func (l *entryLine) endEdit() {
	if l.editing == nil {
		return
	}
	l.editing, l.prefilled = nil, nil
	for i, f := range l.fieldsInOrder() {
		if i < len(l.draft.texts) {
			f.SetText(l.draft.texts[i])
		}
	}
	l.freq.SetText(l.draft.freq)
	l.mode.SetSelected(l.draft.mode)
	l.v.log.highlight(0)
	l.showInfo("")
	l.refreshInfo()
	l.scheduleCheck()
	l.focusCall()
}

// saveEdit stores the edited QSO (Enter, +) and returns to a new QSO.
func (l *entryLine) saveEdit() {
	q := l.editing
	if q == nil {
		return
	}
	e := l.entry()
	edit := *q
	edit.Call = strings.ToUpper(e.Call)
	edit.RST, edit.RSTRcvd = e.RST, e.RSTRcvd
	ses := l.v.ses
	edit.Rcvd, edit.RecInfo = ses.CleanExchange("RCVD", e.Rcvd), ses.CleanExchange("RECINFO", e.RecInfo)
	edit.RecInfo2, edit.RecInfo3 = ses.CleanExchange("RECINFO2", e.RecInfo2), ses.CleanExchange("RECINFO3", e.RecInfo3)
	if e.FreqKHz > 0 {
		edit.FreqKHz = e.FreqKHz
	}
	if e.Mode != "" {
		edit.Mode = e.Mode
	}
	if err := l.v.ses.UpdateFrom(q, &edit); err != nil {
		var c *app.EditConflict
		if errors.As(err, &c) {
			l.editing = &c.Now // Enter again replaces it
		}
		l.setStatus(err.Error())
		return
	}
	l.endEdit()
	l.setStatus(fmt.Sprintf("QSO %d saved", q.ID))
}
