package desktop

import (
	"context"
	"errors"
	"fmt"
	"fyne.io/fyne/v2/canvas"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/text/unicode/norm"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// fieldEntry is an entry-line input. It upper-cases what is typed, drops
// characters a field cannot hold (including the symbols macOS types for
// Option-letter shortcuts), and hands contest keys to the log view. In a
// dialog (newTextEntry), Esc closes the dialog.
type fieldEntry struct {
	widget.Entry
	allowed func(rune) bool
	onKey   func(fyne.KeyName) bool // true when the key was handled
	onRune  func(rune) bool
	onChord func(*desktop.CustomShortcut) bool
	onFocus func() // the field got the keyboard
	flat    bool   // drawn without box or border (the entry line)
	// keepCase: typed as is (note fields), not turned to upper case.
	keepCase bool
	// ownTab: Tab and Shift+Tab go to onKey instead of moving the focus
	// through the window (the entry line keeps them among its fields).
	ownTab bool
	// deadKey: the field was focused by a macOS Option shortcut whose key
	// is a dead key (Option+N is ˜), so the first rune typed may carry
	// its accent ("ã" for "a"), or be the accent alone.
	deadKey bool
}

// FocusGained tells onFocus, then focuses the field.
func (e *fieldEntry) FocusGained() {
	if e.onFocus != nil {
		e.onFocus()
	}
	e.Entry.FocusGained()
}

// AcceptsTab makes Fyne hand Tab to TypedKey when ownTab is set.
func (e *fieldEntry) AcceptsTab() bool { return e.ownTab }

// CreateRenderer draws flat fields as just their text and cursor; the
// column headers above name the fields.
func (e *fieldEntry) CreateRenderer() fyne.WidgetRenderer {
	r := e.Entry.CreateRenderer()
	if !e.flat {
		return r
	}
	f := &flatRenderer{WidgetRenderer: r}
	f.flatten()
	return f
}

// dupeRowColor fills the whole entry line while the call is a dupe; the
// white text stays readable on it.
var dupeRowColor = rgb(0xb7, 0x1c, 0x1c)

// flatRenderer hides an entry's background box and border (also the
// focus outline) after every redraw; the cursor is drawn by the entry's
// content and stays.
type flatRenderer struct{ fyne.WidgetRenderer }

func (r *flatRenderer) flatten() {
	for _, o := range r.WidgetRenderer.Objects() {
		if rect, ok := o.(*canvas.Rectangle); ok {
			rect.FillColor, rect.StrokeColor = color.Transparent, color.Transparent
		}
	}
}

func (r *flatRenderer) Refresh() {
	r.WidgetRenderer.Refresh()
	r.flatten()
}

func newFieldEntry(allowed func(rune) bool) *fieldEntry {
	e := &fieldEntry{allowed: allowed}
	e.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	e.ExtendBaseWidget(e)
	return e
}

func (e *fieldEntry) TypedRune(r rune) {
	if e.deadKey {
		e.deadKey = false
		var ok bool
		if r, ok = withoutDeadAccent(r); !ok {
			return
		}
	}
	if e.onRune != nil && e.onRune(r) {
		return
	}
	if !e.keepCase {
		r = unicode.ToUpper(r)
	}
	if e.allowed != nil && !e.allowed(r) {
		return
	}
	e.Entry.TypedRune(r)
}

// TypedShortcut takes the keys bound to an action (keys.go) that the
// menu has not: the entry-line ones, a menu action's keys after its
// first, and those Fyne reports as editing shortcuts (Ctrl+Z, Ctrl+A,
// Ctrl+X). Copy and paste keep working.
func (e *fieldEntry) TypedShortcut(s fyne.Shortcut) {
	cs, ok := customOf(s)
	if ok && e.onChord != nil && e.onChord(cs) {
		return
	}
	e.Entry.TypedShortcut(s)
}

func (e *fieldEntry) TypedKey(k *fyne.KeyEvent) {
	if e.onKey != nil && e.onKey(k.Name) || escapeFrom(e, k) {
		return
	}
	e.Entry.TypedKey(k)
}

// deadAccents are the accents of the macOS dead keys on Option+N, E, U,
// I and `: the spacing mark typed alone, and the combining mark it puts
// on a letter.
var deadAccents = map[rune]rune{'˜': '\u0303', '´': '\u0301', '¨': '\u0308', 'ˆ': '\u0302', '`': '\u0300'}

// withoutDeadAccent undoes a dead key's accent on r: the letter without
// it, or false for the accent alone.
func withoutDeadAccent(r rune) (rune, bool) {
	if _, ok := deadAccents[r]; ok {
		return 0, false
	}
	d := []rune(norm.NFD.String(string(r)))
	if len(d) == 2 {
		for _, mark := range deadAccents {
			if d[1] == mark {
				return d[0], true
			}
		}
	}
	return r, true
}

func callRune(r rune) bool { return r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '/' }
func textRune(r rune) bool { return r > ' ' && r < 127 }
func freqRune(r rune) bool { return r >= '0' && r <= '9' || r == '.' }

// noteRune allows free text: spaces and any printable character.
func noteRune(r rune) bool { return unicode.IsPrint(r) }

// exchangeFields are the contest's received-exchange fields, in entry order.
var exchangeFields = qso.ExchangeFields[:]

// entryLine is the QSO entry window: call, RST sent and received,
// exchange, frequency and mode inputs, the check result line, function key
// buttons and status.
type entryLine struct {
	v     *logView
	radio int        // the radio (1 or 2) this line works
	badge *lineBadge // its radio and focus, with two entry lines; else nil
	// radioBand is the band of the line's radio, which the band map
	// follows while the line has the keyboard.
	radioBand string
	row       *canvas.Rectangle // behind the entry row; red while the call is a dupe, bordered by the call rating
	rating    app.CallRating    // the call rating on show (rateCall)

	call, rstSnt, rstRcv, freq *fieldEntry
	fields                     map[string]*fieldEntry // visible exchange fields by name
	order                      []*fieldEntry          // Space order: call, exchange fields
	tabOrder                   []*fieldEntry          // Tab order: the text fields in column order
	mandatory                  []*fieldEntry
	mode                       *widget.Select
	lastMode                   string // mode whose default reports are filled in
	// computed cells: next QSO number, band, period, UTC time, serial to
	// send, and points, new multipliers and heading of the call typed
	qsoNr, band, period, clock, nr, pts, mult, az *widget.Label
	periodInfo                                    *widget.Label // "P4 11:15–11:30" for the status strip
	curPeriod                                     int
	info                                          *widget.RichText
	cw                                            *widget.RichText // the CW being sent (showCW)
	cwRow                                         *fyne.Container  // cw in its steadyRow, hidden with it
	cwSeq                                         int              // increments per CW line change, for hiding a finished one
	cwOn                                          bool             // the CW line shows a message
	status                                        *widget.Label
	content                                       fyne.CanvasObject

	checkSeq int        // increments per call change; only the latest check is shown
	wiped    []string   // field texts before the last Initialize QSO, for Restore QSO
	editing  *qso.QSO   // logged QSO being edited in the entry line, or nil
	draft    entryDraft // the new QSO being typed meanwhile
	exchSent bool       // the call and exchange went out for this QSO (ESM's first Enter)
	// prefilled are the exchange values the last check filled in, by
	// field; one still as filled goes when the call changes to another.
	prefilled map[string]string
	// sent is the serial number a message gave the other station; the QSO
	// is logged with it.
	sent *app.SentSerial
}

// tellPartners tells the partner stations the call typed in the line; a
// QSO being edited is no call being typed.
func (l *entryLine) tellPartners() {
	if l.editing == nil {
		l.v.st.Typing(l.call.Text)
	} else {
		l.v.st.Typing("")
	}
}

// dropSerial forgets the exchange and the serial number sent for the
// call, which the other line may give again.
func (l *entryLine) dropSerial() {
	l.exchSent, l.sent = false, nil
	l.v.st.ReleaseSerial(l.radio)
}

// newEntryLine makes the entry line of radio n (1 or 2). Its status text
// goes to status, which the lines share.
func newEntryLine(v *logView, n int, status *widget.Label) *entryLine {
	l := &entryLine{v: v, radio: n, status: status, fields: map[string]*fieldEntry{}}
	for _, lbl := range []**widget.Label{&l.qsoNr, &l.band, &l.period, &l.clock, &l.nr, &l.pts, &l.mult, &l.az, &l.periodInfo} {
		*lbl = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true, Bold: true})
	}
	l.mult.Importance = widget.SuccessImportance
	l.periodInfo.Importance = widget.HighImportance
	l.call = l.input(callRune, "")
	l.call.OnChanged = func(text string) {
		if text == "" {
			l.dropSerial()
		}
		if l == v.entry { // the partners see the line typed in
			l.tellPartners()
		}
		if text != "" && v.repeating && v.repeatLine == l {
			v.setRepeat(false) // typing a call stops the CQ loop on its line
		}
		if text != "" && v.dualing {
			v.setDualCQ(false) // someone answered: work them
		}
		l.scheduleCheck()
	}
	l.rstSnt = l.input(textRune, "")
	l.rstRcv = l.input(textRune, "")
	l.freq = l.input(freqRune, "kHz")
	l.freq.flat = hasColumn(v.cols, "freq") // in the status strip it keeps its box
	l.freq.OnChanged = func(string) { l.refreshInfo() }
	l.order = []*fieldEntry{l.call}
	for _, name := range exchangeFields {
		f := v.ses.Rules.Fields[name]
		if f == nil || !f.Visible {
			continue
		}
		e := l.input(textRune, "")
		if v.ses.IsNote(name) {
			// Free text: Space, + = and ; are typed, not keys; Tab or
			// Enter leave the field.
			e.allowed, e.keepCase, e.onRune = noteRune, true, nil
		}
		l.fields[name] = e
		l.order = append(l.order, e)
		if f.Mandatory {
			l.mandatory = append(l.mandatory, e)
		}
	}
	if len(l.order) == 1 {
		l.order = append(l.order, l.rstRcv) // no exchange fields: Space goes to the report
	}
	modes := v.ses.Def.Modes()
	if len(modes) == 0 {
		modes = []string{"CW", "SSB"}
	}
	l.mode = widget.NewSelect(modes, func(string) { l.followMode(); l.refreshInfo() })
	l.mode.SetSelectedIndex(0)
	l.lastMode = l.mode.Selected
	// Without a radio the band comes from this field, so start it on the
	// last QSO's frequency or the contest's first band.
	if khz := v.ses.DefaultFreqKHz(); khz > 0 {
		l.freq.SetText(fmt.Sprintf("%.1f", khz))
	}

	// The entry line is the next row of the log grid.
	cells := make([]fyne.CanvasObject, len(v.cols))
	for i, c := range v.cols {
		cells[i] = map[string]fyne.CanvasObject{
			"qso": l.qsoNr, "freq": l.freq, "band": l.band, "mode": l.mode, "period": l.period,
			"time": l.clock, "call": l.call, "sent": l.rstSnt, "nr": l.nr, "rcv": l.rstRcv,
			"pts": l.pts, "mult": l.mult, "az": l.az,
		}[c.ID]
		if f := l.fields[c.ID]; f != nil {
			cells[i] = f
		}
		if f, ok := cells[i].(*fieldEntry); ok {
			l.tabOrder = append(l.tabOrder, f)
		}
	}
	l.info = widget.NewRichText()
	l.cw = widget.NewRichText()
	l.cw.Truncation = fyne.TextTruncateClip // as wide as the entry line, never wider (showCW)
	l.cwRow = steady(l.cw)
	l.showCW(app.CWSent{})
	l.row = canvas.NewRectangle(color.Transparent)
	l.row.CornerRadius = 3
	l.content = container.NewVBox(container.NewStack(l.row, container.New(columnLayout{v.cols}, cells...)), l.cwRow, steady(l.info))
	if v.st.Lines() == 2 && v.st.Settings.SO2R.Layout != config.LayoutSide {
		l.content = container.New(compactRows(), l.content.(*fyne.Container).Objects...)
	}
	if v.st.Lines() == 2 {
		l.badge = newLineBadge(v.radioShort(n), l.call.MinSize().Height)
		l.content = container.NewBorder(nil, nil, l.badge.content, nil, l.content)
	}
	l.refreshInfo()
	return l
}

