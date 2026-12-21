package desktop

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/nathabonfim59/fyneline"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/stats"
)

// statsPanel is the statistics, in one window with tabs: the statistics
// chart (a metric by hour, all bands or per band, by time or overall),
// continents, operators and beam headings. Charts use fyneline.
type statsPanel struct {
	v                            *logView
	metric, bands, mode, display *widget.Select
	hourly, continents           *fyne.Container
	operators, azimuth           *fyne.Container
	tabs                         *container.AppTabs
	content                      fyne.CanvasObject
	geo                          map[string]geoInfo // heading and distance per call
}

type geoInfo struct {
	bearing, km float64
	ok          bool
}

// Choices of the statistics chart that are not bands or modes.
const (
	byBandChoice  = "All bands, by band"
	allModes      = "All modes"
	displayByTime = "Per hour"
	displayTotal  = "Running total"
)

// The statistics tabs, also opened from View → Statistics.
const (
	tabStatistics = "Activity"
	tabContinents = "Continents"
	tabOperators  = "Operators"
	tabAzimuth    = "Beam headings"
)

// seriesColors are the chart colours, bright on the dark theme. A band
// always gets the same colour; the first is orange.
var seriesColors = []color.Color{
	rgb(0xff, 0x9f, 0x43), rgb(0x4d, 0xa8, 0xff), rgb(0x5c, 0xe0, 0x7a), rgb(0xff, 0x6b, 0x6b),
	rgb(0xff, 0xd9, 0x3d), rgb(0xe7, 0x7f, 0xff), rgb(0x3a, 0xd6, 0xd6), rgb(0xa7, 0x8b, 0xfa),
	rgb(0xb6, 0xe3, 0x5a), rgb(0xff, 0x8f, 0xc7), rgb(0x2b, 0xb3, 0x9b), rgb(0xc0, 0xc8, 0xd4),
}

// bandColors give every contest band its own colour in all charts.
var bandColors = map[string]color.Color{
	"160": rgb(0xff, 0x6b, 0x6b), "80": rgb(0xe7, 0x7f, 0xff), "60": rgb(0xff, 0x8f, 0xc7),
	"40": rgb(0x4d, 0xa8, 0xff), "30": rgb(0xa7, 0x8b, 0xfa), "20": rgb(0x5c, 0xe0, 0x7a),
	"17": rgb(0xb6, 0xe3, 0x5a), "15": rgb(0xff, 0xd9, 0x3d), "12": rgb(0x2b, 0xb3, 0x9b),
	"10": rgb(0x3a, 0xd6, 0xd6), "6": rgb(0xf4, 0xa2, 0x61), "2": rgb(0xc0, 0xc8, 0xd4),
}

// bandColor is a band's fixed chart colour; "All bands" is orange.
func bandColor(name string) color.Color {
	if c, ok := bandColors[name]; ok {
		return c
	}
	for i, b := range band.All {
		if b.Name == name {
			return seriesColors[1+i%(len(seriesColors)-1)]
		}
	}
	return seriesColors[0]
}

func newStatsPanel(v *logView) *statsPanel {
	p := &statsPanel{v: v, geo: map[string]geoInfo{}}
	refresh := func(string) { p.refresh() }
	p.metric = widget.NewSelect(stats.MetricNames, refresh)
	p.metric.Selected = stats.MetricNames[stats.QSOsWithDupes]
	p.bands = widget.NewSelect(append([]string{stats.AllBands, byBandChoice}, v.ses.Def.Bands()...), refresh)
	p.bands.Selected = byBandChoice
	p.mode = widget.NewSelect(append([]string{allModes}, v.ses.Def.Modes()...), refresh)
	p.mode.Selected = allModes
	p.display = widget.NewSelect([]string{displayByTime, displayTotal}, refresh)
	p.display.Selected = displayByTime
	controls := container.NewGridWithColumns(4, p.metric, p.bands, p.mode, p.display)

	p.hourly = container.NewStack()
	p.continents = container.NewStack()
	p.operators = container.NewStack()
	p.azimuth = container.NewStack()
	p.tabs = container.NewAppTabs(
		container.NewTabItem(tabStatistics, container.NewBorder(controls, nil, nil, nil, p.hourly)),
		container.NewTabItem(tabContinents, p.continents),
		container.NewTabItem(tabOperators, p.operators),
		container.NewTabItem(tabAzimuth, p.azimuth),
	)
	p.tabs.OnSelected = func(*container.TabItem) { p.refresh() }
	p.content = newMenuArea(p.tabs, p.showMenu)
	return p
}

