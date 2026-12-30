package desktop

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/scoring"
)

// Check window colours: calls not in
// the log in white, calls needed on this band/mode in lime, dupes in dark
// red, on a steel blue background. Calls in the log use the bold font.
var (
	checkBackground = color.NRGBA{0x46, 0x82, 0xb4, 0xff}
	checkColors     = map[app.CallStatus]color.Color{
		app.CallNotWorked: color.White,
		app.CallNeeded:    color.NRGBA{0x00, 0xff, 0x00, 0xff},
		app.CallDupe:      color.NRGBA{0x8b, 0x00, 0x00, 0xff},
	}
)

// tapCell is a text cell of the check windows, on an optional background
// and padded by pad; tapping it calls onTap when set.
type tapCell struct {
	widget.BaseWidget
	bg    *canvas.Rectangle // nil for none
	text  *canvas.Text
	pad   fyne.Layout
	onTap func()
	popup func(*fyne.PointEvent) // the cell's right-click menu, nil for none
}

func newTapCell(text *canvas.Text, bg *canvas.Rectangle, pad fyne.Layout, tap func()) *tapCell {
	c := &tapCell{bg: bg, text: text, pad: pad, onTap: tap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *tapCell) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}

// TappedSecondary opens the cell's menu.
func (c *tapCell) TappedSecondary(ev *fyne.PointEvent) {
	if c.popup != nil {
		c.popup(ev)
	}
}

func (c *tapCell) CreateRenderer() fyne.WidgetRenderer {
	var o fyne.CanvasObject = container.New(c.pad, c.text)
	if c.bg != nil {
		o = container.NewStack(c.bg, o)
	}
	return widget.NewSimpleRenderer(o)
}

// newCallCell is a callsign in a check window, coloured by its status;
// tapping it puts the call in the entry line.
func newCallCell(call string, st app.CallStatus, tap func()) *tapCell {
	t := canvas.NewText(call, checkColors[st])
	t.TextStyle = fyne.TextStyle{Monospace: true, Bold: st != app.CallNotWorked}
	return newTapCell(t, nil, layout.NewCustomPaddedLayout(1, 1, theme.Padding(), 0), tap)
}

// callFlow lays callsigns out like the check windows: fixed-width
// columns, as many as fit the window, in tight rows.
type callFlow struct {
	cell  fyne.Size
	width float32 // width at the last layout, for MinSize
}

func newCallFlow() *callFlow {
	t := canvas.NewText("WWWWWWWWWW", color.White) // ten characters, the longest usual call
	t.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	s := t.MinSize()
	return &callFlow{cell: fyne.NewSize(s.Width+2*theme.Padding(), s.Height+2)}
}

func (l *callFlow) columns(width float32) int { return max(1, int(width/l.cell.Width)) }

func (l *callFlow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	l.width = size.Width
	n := l.columns(size.Width)
	for i, o := range objs {
		o.Move(fyne.NewPos(float32(i%n)*l.cell.Width, float32(i/n)*l.cell.Height))
		o.Resize(l.cell)
	}
}

func (l *callFlow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	width := l.width
	if width == 0 {
		width = 3 * l.cell.Width
	}
	n := l.columns(width)
	return fyne.NewSize(l.cell.Width, float32((len(objs)+n-1)/n)*l.cell.Height)
}

// textTable lays text out in rows of a fixed number of columns, each as
// wide as its widest cell and each row as tall as the text: a compact
// table like the summary.
type textTable struct{ cols int }

const textTableGap = 14

func (l textTable) measure(objs []fyne.CanvasObject) (widths []float32, rowH float32) {
	widths = make([]float32, l.cols)
	for i, o := range objs {
		s := o.MinSize()
		widths[i%l.cols] = max(widths[i%l.cols], s.Width)
		rowH = max(rowH, s.Height)
	}
	return widths, rowH + 2
}

func (l textTable) Layout(objs []fyne.CanvasObject, _ fyne.Size) {
	widths, rowH := l.measure(objs)
	x, pad := float32(0), theme.Padding()
	for i, o := range objs {
		c := i % l.cols
		if c == 0 {
			x = pad
		}
		o.Move(fyne.NewPos(x, pad+float32(i/l.cols)*rowH))
		o.Resize(fyne.NewSize(widths[c], rowH))
		x += widths[c] + textTableGap
	}
}