// refreshInfo updates the computed cells of the entry line: next QSO
// number, band, period, UTC time and the serial number to send.
func (l *entryLine) refreshInfo() {
	if l.editing != nil {
		return // the cells show the QSO being edited
	}
	now := time.Now().UTC()
	l.clock.SetText(now.Format("15:04"))
	if n, start, end := l.v.ses.PeriodBounds(now); n > 0 {
		l.periodInfo.SetText(fmt.Sprintf("P%d %s–%s", n, start.Format("15:04"), end.Format("15:04")))
		if n != l.curPeriod {
			l.curPeriod = n
			if l.v.summary != nil {
				l.v.summary.refresh() // highlight the new current period
			}
		}
	}
	l.qsoNr.SetText(strconv.Itoa(l.v.ses.NextID()))
	e := l.entry()
	b, ok := band.FromKHz(e.FreqKHz)
	if !ok {
		l.band.SetText("")
		return
	}
	if b.Name != l.band.Text {
		l.band.SetText(b.Name)
		if l.v.bandmap != nil {
			l.v.refreshBandmaps() // "Current band" follows the entry frequency
		}
	}
	if l.curPeriod > 0 {
		l.period.SetText(strconv.Itoa(l.curPeriod))
	}
	l.nr.SetText(fmt.Sprintf("%03d", l.v.st.SerialFor(e).Nr))
}

