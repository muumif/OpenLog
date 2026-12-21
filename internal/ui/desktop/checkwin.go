package desktop

import (
	"fmt"
	"image/color"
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
	if w := p.v.wm.byID[winCheckCall]; w == nil || w.win == nil {
		return
	}
	g := p.v.ses.CheckCall(e)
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
	if w := p.v.wm.byID[winCheckMults]; w == nil || w.win == nil {
		return
	}
	mi := p.v.ses.CheckMults(e)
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