func (l textTable) MinSize(objs []fyne.CanvasObject) fyne.Size {
	widths, rowH := l.measure(objs)
	w := 2 * theme.Padding()
	for _, cw := range widths {
		w += cw + textTableGap
	}
	rows := (len(objs) + l.cols - 1) / l.cols
	return fyne.NewSize(w, float32(rows)*rowH+2*theme.Padding())
}

// callGrid makes a coloured cell per callsign.
// callGridLimit is the most calls a check window shows.
const callGridLimit = app.InLogLimit

func callGrid(v *logView, calls []string, status map[string]app.CallStatus) []fyne.CanvasObject {
	if len(calls) > callGridLimit {
		calls = calls[:callGridLimit]
	}
	out := make([]fyne.CanvasObject, 0, len(calls))
	for _, c := range calls {
		cell := newCallCell(c, status[c], func() {
			v.entry.call.SetText(c)
			v.entry.focusCall()
		})
		cell.popup = func(ev *fyne.PointEvent) { v.popMenu(fyne.NewMenu("", v.callItems(c)...), ev) }
		out = append(out, cell)
	}
	return out
}

// ---- check partials / check N+1 ----

// checkPanel is one check window: coloured callsigns on a steel blue
// background.
type checkPanel struct {
	v       *logView
	grid    *fyne.Container
	scroll  *container.Scroll
	content fyne.CanvasObject
	drawn   string // the calls and colours shown, to skip drawing them again
}

func newCheckPanel(v *logView) *checkPanel {
	p := &checkPanel{v: v, grid: container.New(newCallFlow())}
	p.scroll = container.NewVScroll(p.grid)
	p.content = container.NewStack(canvas.NewRectangle(checkBackground), p.scroll)
	return p
}

func (p *checkPanel) show(calls []string, status map[string]app.CallStatus) {
	var b strings.Builder
	for i, c := range calls {
		if i == callGridLimit {
			break
		}
		fmt.Fprintf(&b, "%s=%d ", c, status[c])
	}
	if b.String() == p.drawn {
		return // the same calls in the same colours
	}
	p.drawn = b.String()
	p.grid.Objects = callGrid(p.v, calls, status)
	p.scroll.Refresh() // re-lay out from the scroll down: the grid's height changed
}