// input makes an entry-line field wired to the contest keys.
func (l *entryLine) input(allowed func(rune) bool, placeholder string) *fieldEntry {
	e := newFieldEntry(allowed)
	e.flat = true
	e.ownTab = true
	e.SetPlaceHolder(placeholder)
	e.onKey = l.key
	e.onChord = l.v.runChord
	e.onRune = l.rune
	e.onFocus = func() { l.v.selectLine(l) }
	return e
}

// entry reads the entry line.
func (l *entryLine) entry() app.Entry {
	e := app.Entry{
		Call:    strings.TrimSpace(l.call.Text),
		RST:     strings.TrimSpace(l.rstSnt.Text),
		RSTRcvd: strings.TrimSpace(l.rstRcv.Text),
		Mode:    l.mode.Selected,
		Sent:    l.sent,
		Radio:   l.radio,
	}
	e.FreqKHz, _ = strconv.ParseFloat(strings.TrimSpace(l.freq.Text), 64)
	value := func(name string) string {
		if f := l.fields[name]; f != nil {
			return strings.TrimSpace(f.Text)
		}
		return ""
	}
	e.Rcvd, e.RecInfo, e.RecInfo2, e.RecInfo3 = value("RCVD"), value("RECINFO"), value("RECINFO2"), value("RECINFO3")
	return e
}

