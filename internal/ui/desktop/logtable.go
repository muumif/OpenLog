package desktop

import (
	"image/color"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/qso"
)

// logTable is the log: QSOs in time order in the entry line's columns,
// without grid lines. It is docked above the entry line and
// shows only the last few QSOs (log_fields.lines); older ones scroll.
type logTable struct {
	v       *logView
	list    *widget.List
	rows    []*qso.QSO
	lines   int            // rows on show; fewer QSOs are bottom-aligned
	step    float32        // height of one row including spacing
	cursor  int            // id of the QSO being edited, highlighted; 0 for none
	az      map[int]string // beam headings by QSO id, for the Az. column
	content fyne.CanvasObject
}

func newLogTable(v *logView, lines int) *logTable {
	t := &logTable{v: v, az: map[int]string{}, lines: max(1, lines)}
	header := newLogRow(v.cols)
	for i, c := range v.cols {
		header.set(i, c.Title, theme.Color(theme.ColorNamePrimary), false, true)
	}
	t.list = widget.NewList(
		func() int { return len(t.rows) + t.blank() },
		func() fyne.CanvasObject { return newLogRow(v.cols) },
		t.update,
	)
	t.list.HideSeparators = true
	// Clicking a QSO edits it in the entry line, like moving there with Up.
	t.list.OnSelected = func(id widget.ListItemID) {
		t.list.UnselectAll()
		if i := id - t.blank(); i >= 0 && i < len(t.rows) {
			v.entry.beginEdit(t.rows[i])
		} else {
			v.entry.focusCall()
		}
	}
	rowH, pad := header.MinSize().Height, theme.Padding()
	t.step = rowH + pad
	height := float32(t.lines)*rowH + float32(t.lines-1)*pad
	t.content = container.NewVBox(header, widget.NewSeparator(), container.New(&fixedHeight{height}, t.list))
	return t
}

// fixedHeight gives its content a set height and the width it is given.
type fixedHeight struct{ height float32 }

func (l *fixedHeight) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (l *fixedHeight) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, l.height) }

func (t *logTable) refresh() {
	t.rows = t.v.ses.QSOs()
	t.list.Refresh()
	if t.cursor == 0 {
		t.list.ScrollToBottom()
	}
}

// highlight marks the QSO being edited (0 for none) and scrolls to it.
func (t *logTable) highlight(id int) {
	t.cursor = id
	t.list.Refresh()
	if id == 0 {
		t.list.ScrollToBottom()
		return
	}
	if i := indexOfQSO(t.rows, id); i < len(t.rows) {
		t.list.ScrollTo(i + t.blank())
	}
}

// scrollRows moves the view n QSOs up (negative) or down (Up / Down keys).
func (t *logTable) scrollRows(n int) {
	t.list.ScrollToOffset(max(0, t.list.GetScrollOffset()+float32(n)*t.step))
}

// scrollPages moves the view n pages (PgUp / PgDn, with Ctrl five pages).
func (t *logTable) scrollPages(n int) { t.scrollRows(n * t.lines) }

// blank is the number of empty rows above the first QSO, so the newest
// QSO always sits directly above the entry line.
func (t *logTable) blank() int { return max(0, t.lines-len(t.rows)) }

func (t *logTable) update(id widget.ListItemID, o fyne.CanvasObject) {
	row := o.(*logRow)
	id -= t.blank()
	if id < 0 || id >= len(t.rows) {
		row.onDouble, row.onSecondary = nil, nil
		row.setHighlight(false)
		for i := range t.v.cols {
			row.set(i, "", theme.Color(theme.ColorNameForeground), false, false)
		}
		return
	}
	q := t.rows[id]
	row.onDouble = func() { t.v.editQSO(q) }
	row.onSecondary = func(ev *fyne.PointEvent) { t.v.showRowMenu(q, ev) }
	row.setHighlight(q.ID == t.cursor)
	for i, c := range t.v.cols {
		text, mult := cellText(c, q, t.heading)
		switch {
		case q.Calc.Dupe:
			row.set(i, text, theme.Color(theme.ColorNameError), true, false)
		case q.Calc.Invalid || q.XQSO:
			row.set(i, text, theme.Color(theme.ColorNameDisabled), false, false)
		case mult:
			row.set(i, text, theme.Color(theme.ColorNameSuccess), false, true)
		default:
			row.set(i, text, theme.Color(theme.ColorNameForeground), false, false)
		}
	}
}

// heading returns the beam heading to a logged call, computed once.
func (t *logTable) heading(q *qso.QSO) string {
	if h, ok := t.az[q.ID]; ok {
		return h
	}
	h := ""
	if deg, _, _, ok := t.v.ses.Bearing(q.Call); ok {
		h = strconv.Itoa(int(deg + 0.5))
	}
	t.az[q.ID] = h
	return h
}

// logRow is one log line (or the header): a monospace text per column,
// inset like the entry fields below; double-clicking edits the QSO and
// a right-click opens its menu.
type logRow struct {
	widget.BaseWidget
	texts       []*canvas.Text
	bg          *canvas.Rectangle // highlight of the QSO being edited
	box         *fyne.Container
	onDouble    func()
	onSecondary func(*fyne.PointEvent)
}

func newLogRow(cols []column) *logRow {
	r := &logRow{}
	cells := make([]fyne.CanvasObject, len(cols))
	pad := theme.Padding() / 2
	for i := range cols {
		t := canvas.NewText("", theme.Color(theme.ColorNameForeground))
		t.TextStyle.Monospace = true
		r.texts = append(r.texts, t)
		cells[i] = container.New(layout.NewCustomPaddedLayout(pad, pad, theme.InnerPadding(), 0), t)
	}
	r.bg = canvas.NewRectangle(color.Transparent)
	r.box = container.NewStack(r.bg, container.New(columnLayout{cols}, cells...))
	r.ExtendBaseWidget(r)
	return r
}

func (r *logRow) setHighlight(on bool) {
	r.bg.FillColor = color.Transparent
	if on {
		r.bg.FillColor = theme.Color(theme.ColorNameSelection)
	}
	r.bg.Refresh()
}

func (r *logRow) set(i int, text string, col color.Color, struck, bold bool) {
	t := r.texts[i]
	t.Text, t.Color = text, col
	t.TextStyle.Strikethrough, t.TextStyle.Bold = struck, bold
	t.Refresh()
}

func (r *logRow) DoubleTapped(*fyne.PointEvent) {
	if r.onDouble != nil {
		r.onDouble()
	}
}

// TappedSecondary opens the QSO's menu.
func (r *logRow) TappedSecondary(ev *fyne.PointEvent) {
	if r.onSecondary != nil {
		r.onSecondary(ev)
	}
}

func (r *logRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.box) }

// showRowMenu opens a log row's right-click menu.
func (v *logView) showRowMenu(q *qso.QSO, ev *fyne.PointEvent) {
	widget.ShowPopUpMenuAtPosition(v.rowMenu(q), v.u.Window.Canvas(), ev.AbsolutePosition)
}

// rowMenu is a log row's menu: edit the QSO and, when the recorder was
// running, play it back.
func (v *logView) rowMenu(q *qso.QSO) *fyne.Menu {
	items := []*fyne.MenuItem{fyne.NewMenuItem("Edit QSO…", func() { v.editQSO(q) })}
	if q.RecFile > 0 {
		items = append(items, fyne.NewMenuItem("Play recording", func() {
			if err := v.st.PlayRecording(*q); err != nil {
				v.entry.setStatus(err.Error())
			}
			v.entry.focusCall()
		}))
	}
	return fyne.NewMenu("", items...)
}