// partialCalls lists the log's matches first, then the Super Check
// Partial ones, without repeats.
func partialCalls(r app.CheckResult) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{r.InLog, r.Partials} {
		for _, c := range list {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// ---- summary ----

type summaryPanel struct {
	v       *logView
	grid    *fyne.Container
	content fyne.CanvasObject
}

func newSummaryPanel(v *logView) *summaryPanel {
	p := &summaryPanel{v: v, grid: container.New(textTable{cols: 1})}
	p.content = container.NewScroll(container.NewVBox(p.grid))
	return p
}

func (p *summaryPanel) refresh() {
	sum := p.v.ses.Summary()
	head := append(append([]string{"", "QSOs", "Dupes"}, sum.MultNames...), "Points", "Avg")
	text := func(s string, col color.Color, bold bool) fyne.CanvasObject {
		t := canvas.NewText(s, col)
		t.Alignment = fyne.TextAlignTrailing
		t.TextStyle = fyne.TextStyle{Monospace: true, Bold: bold}
		return t
	}
	fg, primary := theme.Color(theme.ColorNameForeground), theme.Color(theme.ColorNamePrimary)
	cells := []fyne.CanvasObject{}
	for _, h := range head {
		cells = append(cells, text(h, primary, true))
	}
	rows := append(sum.Rows, sum.Total)
	cur := ""
	if n := p.v.entry.curPeriod; n > 0 {
		cur = scoring.PeriodLabel(n)
	}
	for i, r := range rows {
		current := cur != "" && (r.Key == cur || strings.HasPrefix(r.Key, cur+" "))
		vals := []string{r.Key, fmt.Sprint(r.QSOs), fmt.Sprint(r.Dupes)}
		for _, m := range r.Mults {
			vals = append(vals, fmt.Sprintf("%.0f", m))
		}
		vals = append(vals, fmt.Sprintf("%.0f", r.Points), fmt.Sprintf("%.2f", r.AveragePoints()))
		col := fg
		if current {
			col = primary // the period now running
		}
		for _, s := range vals {
			cells = append(cells, text(s, col, i == len(rows)-1 || current))
		}
	}
	p.grid.Layout = textTable{cols: len(head)}
	p.grid.Objects = cells
	p.content.Refresh()
	p.v.setScore(sum.Score)
}

// ---- rate ----

type ratePanel struct {
	v       *logView
	box     *fyne.Container
	content fyne.CanvasObject
}

func newRatePanel(v *logView) *ratePanel {
	p := &ratePanel{v: v, box: container.NewVBox()}
	p.content = container.NewScroll(p.box)
	return p
}

// refresh redraws the caption / value lines with a separator before
// each group. The values are right-aligned by leading spaces in monospace
// (Fyne does not measure trailing spaces, so captions are not padded).
func (p *ratePanel) refresh() {
	if w := p.v.wm.byID[winRate]; w == nil || w.win == nil {
		return
	}
	rows := p.v.ses.Rate(time.Now().UTC()).Rows()
	width := 0
	for _, r := range rows {
		width = max(width, len(r.Label)+len(r.Value)+1)
	}
	fg := theme.Color(theme.ColorNameForeground)
	p.box.Objects = nil
	for i, r := range rows {
		if r.Group && i > 0 {
			p.box.Add(widget.NewSeparator())
		}
		label := canvas.NewText(r.Label, fg)
		value := canvas.NewText(strings.Repeat(" ", width-len(r.Label)-len(r.Value))+r.Value, fg)
		label.TextStyle = fyne.TextStyle{Monospace: true}
		value.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
		p.box.Add(container.NewHBox(label, value))
	}
	p.content.Refresh()
}

// ---- multipliers (worked DXCC / zones / custom lists) ----

type multsPanel struct {
	v       *logView
	box     *fyne.Container
	scroll  *container.Scroll
	open    map[int]bool // the lists the operator opened, by position
	started bool         // the first list opens on the first refresh
	content fyne.CanvasObject
}

func newMultsPanel(v *logView) *multsPanel {
	p := &multsPanel{v: v, box: container.NewVBox(), open: map[int]bool{}}
	p.scroll = container.NewVScroll(p.box)
	p.content = newMenuArea(p.scroll, p.showMenu)
	return p
}

// refresh rebuilds the lists, keeping those the operator opened; the
// first one starts open. Each list is a header that opens and closes it,
// and that opens the window's menu on a right-click.
func (p *multsPanel) refresh() {
	if !p.started {
		p.open[0], p.started = true, true
	}
	tables := p.v.ses.WorkedMults()
	p.box.Objects = nil
	for i, t := range tables {
		worked := 0
		cells := make([]fyne.CanvasObject, 0, len(t.Values))
		for _, val := range t.Values {
			c := theme.Color(theme.ColorNameSuccess) // still needed
			if len(val.Bands) > 0 {
				worked++
				c = theme.Color(theme.ColorNameForeground)
			}
			txt := canvas.NewText(val.Value, c)
			txt.TextStyle.Monospace = true
			cells = append(cells, txt)
		}
		icon := theme.MenuExpandIcon()
		if p.open[i] {
			icon = theme.MenuDropDownIcon()
		}
		head := newMenuButton(fmt.Sprintf("%s  %d/%d", t.Name, worked, len(t.Values)), icon, p.showMenu, func() {
			p.open[i] = !p.open[i]
			p.refresh()
			p.v.entry.focusCall()
		})
		head.Alignment = widget.ButtonAlignLeading
		head.Importance = widget.LowImportance
		p.box.Add(head)
		if p.open[i] {
			p.box.Add(container.NewGridWithColumns(8, cells...))
		}
	}
	p.scroll.Refresh()
}

// setAll opens or closes every list.
func (p *multsPanel) setAll(open bool) {
	for i := range p.v.ses.WorkedMults() {
		p.open[i] = open
	}
	p.refresh()
	p.v.entry.focusCall()
}

// menu is the Multipliers window's right-click menu.
func (p *multsPanel) menu() *fyne.Menu {
	return fyne.NewMenu("",
		fyne.NewMenuItem("Open all", func() { p.setAll(true) }),
		fyne.NewMenuItem("Close all", func() { p.setAll(false) }))
}

func (p *multsPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(), ev) }

// ---- band map ----

// bandmapPanel lists cluster and network spots for one band, coloured by
// what they are worth (new multiplier, needed, dupe).
type bandmapPanel struct {
	v       *logView
	line    int // the entry line it follows: 0 the focused one, 2 line 2 (Band map 2)
	band    *widget.Select
	list    *spotList
	empty   *widget.Label
	spots   []cluster.Entry
	rows    []bandmapRow // what the list shows: the spots under their mode headings
	shown   string       // the band "Current band" showed last
	content fyne.CanvasObject
}

// bandmapRow is a row of the band map: a mode heading or a spot.
type bandmapRow struct {
	title string // the heading, "" for a spot
	spot  int    // index in bandmapPanel.spots, -1 for a heading
}

// bandmapRows lists the spots, grouped by mode, with a heading before
// each group.
func bandmapRows(spots []cluster.Entry) []bandmapRow {
	var rows []bandmapRow
	for i, s := range spots {
		if i == 0 || s.Mode != spots[i-1].Mode {
			rows = append(rows, bandmapRow{title: "-------- " + cluster.SectionTitle(s.Mode) + " --------", spot: -1})
		}
		rows = append(rows, bandmapRow{spot: i})
	}
	return rows
}

// The band choices besides the contest bands.
const (
	currentBand = "Current band" // the entry line's radio's band, else its frequency's
	allBands    = "All bands"
)

// newBandmapPanel makes a band map following entry line `line`: 0 is the
// focused line, or line 1 while Band map 2 is open.
func newBandmapPanel(v *logView, line int) *bandmapPanel {
	p := &bandmapPanel{v: v, line: line}
	bands := append([]string{currentBand, allBands}, v.ses.Def.Bands()...)
	p.band = widget.NewSelect(bands, func(string) { p.refresh() })
	p.band.Selected = currentBand
	p.list = &spotList{p: p}
	p.list.Length = func() int { return len(p.rows) }
	p.list.CreateItem = func() fyne.CanvasObject { return newSpotRow(p) }
	p.list.UpdateItem = func(i widget.ListItemID, o fyne.CanvasObject) {
		row := p.rows[i]
		r := o.(*spotRow)
		r.id, r.spot = i, row.spot
		t := r.text
		if row.spot < 0 {
			t.Text, t.TextStyle.Bold = row.title, true
			t.Color = theme.Color(theme.ColorNamePlaceHolder)
			t.Refresh()
			return
		}
		s := p.spots[row.spot]
		t.Text = fmt.Sprintf("%8.1f  %-10s %s  %s", s.FreqKHz, s.Call, s.Time.UTC().Format("15:04"), s.Spotter)
		t.TextStyle.Bold = s.Status == cluster.StatusMult || s.Status == cluster.StatusOwn
		t.Color = spotColor(s.Status)
		t.Refresh()
	}
	p.list.ExtendBaseWidget(p.list)
	// Selecting a spot tunes the band map's entry line's radio and puts
	// the call in that line.
	p.list.OnSelected = func(i widget.ListItemID) {
		row := p.rows[i]
		p.list.UnselectAll()
		if row.spot >= 0 {
			v.tuneSpotOn(p.entryLine(), p.spots[row.spot])
		}
	}
	p.empty = widget.NewLabel("")
	p.empty.Wrapping = fyne.TextWrapWord
	p.empty.Importance = widget.LowImportance
	p.content = container.NewBorder(p.band, nil, nil, nil, container.NewStack(p.list, container.NewVBox(p.empty)))
	return p
}

// menu is the band map's context menu: its order, and which modes it
// shows, with check marks. A networked station's spots are filtered on
// the server.
func (p *bandmapPanel) menu() *fyne.Menu {
	order := p.v.u.Manager.BandMapSort()
	sorts := make([]*fyne.MenuItem, len(cluster.SortOrders))
	for i, o := range cluster.SortOrders {
		sorts[i] = fyne.NewMenuItem(o.Label(), func() { p.setSort(o) })
		sorts[i].Checked = o == order
	}
	sortBy := fyne.NewMenuItem("Sort by", nil)
	sortBy.ChildMenu = fyne.NewMenu("", sorts...)
	if p.v.st.Net != nil {
		it := fyne.NewMenuItem("Spot modes are chosen on the network server", nil)
		it.Disabled = true
		return fyne.NewMenu("", sortBy, fyne.NewMenuItemSeparator(), it)
	}
	hide := p.v.st.BandMap.Filter()
	items := make([]*fyne.MenuItem, 0, len(cluster.Modes)+4)
	items = append(items, sortBy, fyne.NewMenuItemSeparator())
	for _, m := range cluster.Modes {
		it := fyne.NewMenuItem("Show "+cluster.ModeLabel(m), func() {
			if slices.Contains(hide, m) {
				p.setFilter(slices.DeleteFunc(slices.Clone(hide), func(s string) bool { return s == m }))
			} else {
				p.setFilter(append(slices.Clone(hide), m))
			}
		})
		it.Checked = !slices.Contains(hide, m)
		items = append(items, it)
	}
	all := fyne.NewMenuItem("Show all modes", func() { p.setFilter(nil) })
	all.Disabled = len(hide) == 0
	return fyne.NewMenu("", append(items, fyne.NewMenuItemSeparator(), all)...)
}

// fullMenu is the band map's right-click menu: the spot's items when one
// was clicked (spot ≥ 0), the options, Clear band map and the settings.
func (p *bandmapPanel) fullMenu(spot int) *fyne.Menu {
	var first []*fyne.MenuItem
	if spot >= 0 && spot < len(p.spots) {
		s := p.spots[spot]
		first = []*fyne.MenuItem{
			fyne.NewMenuItem("Tune to spot", func() { p.v.tuneSpotOn(p.entryLine(), s) }),
			fyne.NewMenuItem("Look up callsign", func() { p.v.lookup.lookupCall(s.Call) }),
		}
	}
	clear := fyne.NewMenuItem("Clear band map", func() { p.v.clearBandmap(); p.v.entry.focusCall() })
	return joinMenus(first, p.menu().Items, []*fyne.MenuItem{clear},
		[]*fyne.MenuItem{p.v.settingsItem("Cluster settings…", "Cluster")})
}

// showMenu opens the band map menu where it was right-clicked.
func (p *bandmapPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.fullMenu(-1), ev) }