func (l *entryLine) firstEmptyMandatory() *fieldEntry {
	for _, f := range l.mandatory {
		if strings.TrimSpace(f.Text) == "" {
			return f
		}
	}
	return nil
}

// enterPressed is Enter Sends Message: with no call send CQ (F1); with a
// call whose exchange has not gone out yet, fill the reports, send call +
// exchange (Ins) or, in S&P, my call (F4), and move to the first empty
// exchange field; with an exchange field still missing send that again;
// with everything filled send TU (+) or the exchange (F2) and log.
func (l *entryLine) enterPressed() {
	if l.editing != nil {
		l.saveEdit()
		return
	}
	e := l.entry()
	if c, ok := app.ParseCommand(e.Call); ok {
		l.call.SetText("")
		l.v.runCommand(c)
		return
	}
	if l.qsyFromCall(e.Call) {
		return
	}
	if e.Call != "" {
		l.fillReports()
		e = l.entry()
	}
	if !l.v.esm {
		l.v.logQSO(e)
		return
	}
	running := l.v.st.Running(l.radio)
	switch {
	case e.Call == "":
		if running {
			l.v.sendFrom(l, "1")
		}
	case !l.exchSent:
		l.v.sendFrom(l, pick(running, "INS", "4"))
		if f := l.nextExchangeField(); f != nil {
			l.focus(f)
		}
	case l.firstEmptyMandatory() != nil:
		l.v.sendFrom(l, pick(running, "INS", "4"))
		l.focus(l.firstEmptyMandatory())
	default:
		l.v.sendFrom(l, pick(running, "PLUS", "2"))
		l.v.logQSO(l.entry()) // with the number just sent
	}
}

// nextExchangeField is where the cursor goes once the exchange is sent:
// the first empty mandatory field, else the first empty exchange field
// (Name in the general log), else nil (the cursor stays).
func (l *entryLine) nextExchangeField() *fieldEntry {
	if f := l.firstEmptyMandatory(); f != nil {
		return f
	}
	for _, f := range l.order[1:] {
		if strings.TrimSpace(f.Text) == "" {
			return f
		}
	}
	return nil
}

// sendsExchange reports whether message key gives the other station our
// exchange: Ins or F2 when running, F4 (my call, then F2 logs) in S&P.
func sendsExchange(key string, running bool) bool {
	if running {
		return key == "INS" || key == "2"
	}
	return key == "4" || key == "2"
}

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func (l *entryLine) nextField() {
	focused := l.v.u.Window.Canvas().Focused()
	if focused == l.call && l.call.Text != "" {
		l.fillReports()
	}
	for i, f := range l.order {
		if f == focused {
			l.focus(l.order[(i+1)%len(l.order)])
			return
		}
	}
	l.focusCall()
}

// tab moves to the next field of the entry line on Tab, the one before on
// Shift+Tab, going round from the last field to the first: the focus never
// leaves the line for the windows around it. Leaving the call fills in the
// reports, as Space does.
func (l *entryLine) tab(back bool) {
	focused := l.v.u.Window.Canvas().Focused()
	if focused == l.call && l.call.Text != "" {
		l.fillReports()
	}
	n := len(l.tabOrder)
	for i, f := range l.tabOrder {
		if f == focused {
			step := 1
			if back {
				step = n - 1
			}
			l.focus(l.tabOrder[(i+step)%n])
			return
		}
	}
	l.focusCall()
}

func (l *entryLine) focus(f *fieldEntry) { l.v.u.Window.Canvas().Focus(f) }
func (l *entryLine) focusCall()          { l.focus(l.call) }