// menu is the Statistics window's right-click menu: its tabs, the one on
// show checked.
func (p *statsPanel) menu() *fyne.Menu {
	var items []*fyne.MenuItem
	for _, t := range p.tabs.Items {
		it := fyne.NewMenuItem(t.Text, func() { p.open(t.Text); p.v.entry.focusCall() })
		it.Checked = p.tabs.Selected() == t
		items = append(items, it)
	}
	return fyne.NewMenu("", items...)
}

func (p *statsPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(), ev) }

// open shows the statistics window on a tab.
func (p *statsPanel) open(tab string) {
	p.v.wm.show(winStats)
	for _, t := range p.tabs.Items {
		if t.Text == tab {
			p.tabs.Select(t)
		}
	}
	p.refresh()
}

// refresh redraws the visible tab; nothing is computed while the window
// is closed.
func (p *statsPanel) refresh() {
	if w := p.v.wm.byID[winStats]; w == nil || w.win == nil || p.tabs.Selected() == nil {
		return
	}
	qsos := p.v.ses.QSOs()
	switch p.tabs.Selected().Text {
	case tabStatistics:
		p.showHourly(qsos)
	case tabContinents:
		p.showContinents(qsos)
	case tabOperators:
		p.showOperators(qsos)
	case tabAzimuth:
		p.showAzimuth(qsos)
	}
}

// geoOf returns a QSO's beam heading and distance, looked up once per call.
func (p *statsPanel) geoOf(q *qso.QSO) geoInfo {
	if g, ok := p.geo[q.Call]; ok {
		return g
	}
	deg, km, _, ok := p.v.ses.Bearing(q.Call)
	g := geoInfo{bearing: deg, km: km, ok: ok}
	p.geo[q.Call] = g
	return g
}

func noData() fyne.CanvasObject {
	l := widget.NewLabelWithStyle("No QSOs yet", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	l.Importance = widget.LowImportance
	return container.NewCenter(l)
}

// legend shows series colours and names under a chart.
func legend(names []string, colorOf func(int) color.Color) fyne.CanvasObject {
	var items []fyne.CanvasObject
	for i, n := range names {
		sw := canvas.NewRectangle(colorOf(i))
		sw.SetMinSize(fyne.NewSize(12, 12))
		sw.CornerRadius = 2
		items = append(items, container.NewCenter(sw), widget.NewLabel(n))
	}
	return container.NewCenter(container.NewHBox(items...))
}

// hourRow is one hour of the statistics chart.
type hourRow struct {
	label  string
	at     time.Time
	values []float64
}

func (p *statsPanel) showHourly(qsos []*qso.QSO) {
	m := stats.QSOsWithDupes
	for i, n := range stats.MetricNames {
		if n == p.metric.Selected {
			m = stats.Metric(i)
		}
	}
	var f stats.Filter
	byBand := p.bands.Selected == byBandChoice
	if !byBand && p.bands.Selected != stats.AllBands {
		f.Band = p.bands.Selected
	}
	if p.mode.Selected != allModes {
		f.Mode = p.mode.Selected
	}
	overall := p.display.Selected == displayTotal
	src := stats.Sources{
		Distance: func(q *qso.QSO) (float64, bool) { g := p.geoOf(q); return g.km, g.ok },
		ScoreAt:  p.v.ses.ScoreAt,
	}
	c := stats.HourlyChart(qsos, m, f, byBand, overall, src)
	if len(c.Hours) == 0 {
		p.hourly.Objects = []fyne.CanvasObject{noData()}
		p.hourly.Refresh()
		return
	}
	multiDay := c.Hours[0].YearDay() != c.Hours[len(c.Hours)-1].YearDay()
	rows := make([]hourRow, len(c.Hours))
	for i, h := range c.Hours {
		label := h.Format("15")
		if multiDay {
			label = h.Format("2/15")
		}
		rows[i] = hourRow{label: label, at: h, values: c.Values[i]}
	}
	colorOf := func(i int) color.Color {
		if c.Series[i] == stats.AllBands {
			return seriesColors[0]
		}
		return bandColor(c.Series[i])
	}
	valueAxis := fyneline.NewNumericAxis().WithFormatter(func(v float64) string {
		if m == stats.AvgPoints || m == stats.AvgKm {
			return strconv.FormatFloat(v, 'f', 1, 64)
		}
		return strconv.FormatFloat(v, 'f', 0, 64)
	})
	var chart fyne.CanvasObject
	if overall {
		var series []fyneline.AreaSeries[hourRow]
		for i, name := range c.Series {
			series = append(series, fyneline.NewAreaSeries(name, func(r hourRow) float64 { return r.values[i] }).WithFill(colorOf(i)))
		}
		chart = fyneline.NewAreaChart(rows, fyneline.TimeAccessor(func(r hourRow) time.Time { return r.at }), series...).
			SetSeriesLayout(fyneline.SeriesStack).
			SetCurve(fyneline.CurveMonotoneX).
			SetXAxis(fyneline.NewTimeAxis("15:04", time.UTC)).
			SetYAxis(valueAxis)
	} else {
		var series []fyneline.BarSeries[hourRow]
		for i, name := range c.Series {
			series = append(series, fyneline.NewBarSeries(name, func(r hourRow) float64 { return r.values[i] }).WithFill(colorOf(i)))
		}
		chart = fyneline.NewBarChart(rows, func(r hourRow) string { return r.label }, series...).
			SetSeriesLayout(fyneline.SeriesStack).
			SetBandPadding(0.25).
			SetValueAxis(valueAxis)
	}
	title := widget.NewLabelWithStyle(fmt.Sprintf("%s · %s · %s", m, p.bands.Selected, p.display.Selected),
		fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	title.Importance = widget.HighImportance
	p.hourly.Objects = []fyne.CanvasObject{container.NewBorder(title, legend(c.Series, colorOf), nil, nil, chart)}
	p.hourly.Refresh()
}

type contRow struct {
	name  string
	count int
	share float64
}

func (p *statsPanel) showContinents(qsos []*qso.QSO) {
	counts := stats.Continents(qsos)
	var rows []contRow
	total := 0
	for c, n := range counts {
		if c != "" {
			rows = append(rows, contRow{name: c, count: n})
			total += n
		}
	}
	if total == 0 {
		p.continents.Objects = []fyne.CanvasObject{noData()}
		p.continents.Refresh()
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].count > rows[j].count })
	var names []string
	for i := range rows {
		rows[i].share = 100 * float64(rows[i].count) / float64(total)
		names = append(names, fmt.Sprintf("%s %d", rows[i].name, rows[i].count))
	}
	chart := fyneline.NewArcChart(rows,
		func(r contRow) int { return r.count },
		func(r contRow) string { return fmt.Sprintf("%s [%.1f%%]", r.name, r.share) }, // pie labels
	).
		SetInnerRadius(0.45).
		SetPadAngle(1.5).
		SetLabels(true).
		SetStyle(func(_ contRow, i int) fyneline.ArcStyle {
			return fyneline.ArcStyle{Fill: fyneline.FillStyle{Color: seriesColors[i%len(seriesColors)], Opacity: 1}}
		})
	p.continents.Objects = []fyne.CanvasObject{container.NewBorder(nil,
		legend(names, func(i int) color.Color { return seriesColors[i%len(seriesColors)] }), nil, nil, chart)}
	p.continents.Refresh()
}

