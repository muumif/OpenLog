package desktop

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/qso"
)

// The Check callsign and Check multipliers windows share the check
// partials look: white on steel blue,
// the entry's band or period on a darker blue, the DXCC information line
// on a lighter one.
var (
	checkGridBack    = checkBackground // steel blue, as Check partials
	checkGridText    = color.Color(color.White)
	checkCurrentBack = rgb(0x1f, 0x4e, 0x86)
	checkInfoBack    = rgb(0x5a, 0x92, 0xc0)
)

// newGridCell is one cell of a check window grid; tapping a worked cell
// (tap set) opens that QSO in the entry line.
func newGridCell(s string, bg, fg color.Color, bold bool, tap func()) *tapCell {
	t := canvas.NewText(s, fg)
	t.TextStyle = fyne.TextStyle{Monospace: true, Bold: bold}
	t.Alignment = fyne.TextAlignCenter
	return newTapCell(t, canvas.NewRectangle(bg), layout.NewCustomPaddedLayout(2, 2, 2, 2), tap)
}

// gridRows lays out a header and rows of equal-width cells; the first
// column holds the row names.
func gridRows(header []string, rows [][]fyne.CanvasObject) fyne.CanvasObject {
	cols := len(header)
	cells := make([]fyne.CanvasObject, 0, cols*(len(rows)+1))
	for _, h := range header {
		cells = append(cells, newGridCell(h, checkGridBack, checkGridText, true, nil))
	}
	for _, r := range rows {
		cells = append(cells, r...)
	}
	return container.New(layout.NewGridLayoutWithColumns(cols), cells...)
}

// qsoCell shows when a QSO was made, highlighted when it is the entry's
// band or period; tapping it edits the QSO, a right-click opens its menu.
func (v *logView) qsoCell(q *qso.QSO, current bool) fyne.CanvasObject {
	bg, fg := color.Color(checkGridBack), checkGridText
	if current {
		bg = checkCurrentBack
	}
	if q == nil {
		return newGridCell("", bg, fg, false, nil)
	}
	cell := newGridCell(q.Time.UTC().Format("15:04"), bg, fg, true, func() { v.entry.beginEdit(q) })
	cell.popup = func(ev *fyne.PointEvent) { v.popMenu(v.rowMenu(q), ev) }
	return cell
}

// ---- Check callsign ----

type checkCallPanel struct {
	v       *logView
	body    *fyne.Container
	content fyne.CanvasObject
	drawn   string // gridKey of the grid shown, to skip drawing it again
}

func newCheckCallPanel(v *logView) *checkCallPanel {
	p := &checkCallPanel{v: v, body: container.NewStack()}
	p.content = container.NewStack(canvas.NewRectangle(checkGridBack), container.NewVScroll(p.body))
	return p
}

// show lays out where the entry call is in the log: rows are mode
// groups, columns bands or (ES-LL-KV and other per-period contests)
// periods, and a cell shows when the QSO was made.
func (p *checkCallPanel) show(e app.Entry) {
	if p.isOpen() {
		p.draw(p.v.ses.CheckCall(e))
	}
}

// isOpen reports whether the window is open (only then is it filled).
func (p *checkCallPanel) isOpen() bool {
	w := p.v.wm.byID[winCheckCall]
	return w != nil && w.win != nil
}

// draw shows a grid from CheckCall, unless it is the one shown.
func (p *checkCallPanel) draw(g app.CallGrid) {
	key := gridKey(g)
	if key == p.drawn {
		return
	}
	p.drawn = key
	header := append([]string{g.Call}, g.Columns...)
	if g.Call == "" {
		header[0] = ""
	}
	var rows [][]fyne.CanvasObject
	for _, r := range g.Rows {
		row := []fyne.CanvasObject{newGridCell(r, checkGridBack, checkGridText, true, nil)}
		for _, c := range g.Columns {
			row = append(row, p.v.qsoCell(g.Cell(r, c), r == g.Row && c == g.Column && g.Call != ""))
		}
		rows = append(rows, row)
	}
	p.body.Objects = []fyne.CanvasObject{container.NewVBox(gridRows(header, rows))}
	p.body.Refresh()
}

// ---- Check multipliers ----

type checkMultsPanel struct {
	v       *logView
	body    *fyne.Container
	content fyne.CanvasObject
	drawn   string // multsKey of what is shown, to skip drawing it again
}