// fillReports puts the mode's default report (599, 59) into empty RST
// fields when the cursor leaves the call.
func (l *entryLine) fillReports() {
	def := scoring.DefaultRST(l.mode.Selected)
	for _, f := range []*fieldEntry{l.rstSnt, l.rstRcv} {
		if strings.TrimSpace(f.Text) == "" {
			f.SetText(def)
		}
	}
}

// followMode swaps default reports when the mode changes (599 ↔ 59);
// reports the operator typed are kept.
func (l *entryLine) followMode() {
	old, def := scoring.DefaultRST(l.lastMode), scoring.DefaultRST(l.mode.Selected)
	l.lastMode = l.mode.Selected
	for _, f := range []*fieldEntry{l.rstSnt, l.rstRcv} {
		if f.Text == old {
			f.SetText(def)
		}
	}
	if len(l.v.lines) == 2 && slices.Contains(l.v.lines, l) {
		l.v.showMode(l.radio)
	}
}

// qsyFromCall handles a frequency typed in the call field followed by
// Enter (e.g. 3525): it sets the entry frequency and tunes radio 1.
func (l *entryLine) qsyFromCall(call string) bool {
	if call == "" || strings.Trim(call, "0123456789") != "" {
		return false
	}
	khz, _ := strconv.ParseFloat(call, 64)
	if _, ok := band.FromKHz(khz); !ok {
		l.setStatus(fmt.Sprintf("%s kHz is not in an amateur band", call))
		return true // digits only: never a callsign
	}
	l.call.SetText("")
	l.qsy(khz)
	return true
}

// qsy sets the entry frequency and tunes the line's radio there.
func (l *entryLine) qsy(khz float64) {
	l.freq.SetText(fmt.Sprintf("%.1f", khz))
	if b, ok := band.FromKHz(khz); ok {
		l.setStatus(fmt.Sprintf("%.1f kHz, %s m", khz, b.Name))
	}
	if err := l.v.st.QSY(l.radio, khz, ""); err != nil && !errors.Is(err, app.ErrNoRadio) {
		l.setStatus(err.Error())
	}
	l.focusCall()
}

// cycleMode steps through the contest's modes (Ctrl+F1 / Ctrl+F2).
func (l *entryLine) cycleMode(dir int) {
	opts := l.mode.Options
	i := l.mode.SelectedIndex() + dir
	l.mode.SetSelectedIndex((i + len(opts)) % len(opts))
}

// fieldsInOrder lists every text field of the entry line.
func (l *entryLine) fieldsInOrder() []*fieldEntry {
	return append([]*fieldEntry{l.call, l.rstSnt, l.rstRcv}, l.order[1:]...)
}

// initialize is Initialize QSO (F11, Alt+W): wipe the entry line,
// remembering it for Restore QSO.
func (l *entryLine) initialize() {
	if l.editing != nil {
		l.endEdit() // Ctrl+W while editing cancels the edit
		return
	}
	if l.call.Text != "" {
		l.wiped = nil
		for _, f := range l.fieldsInOrder() {
			l.wiped = append(l.wiped, f.Text)
		}
	}
	l.wipe()
}

// restore brings back the entry line wiped by the last Initialize QSO
// (Ctrl+Z).
func (l *entryLine) restore() {
	if l.wiped == nil {
		l.setStatus("nothing to restore")
		return
	}
	for i, f := range l.fieldsInOrder() {
		if i < len(l.wiped) {
			f.SetText(l.wiped[i])
		}
	}
	l.wiped = nil
	l.focusCall()
}

// wipe clears the entry line (Alt-W).
func (l *entryLine) wipe() {
	for _, f := range l.fieldsInOrder() {
		f.SetText("")
	}
	l.dropSerial()
	l.prefilled = nil
	l.refreshInfo()
	l.info.Segments = nil
	l.info.Refresh()
	if l == l.v.entry {
		l.v.showCheck(app.CheckResult{})
	}
	l.setStatus("")
	l.focusCall()
}

func (l *entryLine) setStatus(s string) { l.status.SetText(s) }

// setRadio follows the radio frequency and mode unless the operator is
// typing a frequency.
func (l *entryLine) setRadio(khz float64, mode string) {
	if l.v.u.Window.Canvas().Focused() != l.freq {
		l.freq.SetText(fmt.Sprintf("%.1f", khz))
	}
	for _, m := range l.mode.Options {
		if m == mode && l.mode.Selected != mode {
			l.mode.SetSelected(mode)
		}
	}
}

// checkDelay is how long the call must stay the same before it is
// checked: long enough to skip the letters of a call typed in one go.
const checkDelay = 40 * time.Millisecond

