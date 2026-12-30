package desktop

import (
	"image/color"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/so2r"
)

// badgeWidth is the width of an entry line's badge, which the log above
// is indented by so that the columns stay in line.
const badgeWidth = 20

// lineBadge is the small mark in front of an entry line when there are
// two, A or B: filled while the line has the keyboard, outlined in red
// while its radio is the one that transmits. The line is otherwise laid
// out as with one radio.
type lineBadge struct {
	bg      *canvas.Rectangle
	name    *canvas.Text
	tx      bool // outlined: its radio transmits
	content fyne.CanvasObject
}

func newLineBadge(name string, height float32) *lineBadge {
	b := &lineBadge{bg: canvas.NewRectangle(color.Transparent), name: canvas.NewText(name, theme.Color(theme.ColorNameForeground))}
	b.bg.CornerRadius = 3
	b.name.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
	b.name.TextSize = theme.CaptionTextSize()
	// As high as the fields of the line, at its top: the check and CW
	// lines under it stay where they are.
	b.content = container.NewVBox(container.NewGridWrap(fyne.NewSize(badgeWidth, height), container.NewStack(b.bg, container.NewCenter(b.name))))
	return b
}

// set shows whether the line has the keyboard and whether its radio
// transmits.
func (b *lineBadge) set(focused, tx bool) {
	if focused {
		b.bg.FillColor = theme.Color(theme.ColorNamePrimary)
		b.name.Color = theme.Color(theme.ColorNameForegroundOnPrimary)
	} else {
		b.bg.FillColor = theme.Color(theme.ColorNameInputBackground)
		b.name.Color = theme.Color(theme.ColorNameForeground)
	}
	b.tx = tx
	b.bg.StrokeColor, b.bg.StrokeWidth = color.Color(color.Transparent), 0
	if tx {
		b.bg.StrokeColor, b.bg.StrokeWidth = theme.Color(theme.ColorNameError), 2
	}
	b.bg.Refresh()
	b.name.Refresh()
}

// vfoLetter is entry line n's VFO in SO2V: A or B.
func vfoLetter(n int) string { return string(rune('A' + so2r.Num(n) - 1)) }

// radioShort is entry line n's badge: A or B, in SO2R as in SO2V.
func (v *logView) radioShort(n int) string { return vfoLetter(n) }

// radioName is entry line n's radio in the status strip: Radio 1, or
// VFO A in SO2V.
func (v *logView) radioName(n int) string {
	if v.st.SO2V() {
		return "VFO " + vfoLetter(n)
	}
	return "Radio " + strconv.Itoa(n)
}

// lineOf is the entry line of radio n; line 1 for anything else.
func (v *logView) lineOf(n int) *entryLine {
	if n == 2 && len(v.lines) == 2 {
		return v.lines[1]
	}
	return v.lines[0]
}

// selectLine makes l the line with the keyboard (a click in one of its
// fields): the check windows, band map and Run/S&P button follow it, and
// the operator hears its radio.
func (v *logView) selectLine(l *entryLine) {
	if l == v.entry || v.entry == nil {
		return
	}
	if v.entry.editing != nil {
		v.entry.endEdit() // the QSO being edited stays as it was
	}
	v.entry = l
	l.tellPartners() // they see the call of the line typed in
	if err := v.st.FocusLine(l.radio); err != nil {
		l.setStatus("SO2R: " + err.Error())
	}
	v.updateModeButton()
	if v.runItem != nil {
		v.runItem.Checked = v.running()
		v.u.Window.MainMenu().Refresh()
	}
	if v.bandmap.setRadioBand(l.radioBand) {
		v.bandmap.refresh()
	}
	v.updateBandChange(time.Now())
	l.scheduleCheck() // the check windows show its call
	v.showFocus()
}

// focusLine gives the keyboard to entry line n (Ctrl+Left, Ctrl+Right).
func (v *logView) focusLine(n int) {
	if len(v.lines) < 2 {
		return
	}
	l := v.lineOf(n)
	v.selectLine(l)
	l.focusCall()
}