func newCheckMultsPanel(v *logView) *checkMultsPanel {
	p := &checkMultsPanel{v: v, body: container.NewStack()}
	p.content = container.NewStack(canvas.NewRectangle(checkGridBack), container.NewVScroll(p.body))
	return p
}

// show lists the entry call's multipliers with when each was worked in
// its counting scope (band, period, mode…), then the DXCC information:
// short and long path headings, sunrise and sunset there.
func (p *checkMultsPanel) show(e app.Entry) {
	if p.isOpen() {
		p.draw(p.v.ses.CheckMults(e))
	}
}

// isOpen reports whether the window is open (only then is it filled).
func (p *checkMultsPanel) isOpen() bool {
	w := p.v.wm.byID[winCheckMults]
	return w != nil && w.win != nil
}

// draw shows the multipliers from CheckMults, unless they are shown.
func (p *checkMultsPanel) draw(mi app.MultInfo) {
	key := multsKey(mi)
	if key == p.drawn {
		return
	}
	p.drawn = key
	var parts []fyne.CanvasObject
	var lastCols string
	var rows [][]fyne.CanvasObject
	var header []string
	flush := func() {
		if rows != nil {
			parts = append(parts, gridRows(header, rows))
		}
		rows = nil
	}
	for _, m := range mi.Mults {
		if cols := strings.Join(m.Columns, ","); cols != lastCols {
			flush() // a new header when the counting scope differs
			lastCols = cols
			header = []string{""}
			for _, c := range m.Columns {
				if c == "" {
					c = "All"
				}
				header = append(header, c)
			}
		}
		row := []fyne.CanvasObject{newGridCell(m.Name+" "+m.Value, checkGridBack, checkGridText, true, nil)}
		for _, c := range m.Columns {
			row = append(row, p.v.qsoCell(m.Worked[c], c == m.Current))
		}
		rows = append(rows, row)
	}
	flush()
	if mi.Country != "" {
		var details []string
		if mi.Located {
			details = append(details, fmt.Sprintf("Az: %.0f", mi.Bearing), fmt.Sprintf("Lp: %.0f", mi.LongPath))
		}
		if mi.SunKnown {
			details = append(details, "SR: "+mi.Sunrise.Format("1504")+"z", "SS: "+mi.Sunset.Format("1504")+"z")
		}
		var lines []fyne.CanvasObject
		for _, l := range []string{mi.Country, strings.Join(details, "   ")} {
			if l != "" {
				t := canvas.NewText(l, checkGridText)
				t.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
				lines = append(lines, t)
			}
		}
		parts = append(parts, container.NewStack(canvas.NewRectangle(checkInfoBack),
			container.New(layout.NewCustomPaddedLayout(3, 3, theme.Padding(), theme.Padding()), container.NewVBox(lines...))))
	}
	p.body.Objects = []fyne.CanvasObject{container.NewVBox(parts...)}
	p.body.Refresh()
}

// qsoKey is what a check window cell shows of a QSO and opens: a QSO
// edited since keeps its id but not its time.
func qsoKey(q *qso.QSO) string {
	if q == nil {
		return "-"
	}
	return strconv.Itoa(q.ID) + "@" + q.Time.UTC().Format("150405")
}

// gridKey identifies what the Check callsign window draws for a grid.
func gridKey(g app.CallGrid) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%q|%q", g.Call, g.Row, g.Column, g.Rows, g.Columns)
	for _, r := range g.Rows {
		for _, c := range g.Columns {
			b.WriteString(" " + qsoKey(g.Cell(r, c)))
		}
	}
	return b.String()
}

// multsKey identifies what the Check multipliers window draws.
func multsKey(mi app.MultInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%t %.0f %.0f|%t %s %s|", mi.Country, mi.Located, mi.Bearing, mi.LongPath,
		mi.SunKnown, mi.Sunrise.Format("1504"), mi.Sunset.Format("1504"))
	for _, m := range mi.Mults {
		fmt.Fprintf(&b, "%s %s %s %q", m.Name, m.Value, m.Current, m.Columns)
		for _, c := range m.Columns {
			b.WriteString(" " + qsoKey(m.Worked[c]))
		}
		b.WriteString("|")
	}
	return b.String()
}