// setSort saves the band map's order and shows it.
func (p *bandmapPanel) setSort(order cluster.SortBy) {
	if err := p.v.u.Manager.SetBandMapSort(order); err != nil {
		p.v.u.showError(err)
	}
	p.refresh()
	p.v.entry.focusCall()
}

// setFilter saves the modes the band map leaves out and shows the result.
func (p *bandmapPanel) setFilter(hide []string) {
	if err := p.v.u.Manager.SetSpotFilter(hide); err != nil {
		p.v.u.showError(err)
	}
	p.refresh()
	p.v.entry.focusCall()
}

// Right-clicks in the band map. Fyne gives a click to the deepest
// widget that takes clicks or focus of any kind, and a right-click
// happens only when that widget takes it: the list's own rows and the
// list (it takes focus) do not. So the rows and the list are the band
// map's own, and open its menu.

// spotList is the band map's list: a right-click below the rows opens
// the band map menu.
type spotList struct {
	widget.List
	p *bandmapPanel
}

// TappedSecondary opens the band map menu.
func (l *spotList) TappedSecondary(ev *fyne.PointEvent) { l.p.showMenu(ev) }

// spotRow is a band map row: a click selects it (tuning to the spot), a
// right-click opens the band map menu with the spot's items. A mode
// heading takes no click and opens the menu without them.
type spotRow struct {
	widget.BaseWidget
	p    *bandmapPanel
	id   widget.ListItemID // the row
	spot int               // its spot, -1 for a heading
	text *canvas.Text
}