// scheduleCheck runs the dupe/mult/partial check checkDelay after the
// call stops changing. The check runs off the UI goroutine; a result
// overtaken by more typing is dropped.
func (l *entryLine) scheduleCheck() {
	l.checkSeq++
	if l.editing != nil {
		return
	}
	seq := l.checkSeq
	if text := strings.TrimSpace(l.call.Text); len(text) < 2 || strings.Trim(text, "0123456789") == "" {
		// too short, or a frequency being typed (QSY with Enter)
		l.showCheck(app.CheckResult{})
		return
	}
	l.v.u.runAfter(checkDelay, func() {
		fyne.Do(func() {
			if seq != l.checkSeq {
				return
			}
			e := l.entry()
			grid, mults := l.v.checkCall.isOpen(), l.v.checkMults.isOpen()
			l.v.u.runTask(func() {
				r := l.v.ses.Check(e)
				x := l.v.checkWindows(e, grid, mults)
				fyne.Do(func() {
					if seq == l.checkSeq {
						l.drawCheck(r, e, x)
					}
				})
			})
		})
	})
}

// showCheck shows a check result in the entry line and the check
// windows, working out the windows' contents here.
func (l *entryLine) showCheck(r app.CheckResult) {
	e := l.v.checkEntry(r)
	l.drawCheck(r, e, l.v.checkWindows(e, l.v.checkCall.isOpen(), l.v.checkMults.isOpen()))
}

// drawCheck shows a check result worked out for the entry e.
func (l *entryLine) drawCheck(r app.CheckResult, e app.Entry, x checkResults) {
	var segs []widget.RichTextSegment
	add := func(text string, color fyne.ThemeColorName, bold bool) {
		if len(segs) > 0 {
			segs = append(segs, &widget.TextSegment{Text: "  ·  ", Style: widget.RichTextStyleInline})
		}
		st := widget.RichTextStyleInline
		st.ColorName, st.TextStyle = color, fyne.TextStyle{Bold: bold, Monospace: true}
		segs = append(segs, &widget.TextSegment{Text: text, Style: st})
	}
	if r.Dupe {
		add("DUPE", theme.ColorNameError, true)
	}
	if len(r.NewMults) > 0 {
		add("NEW MULT "+strings.Join(r.NewMults, " "), theme.ColorNameSuccess, true)
	}
	if r.Invalid != "" {
		add(r.Invalid, theme.ColorNameError, true)
	}
	if r.Country != "" {
		add(fmt.Sprintf("%s (%s) %s CQ%d ITU%d  %.0f°  %.0f km", r.Country, r.DXCC, r.Continent, r.CQZone, r.ITUZone, r.Bearing, r.DistanceKm), theme.ColorNameForeground, false)
	}
	if r.Worked > 0 && r.Last != nil && l.v.ses.Def.General() {
		add(workedBefore(r), theme.ColorNamePrimary, true)
	}
	if len(r.WorkedOn) > 0 {
		add("worked: "+strings.Join(r.WorkedOn, ", "), theme.ColorNameForeground, false)
	}
	if r.Warning != "" {
		add(r.Warning, theme.ColorNameWarning, true)
	}
	l.info.Segments = segs
	l.info.Refresh()
	if r.Dupe {
		l.row.FillColor = dupeRowColor
	} else {
		l.row.FillColor = color.Transparent
	}
	l.row.Refresh()
	if l == l.v.entry { // the check windows show the line typed in
		l.v.drawCheck(r, e, x)
		l.v.lookup.follow(r.Call)
	}
	l.rateCall(r.Call)
	l.pts.SetText("")
	l.mult.SetText(strings.Join(r.NewMults, " "))
	l.az.SetText("")
	if r.Country != "" {
		l.pts.SetText(strconv.FormatFloat(r.Points, 'f', -1, 64))
		l.az.SetText(strconv.Itoa(int(r.Bearing + 0.5)))
	}
	l.prefill(r.Prefill)
}

// prefill fills the empty exchange fields with what the check found for
// the call. A value filled in for the call before, and not changed since,
// is replaced or emptied: a corrected call does not keep another
// station's exchange (a YOTA age).
func (l *entryLine) prefill(values map[string]string) {
	for name, old := range l.prefilled {
		if f := l.fields[name]; f != nil && f.Text == old && values[name] != old {
			f.SetText("")
		}
	}
	l.prefilled = map[string]string{}
	for name, v := range values {
		f := l.fields[name]
		if f == nil {
			continue
		}
		if f.Text == "" {
			f.SetText(v)
		}
		if f.Text == v {
			l.prefilled[name] = v
		}
	}
}