// swapLine gives the keyboard to the other entry line (\).
func (v *logView) swapLine() {
	if len(v.lines) < 2 {
		return
	}
	v.focusLine(so2r.Other(v.entry.radio))
}

// swapTX makes the other radio the one that transmits (Ctrl+\); a
// message going out stops.
func (v *logView) swapTX() {
	if len(v.lines) < 2 {
		return
	}
	if err := v.st.SwapTX(); err != nil {
		v.entry.setStatus("SO2R: " + err.Error())
	}
	v.showFocus()
}

// toggleStereo hears both radios, or the focused line's alone again (`).
func (v *logView) toggleStereo() {
	if len(v.lines) < 2 {
		return
	}
	if err := v.st.ToggleStereo(); err != nil {
		v.entry.setStatus("SO2R: " + err.Error())
	}
	v.showFocus()
}

// showFocus marks each line's badge with the keyboard and transmit focus.
func (v *logView) showFocus() {
	if len(v.lines) < 2 {
		return
	}
	f := v.st.Focus()
	for _, l := range v.lines {
		l.badge.set(l == v.entry, f.TX == l.radio)
	}
	stereo := ""
	if f.Stereo {
		stereo = "stereo"
	}
	if v.stereoLbl.Text != stereo {
		v.stereoLbl.SetText(stereo)
	}
}

// showCW puts the CW being sent under the line whose radio transmits and
// clears it under the other.
func (v *logView) showCW(c app.CWSent) {
	tx := v.st.Focus().TX
	for _, l := range v.lines {
		if len(v.lines) == 1 || l.radio == tx {
			l.showCW(c)
		} else if l.cwShown() {
			l.showCW(app.CWSent{})
		}
	}
}

// indented moves o right by a badge's width when the entry lines have
// badges, so that the log's columns stay above theirs.
func (v *logView) indented(o fyne.CanvasObject) fyne.CanvasObject {
	if len(v.lines) < 2 {
		return o
	}
	pad := canvas.NewRectangle(color.Transparent)
	pad.SetMinSize(fyne.NewSize(badgeWidth, 0))
	return container.NewBorder(nil, nil, pad, nil, o)
}

// entryLines places the entry lines as Settings → Radios → Setup asks:
// one above the other, or side by side.
func (v *logView) entryLines() fyne.CanvasObject {
	if len(v.lines) == 1 {
		return v.lines[0].content
	}
	if v.st.Settings.SO2R.Layout == config.LayoutSide {
		// Line 2 has the column titles over it, as line 1 has the log's;
		// line 1 is moved down as far, to stay level with it.
		head := newLogRow(v.cols)
		for i, c := range v.cols {
			head.set(i, c.Title, theme.Color(theme.ColorNamePrimary), false, true)
		}
		level := canvas.NewRectangle(color.Transparent)
		level.SetMinSize(fyne.NewSize(0, head.MinSize().Height))
		return container.NewHBox(container.NewVBox(level, v.lines[0].content), widget.NewSeparator(),
			container.NewVBox(v.indented(head), v.lines[1].content))
	}
	return container.New(lineRows{}, v.lines[0].content, v.lines[1].content)
}

// lineRows stacks rows without the padding between them. With trim, a
// row after the first (the CW and check lines of an entry line) also
// gives up that much of its own padding above and below its text: two
// entry lines one above the other stay close together.
type lineRows struct{ trim float32 }

// compactRows is the trim of the rows under two stacked entry lines'
// fields: their text padding but a pixel.
func compactRows() lineRows { return lineRows{trim: theme.InnerPadding() - 1} }

func (r lineRows) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	first := true
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
		if !first {
			s.Height -= 2 * r.trim
		}
		first = false
	}
	return s
}

func (r lineRows) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	var y float32
	first := true
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		top := y
		if !first {
			top -= r.trim // the row keeps its height: only its padding overlaps
		}
		o.Move(fyne.NewPos(0, top))
		o.Resize(fyne.NewSize(size.Width, h))
		y = top + h
		if !first {
			y -= r.trim
		}
		first = false
	}
}