func newSpotRow(p *bandmapPanel) *spotRow {
	r := &spotRow{p: p, text: canvas.NewText("", color.Black)}
	r.text.TextStyle.Monospace = true
	r.ExtendBaseWidget(r)
	return r
}

// Tapped selects the row, as the list would.
func (r *spotRow) Tapped(*fyne.PointEvent) { r.p.list.Select(r.id) }

// TappedSecondary opens the band map menu with the spot's items.
func (r *spotRow) TappedSecondary(ev *fyne.PointEvent) { r.p.v.popMenu(r.p.fullMenu(r.spot), ev) }

func (r *spotRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.text) }

// spotColor is a band map spot's colour by its status: green for a new
// multiplier, grey for a dupe or one that does not count, blue for our
// own call.
func spotColor(s cluster.Status) color.Color {
	switch s {
	case cluster.StatusMult:
		return theme.Color(theme.ColorNameSuccess)
	case cluster.StatusOwn:
		return theme.Color(theme.ColorNamePrimary)
	case cluster.StatusDupe, cluster.StatusInvalid:
		return theme.Color(theme.ColorNameDisabled)
	}
	return theme.Color(theme.ColorNameForeground)
}

// tuneSpot tunes the entry line's radio to a spot and puts its call in the entry line
// (a click in the band map, Ctrl+Up / Ctrl+Down). Another station is a
// new QSO: an edit of a logged QSO ends, and the entry line is wiped as
// by Alt+W (Ctrl+Z brings it back), so no exchange of the station before
// stays.
func (v *logView) tuneSpot(s cluster.Entry) { v.tuneSpotOn(v.entry, s) }