func (p *statsPanel) showOperators(qsos []*qso.QSO) {
	ops := stats.ByOperatorBand(qsos)
	if len(ops) == 0 {
		p.operators.Objects = []fyne.CanvasObject{noData()}
		p.operators.Refresh()
		return
	}
	var bands []string
	seen := map[string]bool{}
	for _, o := range ops {
		for b := range o.Bands {
			if !seen[b] {
				seen[b] = true
				bands = append(bands, b)
			}
		}
	}
	stats.SortBands(bands)
	var series []fyneline.BarSeries[stats.OperatorBands]
	for _, b := range bands {
		series = append(series, fyneline.NewBarSeries(b+" m", func(o stats.OperatorBands) int { return o.Bands[b] }).WithFill(bandColor(b)))
	}
	operatorName := func(o stats.OperatorBands) string {
		if o.Operator == "" {
			return "(none)"
		}
		return o.Operator
	}
	chart := fyneline.NewBarChart(ops, operatorName, series...).
		SetSeriesLayout(fyneline.SeriesStack).
		SetOrientation(fyneline.BarHorizontal).
		SetBandPadding(0.3)

	// The text table: operator, QSOs per band, total.
	fg, head := theme.Color(theme.ColorNameForeground), theme.Color(theme.ColorNamePrimary)
	cell := func(s string, c color.Color, bold bool) fyne.CanvasObject {
		t := canvas.NewText(s, c)
		t.Alignment = fyne.TextAlignTrailing
		t.TextStyle = fyne.TextStyle{Monospace: true, Bold: bold}
		return t
	}
	cells := []fyne.CanvasObject{cell("OPERATOR", head, true)}
	for _, b := range bands {
		cells = append(cells, cell(b, head, true))
	}
	cells = append(cells, cell("QSOs", head, true))
	for _, o := range ops {
		cells = append(cells, cell(operatorName(o), fg, true))
		for _, b := range bands {
			cells = append(cells, cell(strconv.Itoa(o.Bands[b]), fg, false))
		}
		cells = append(cells, cell(strconv.Itoa(o.Total), fg, true))
	}
	table := container.New(textTable{cols: len(bands) + 2}, cells...)
	names := make([]string, len(bands))
	for i, b := range bands {
		names[i] = b + " m"
	}
	p.operators.Objects = []fyne.CanvasObject{container.NewBorder(nil,
		container.NewVBox(legend(names, func(i int) color.Color { return bandColor(bands[i]) }), table), nil, nil, chart)}
	p.operators.Refresh()
}