// workedBefore is a general log's note on a call already in the log:
// how often, and the latest QSO.
func workedBefore(r app.CheckResult) string {
	times := "once"
	if r.Worked > 1 {
		times = fmt.Sprintf("%d×", r.Worked)
	}
	return fmt.Sprintf("WORKED BEFORE %s, last %s %s %s", times, r.Last.Time.UTC().Format("2006-01-02 15:04"), r.Last.Band, r.Last.Mode)
}

// rateDelay is how long the call must stay unchanged, after the check,
// before it is rated; QRZ.com / HamQTH are not asked for half-typed calls.
const rateDelay = 500 * time.Millisecond

// rateCall rates the entry call against the check partials list and the
// lookup service and shows the result as the entry row's border: at once
// from a saved lookup answer, then again after asking the service in the
// background. Without a saved answer the border is clear meanwhile.
func (l *entryLine) rateCall(call string) {
	l.setRating(app.RatingNone)
	if call == "" || l.editing != nil {
		return
	}
	if r, ok := l.v.st.RateCallCached(call); ok {
		l.setRating(r)
	}
	seq := l.checkSeq
	l.v.u.runAfter(rateDelay, func() {
		fyne.Do(func() {
			if seq != l.checkSeq {
				return
			}
			st := l.v.st
			l.v.u.runTask(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				rating := st.RateCall(ctx, call)
				fyne.Do(func() {
					if seq == l.checkSeq {
						l.setRating(rating)
					}
				})
			})
		})
	})
}

// setRating draws the call rating as a thin border around the entry row.
func (l *entryLine) setRating(r app.CallRating) {
	l.rating = r
	l.row.StrokeColor = ratingBorder(r)
	l.row.StrokeWidth = 0
	if r != app.RatingNone {
		l.row.StrokeWidth = 1.5
	}
	l.row.Refresh()
}

// ratingBorder is the border colour for a call rating: the theme's
// success, warning or error colour at 60 % opacity, so the border stays
// a hint next to the dupe fill and the check colours.
func ratingBorder(r app.CallRating) color.Color {
	var name fyne.ThemeColorName
	switch r {
	case app.RatingKnown:
		name = theme.ColorNameSuccess
	case app.RatingPartly:
		name = theme.ColorNameWarning
	case app.RatingUnknown:
		name = theme.ColorNameError
	default:
		return color.Transparent
	}
	c := color.NRGBAModel.Convert(theme.Color(name)).(color.NRGBA)
	c.A = 0x99
	return c
}

// ---- log view actions used by the entry line and the menus ----

// send transmits a function key message of the entry line with the
// keyboard.
func (v *logView) send(key string) { v.sendFrom(v.entry, key) }

// sendFrom transmits a function key message of entry line l, on its
// radio, in the background; CW keyers block while sending.
func (v *logView) sendFrom(l *entryLine, key string) {
	e := l.entry()
	if e.Call != "" && sendsExchange(key, v.st.Running(l.radio)) {
		l.exchSent = true // ESM's next Enter finishes the QSO
	}
	if e.Call != "" && l.editing == nil {
		// Settled here, before a caller logs the QSO.
		e.Sent = v.st.SerialFor(e)
		l.sent = e.Sent
		v.st.HoldSerial(e) // now: the other line may pick its number before the message goes out
	}
	v.u.runTask(func() {
		text, err := v.st.SendMessage(key, e)
		text = macro.Display(text)
		fyne.Do(func() {
			if err != nil {
				l.setStatus(err.Error() + " — " + text)
			} else {
				l.setStatus(text)
			}
		})
	})
}

// logQSO logs the entry, taking frequency and mode from the line's radio
// when the entry line has none.
func (v *logView) logQSO(e app.Entry) {
	l := v.lineOf(e.Radio)
	warn := v.st.BandChangeWarning(e) // logged anyway: the radio is already there
	if _, err := v.st.LogEntry(e); err != nil {
		l.setStatus(err.Error())
		return
	}
	l.wipe()
	for _, o := range v.lines {
		o.refreshInfo() // the next QSO number, and the serial the other line sends
	}
	if warn != "" {
		l.setStatus("Logged, but against the band change rule: " + warn)
	}
}

func (v *logView) logOnly() {
	if v.entry.editing != nil {
		v.entry.saveEdit()
		return
	}
	v.logQSO(v.entry.entry())
}

// tuAndLog is the + key: send TU and log.
func (v *logView) tuAndLog() {
	if v.entry.editing != nil {
		v.entry.saveEdit()
		return
	}
	v.send("PLUS")
	v.logQSO(v.entry.entry())
}

func (v *logView) abort() {
	if v.repeating {
		v.setRepeat(false)
	}
	if v.dualing {
		v.setDualCQ(false)
	}
	v.st.Abort()
	v.entry.setStatus("TX stopped")
}