// tuneSpotOn is tuneSpot on entry line l, which gets the keyboard.
func (v *logView) tuneSpotOn(l *entryLine, s cluster.Entry) {
	v.selectLine(l)
	l.endEdit()
	if !strings.EqualFold(strings.TrimSpace(l.call.Text), s.Call) {
		l.initialize()
	}
	if err := v.st.QSY(l.radio, s.FreqKHz, ""); err != nil && !errors.Is(err, app.ErrNoRadio) {
		v.entry.setStatus(err.Error())
	}
	l.freq.SetText(fmt.Sprintf("%.1f", s.FreqKHz))
	l.call.SetText(s.Call)
	l.focusCall()
}

// nextSpot tunes to the next spot above (up) or below the frequency, on
// its band, of a station still to work: dupes are skipped (Ctrl+Up /
// Ctrl+Down).
func (v *logView) nextSpot(up bool) {
	khz := v.entry.entry().FreqKHz
	if s, ok := v.st.BandMap.Next(khz, up, true); ok {
		v.tuneSpot(s)
		return
	}
	dir := "above"
	if !up {
		dir = "below"
	}
	v.entry.setStatus(fmt.Sprintf("no spot to work %s %.1f kHz", dir, khz))
	v.entry.focusCall()
}

// entryLine is the entry line the band map follows: line 2 for Band map
// 2; for the band map, line 1 while Band map 2 is open, else the focused
// line.
func (p *bandmapPanel) entryLine() *entryLine {
	v := p.v
	switch {
	case p.line == 2:
		return v.lineOf(2)
	case v.bandmap2 != nil && v.wm.isOpen(winBandmap2):
		return v.lineOf(1)
	}
	return v.entry
}

// moved reports whether "Current band" stands for another band than the
// one shown.
func (p *bandmapPanel) moved() bool {
	return p.band.Selected == currentBand && p.shownBand() != p.shown
}

// shownBand is the band the "Current band" choice stands for: the entry
// line's radio's, else its frequency's, else the contest's first band.
func (p *bandmapPanel) shownBand() string {
	l := p.entryLine()
	if l.radioBand != "" {
		return l.radioBand
	}
	if b, ok := band.FromKHz(l.entry().FreqKHz); ok {
		return b.Name
	}
	if bands := p.v.ses.Def.Bands(); len(bands) > 0 {
		return bands[0]
	}
	return ""
}

func (p *bandmapPanel) refresh() {
	b := p.band.Selected
	switch b {
	case allBands:
		p.spots = p.v.st.BandMap.All()
	case currentBand, "":
		b = p.shownBand()
		p.shown = b
		fallthrough
	default:
		p.spots = p.v.st.BandMap.Band(b, cluster.ByFrequency)
	}
	cluster.Sort(p.spots, p.v.u.Manager.BandMapSort())
	cluster.GroupByMode(p.spots)
	p.rows = bandmapRows(p.spots)
	p.list.Refresh()
	switch {
	case len(p.spots) > 0:
		p.empty.Hide()
	case len(p.v.st.BandMap.All()) == 0 && p.v.st.Net == nil && len(p.v.st.BandMap.Filter()) > 0 && p.v.st.ClusterConnected():
		p.empty.SetText("No spots in the modes shown. Right-click to choose the modes.")
		p.empty.Show()
	case len(p.v.st.BandMap.All()) == 0 && p.v.st.Net != nil:
		p.empty.SetText("No spots yet. Spots come from the network server's DX clusters.")
		p.empty.Show()
	case len(p.v.st.BandMap.All()) == 0:
		p.empty.SetText("No spots yet. Connect to a DX cluster (Spots → Connect to cluster).")
		p.empty.Show()
	default:
		p.empty.SetText(fmt.Sprintf("No spots on %s m. Choose All bands to see the others.", b))
		p.empty.Show()
	}
}