func (p *statsPanel) showAzimuth(qsos []*qso.QSO) {
	sectors := stats.AzimuthSectors(qsos, 10, func(q *qso.QSO) (float64, bool) { g := p.geoOf(q); return g.bearing, g.ok })
	total := 0
	for _, n := range sectors {
		total += n
	}
	if total == 0 {
		p.azimuth.Objects = []fyne.CanvasObject{noData()}
	} else {
		p.azimuth.Objects = []fyne.CanvasObject{newAzimuthRose(sectors)}
	}
	p.azimuth.Refresh()
}

// azimuthRose is the azimuth statistics: QSOs per 10° of beam heading
// drawn around a compass, north up (fyneline has no polar chart).
type azimuthRose struct {
	widget.BaseWidget
	sectors []int
}

func newAzimuthRose(sectors []int) *azimuthRose {
	r := &azimuthRose{sectors: sectors}
	r.ExtendBaseWidget(r)
	return r
}

func (r *azimuthRose) CreateRenderer() fyne.WidgetRenderer {
	return &roseRenderer{rose: r}
}

type roseRenderer struct {
	rose    *azimuthRose
	objects []fyne.CanvasObject
}

func (rr *roseRenderer) Layout(size fyne.Size) {
	r := rr.rose
	cx, cy := size.Width/2, size.Height/2
	radius := min(cx, cy) - 28
	if radius < 20 {
		rr.objects = nil
		return
	}
	grid := theme.Color(theme.ColorNameSeparator)
	label := theme.Color(theme.ColorNamePlaceHolder)
	at := func(deg, dist float64) fyne.Position {
		a := (deg - 90) * math.Pi / 180
		return fyne.NewPos(cx+float32(math.Cos(a)*dist), cy+float32(math.Sin(a)*dist))
	}
	var objs []fyne.CanvasObject
	for _, f := range []float32{0.25, 0.5, 0.75, 1} {
		c := canvas.NewCircle(color.Transparent)
		c.StrokeColor, c.StrokeWidth = grid, 1
		c.Move(fyne.NewPos(cx-radius*f, cy-radius*f))
		c.Resize(fyne.NewSize(2*radius*f, 2*radius*f))
		objs = append(objs, c)
	}
	for deg := 0; deg < 360; deg += 30 {
		l := canvas.NewLine(grid)
		l.Position1, l.Position2 = fyne.NewPos(cx, cy), at(float64(deg), float64(radius))
		objs = append(objs, l)
		t := canvas.NewText(strconv.Itoa(deg), label)
		t.TextSize = theme.CaptionTextSize()
		ts := t.MinSize()
		pos := at(float64(deg), float64(radius)+14)
		t.Move(fyne.NewPos(pos.X-ts.Width/2, pos.Y-ts.Height/2))
		objs = append(objs, t)
	}
	maxN := 1
	for _, n := range r.sectors {
		maxN = max(maxN, n)
	}
	width := 360.0 / float64(len(r.sectors))
	fill := seriesColors[0]
	// One wedge per sector, drawn as fanned lines, and the outline.
	var outline []fyne.Position
	for i, n := range r.sectors {
		dist := float64(radius) * float64(n) / float64(maxN)
		mid := float64(i)*width + width/2
		outline = append(outline, at(mid, dist))
		for d := -width / 2; d <= width/2; d += 1.5 {
			l := canvas.NewLine(withAlpha(fill, 0x70))
			l.StrokeWidth = 2.5
			l.Position1, l.Position2 = fyne.NewPos(cx, cy), at(mid+d, dist)
			objs = append(objs, l)
		}
	}
	for i := range outline {
		l := canvas.NewLine(fill)
		l.StrokeWidth = 2
		l.Position1, l.Position2 = outline[i], outline[(i+1)%len(outline)]
		objs = append(objs, l)
	}
	t := canvas.NewText(fmt.Sprintf("max %d QSOs per 10°", maxN), label)
	t.TextSize = theme.CaptionTextSize()
	t.Move(fyne.NewPos(4, size.Height-t.MinSize().Height-2))
	rr.objects = append(objs, t)
}

func withAlpha(c color.Color, a uint8) color.Color {
	r, g, b, _ := c.RGBA()
	return color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), a}
}

func (rr *roseRenderer) MinSize() fyne.Size           { return fyne.NewSize(240, 240) }
func (rr *roseRenderer) Refresh()                     { rr.Layout(rr.rose.Size()); canvas.Refresh(rr.rose) }
func (rr *roseRenderer) Objects() []fyne.CanvasObject { return rr.objects }
func (rr *roseRenderer) Destroy()                     {}