func (v *logView) speed(delta int) {
	wpm, err := v.st.AdjustSpeed(delta)
	if err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.setStatus(fmt.Sprintf("%d WPM", wpm))
}

func (v *logView) spotEntry() {
	e := v.entry.entry()
	if err := v.st.Spot(e.Call, e.FreqKHz, ""); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.setStatus("spotted " + e.Call)
}

// cwLinger is how long a fully sent message stays on the CW line.
const cwLinger = 1500 * time.Millisecond

// cwSentColor and cwPendingColor draw the CW line: the characters keyed
// so far, then the ones still to go.
const (
	cwSentColor    = theme.ColorNamePrimary
	cwPendingColor = theme.ColorNamePlaceHolder
)

// showCW draws the CW line under the entry line: the message being sent
// with its keyed characters coloured. A line longer than the entry line
// loses its start (cwFrom), the rest drawn from the left edge. An empty
// message blanks it; a finished one is blanked after cwLinger unless
// another follows. The line keeps its height so the entry block does
// not jump; with a keyer that cannot tell what it has sent (CAT) or the
// setting off it is not there at all.
func (l *entryLine) showCW(c app.CWSent) {
	l.cwSeq++
	l.cwOn = c.Text != ""
	if !l.v.st.ShowsCW() {
		l.cw.Hide()
		l.cwRow.Hide()
		return
	}
	l.cw.Show()
	l.cwRow.Show()
	if c.Text == "" {
		l.cw.Segments = []widget.RichTextSegment{&widget.TextSegment{Text: " ", Style: widget.RichTextStyleInline}}
		l.cw.Refresh()
		return
	}
	text := []rune(c.Text)
	sent := min(max(c.Sent, 0), len(text))
	style := fyne.TextStyle{Bold: true, Monospace: true}
	seg := func(s string, color fyne.ThemeColorName) *widget.TextSegment {
		st := widget.RichTextStyleInline
		st.ColorName, st.TextStyle = color, style
		return &widget.TextSegment{Text: s, Style: st}
	}
	fits := 0 // characters that fit the line; 0 before it is laid out: all
	if w := l.cw.Size().Width - 2*theme.InnerPadding(); w > 0 {
		fits = int(w / fyne.MeasureText("M", theme.TextSize(), style).Width)
	}
	from := cwFrom(len(text), sent, fits)
	l.cw.Segments = nil
	if sent > from {
		l.cw.Segments = append(l.cw.Segments, seg(string(text[from:sent]), cwSentColor))
	}
	if sent < len(text) {
		l.cw.Segments = append(l.cw.Segments, seg(string(text[max(from, sent):]), cwPendingColor))
	}
	l.cw.Refresh()
	if sent == len(text) {
		seq := l.cwSeq
		l.v.u.runAfter(cwLinger, func() {
			fyne.Do(func() {
				if seq == l.cwSeq {
					l.showCW(app.CWSent{})
				}
			})
		})
	}
}

// cwShown reports whether the CW line shows a message.
func (l *entryLine) cwShown() bool { return l.cwOn }

// cwFrom is the first character of a CW line of length characters, sent
// of them keyed, that shows when only fits characters fit: the start is
// cut so that the end shows, but never past the character being keyed.
func cwFrom(length, sent, fits int) int {
	if fits <= 0 || length <= fits {
		return 0
	}
	return min(length-fits, sent)
}

// steadyRow keeps a one-line RichText at the height of an empty one. With
// the real fonts an empty RichText, measured in the regular font, is taller
// than one holding monospace text, so without it the entry line and the
// log above it would move as the info and CW lines fill and empty.
type steadyRow struct{ empty *widget.RichText }

// steady wraps o in a steadyRow.
func steady(o fyne.CanvasObject) *fyne.Container {
	return container.New(steadyRow{widget.NewRichText()}, o)
}

func (s steadyRow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var m fyne.Size
	for _, o := range objs {
		if o.Visible() {
			m = m.Max(o.MinSize())
		}
	}
	if m.Width > 0 || m.Height > 0 {
		m.Height = max(m.Height, s.empty.MinSize().Height)
	}
	return m
}

func (steadyRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

// showInfo puts a plain message in the info line below the entry line.
func (l *entryLine) showInfo(text string) {
	l.info.Segments = nil
	if text != "" {
		st := widget.RichTextStyleInline
		st.ColorName, st.TextStyle = theme.ColorNamePrimary, fyne.TextStyle{Bold: true}
		l.info.Segments = []widget.RichTextSegment{&widget.TextSegment{Text: text, Style: st}}
	}
	l.info.Refresh()
}