// refreshBandmaps shows the spots again in the band map, and in Band map
// 2 while it is open.
func (v *logView) refreshBandmaps() {
	v.bandmap.refresh()
	if v.bandmap2 != nil && v.wm.isOpen(winBandmap2) {
		v.bandmap2.refresh()
	}
}

// followBand shows the band of the entry line a band map follows, when
// it moved: its radio changed band, or the keyboard went to the other
// line.
func (v *logView) followBand() {
	if v.bandmap.moved() {
		v.bandmap.refresh()
	}
	if v.bandmap2 != nil && v.wm.isOpen(winBandmap2) && v.bandmap2.moved() {
		v.bandmap2.refresh()
	}
}

// bandmapOpened redraws both band maps when Band map 2 opens or closes:
// the band map follows line 1 while it is open.
func (v *logView) bandmapOpened() {
	v.bandmap.refresh()
	if v.wm.isOpen(winBandmap2) {
		v.bandmap2.refresh()
	}
}

// ---- DX cluster ----

// clusterPanel is the DX cluster window: a searchable list of the
// built-in nodes (like the contest search), connect / disconnect, the
// node's output and a command line.
type clusterPanel struct {
	v        *logView
	search   *widget.Entry
	list     *menuList
	nodes    []cluster.Node
	shown    []cluster.Node
	selected string // node name, or host:port typed in the search box
	state    *widget.Label
	cmd      *widget.Entry
	output   *LineOutput
	lines    []string
	content  fyne.CanvasObject
}

const clusterLines = 300

func newClusterPanel(v *logView) *clusterPanel {
	p := &clusterPanel{v: v}
	p.nodes = cluster.Nodes
	p.search = widget.NewEntry()
	p.search.SetPlaceHolder("Search cluster nodes, or type host:port")
	p.search.OnChanged = p.filter
	p.search.OnSubmitted = func(string) { p.connect(p.selected) }
	// The node rows and the list open the window's menu on a right-click,
	// a row's with "Connect to" it first.
	p.list = &menuList{popup: p.showMenu}
	p.list.Length = func() int { return len(p.shown) }
	p.list.CreateItem = func() fyne.CanvasObject { return newMenuRow() }
	p.list.UpdateItem = func(i widget.ListItemID, o fyne.CanvasObject) {
		n := p.shown[i]
		r := o.(*menuRow)
		r.label.SetText(fmt.Sprintf("%s  —  %s:%d", n.Name, n.Host, n.Port))
		r.tap = func() { p.list.Select(i) }
		r.popup = func(ev *fyne.PointEvent) { p.v.popMenu(p.menu(n.Name), ev) }
	}
	p.list.ExtendBaseWidget(p.list)
	p.list.OnSelected = func(i widget.ListItemID) { p.selected = p.shown[i].Name }
	connect := newMenuButton("Connect", nil, p.showMenu, func() { p.connect(p.selected) })
	connect.Importance = widget.HighImportance
	disconnect := newMenuButton("Disconnect", nil, p.showMenu, p.disconnect)
	p.state = widget.NewLabel("Not connected")

	p.output = NewLineOutput()
	p.cmd = widget.NewEntry()
	p.cmd.SetPlaceHolder("cluster command, e.g. SH/DX")
	p.cmd.OnSubmitted = func(line string) {
		if err := v.st.SendCluster(line); err != nil {
			v.entry.setStatus(err.Error())
			return
		}
		p.cmd.SetText("")
	}
	if v.st.Net != nil {
		// On a network server the server connects to the clusters: the
		// window shows them, their feed, and sends commands there.
		p.cmd.SetPlaceHolder("command for the server's cluster, e.g. SH/DX")
		p.content = newMenuArea(container.NewBorder(p.state, p.cmd, nil, nil, p.output), p.showMenu)
		p.netState()
		return p
	}
	top := container.NewBorder(nil, nil, nil, container.NewHBox(connect, disconnect), p.search)
	split := container.NewVSplit(p.list, p.output)
	split.Offset = 0.35
	p.content = newMenuArea(container.NewBorder(container.NewVBox(top, p.state), p.cmd, nil, nil, split), p.showMenu)
	p.filter("")
	if def := v.u.Manager.Settings().Cluster.Node; def != "" {
		p.selected = def
		p.state.SetText("Not connected · default node " + def)
	}
	return p
}

// netState shows the network server's cluster connections, on a server.
func (p *clusterPanel) netState() {
	if via := p.v.st.ClusterVia(); via != "" {
		p.state.SetText(via)
	}
}

// filter shows the nodes whose name or host contains every search word;
// a host:port typed in the box is connected to directly.
func (p *clusterPanel) filter(q string) {
	words := strings.Fields(strings.ToLower(q))
	p.shown = p.shown[:0]
	for _, n := range p.nodes {
		hay := strings.ToLower(n.Name + " " + n.Host)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			p.shown = append(p.shown, n)
		}
	}
	p.list.Refresh()
	p.list.UnselectAll()
	switch {
	case strings.Contains(q, ":"):
		p.selected = strings.TrimSpace(q)
	case len(p.shown) > 0 && q != "":
		p.list.Select(0)
	}
}

// connect opens a cluster node in the background.
func (p *clusterPanel) connect(node string) {
	v := p.v
	if node == "" {
		v.entry.setStatus("choose a cluster node (or set a default in Settings → Cluster…)")
		return
	}
	p.state.SetText("Connecting to " + node + "…")
	v.u.runTask(func() {
		err := v.st.ConnectCluster(node)
		fyne.Do(func() {
			if err != nil {
				v.entry.setStatus("cluster: " + err.Error())
				p.state.SetText("Not connected · " + err.Error())
			} else {
				v.entry.setStatus("cluster connected to " + node)
				p.state.SetText("Connected to " + node)
				v.wm.show(winCluster) // the node's output is shown there
			}
		})
	})
}

// menu is the Cluster window's right-click menu; node is the node row
// right-clicked, "" for none.
func (p *clusterPanel) menu(node string) *fyne.Menu {
	clear := fyne.NewMenuItem("Clear output", func() {
		p.lines = nil
		p.refresh()
		p.v.entry.focusCall()
	})
	settings := []*fyne.MenuItem{p.v.settingsItem("Cluster settings…", "Cluster")}
	if p.v.st.Net != nil { // the server connects to the clusters
		return joinMenus([]*fyne.MenuItem{clear}, settings)
	}
	var first []*fyne.MenuItem
	if node != "" {
		first = []*fyne.MenuItem{fyne.NewMenuItem("Connect to "+node, func() { p.connect(node) })}
	}
	target := p.selected
	if target == "" {
		target = p.v.u.Manager.Settings().Cluster.Node
	}
	connect := fyne.NewMenuItem("Connect", func() { p.connect(target) })
	connect.Disabled = target == ""
	return joinMenus(first, []*fyne.MenuItem{connect, fyne.NewMenuItem("Disconnect", p.disconnect), clear}, settings)
}

func (p *clusterPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(""), ev) }

func (p *clusterPanel) disconnect() {
	p.v.st.DisconnectCluster()
	p.v.entry.setStatus("cluster disconnected")
	p.state.SetText("Not connected")
}

// append keeps a line of the node's output. The window shows it with the
// next refresh: a skimmer feed sends far more lines than redraws are worth.
func (p *clusterPanel) append(line string) {
	p.lines = append(p.lines, line)
	if len(p.lines) > clusterLines {
		p.lines = p.lines[len(p.lines)-clusterLines:]
	}
	if p.v.wm.isOpen(winCluster) {
		p.v.later("cluster", p.refresh)
	}
}

// refresh shows the lines kept.
func (p *clusterPanel) refresh() { p.output.SetLines(p.lines) }
