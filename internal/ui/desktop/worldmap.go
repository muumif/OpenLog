package desktop

import (
	"context"
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/worldmap"
)

// worldMapPanel is the world map: the gray line
// over the earth centred on the station, the home station, the station in
// the entry line and the stations that spotted us, with a bar giving the
// entry's call, bearing, country and distance. Once the entry's station is
// located the map zooms to show it and home together ("Zoom to worked
// station", on by default; Zoom in / out apply while it is off or no
// station is located). It is redrawn every minute,
// when the window is resized and when the call changes; the options are in
// its context menu (right click) and the mouse wheel zooms. There is no
// "Copy as image": Fyne's clipboard holds only text.
type worldMapPanel struct {
	v       *logView
	view    *mapView
	bar     *widget.Label
	content fyne.CanvasObject
	radio2  string           // radio 2's band, for spotters on the station's bands
	gen     int              // drops renders overtaken by newer ones
	located string           // call and exchange grid of the partner
	partner *app.Location    // the entry's station, nil until located
	pic     worldmap.Picture // the picture on show, also part way through a move
	anim    int              // stops a move overtaken by a newer one
}

func newWorldMapPanel(v *logView) *worldMapPanel {
	p := &worldMapPanel{v: v, bar: widget.NewLabel("")}
	p.bar.TextStyle.Monospace = true
	p.bar.Truncation = fyne.TextTruncateEllipsis
	p.view = newMapView(p)
	p.content = newMenuArea(container.NewBorder(nil, p.bar, nil, nil, p.view), func(ev *fyne.PointEvent) { v.popMenu(p.menu(), ev) })
	return p
}

func (p *worldMapPanel) isOpen() bool {
	w := p.v.wm.byID[winWorldMap]
	return w != nil && w.win != nil
}

// follow locates the station in the entry line (exchange grid, QRZ.com /
// HamQTH, else its country) once typing pauses, then redraws.
func (p *worldMapPanel) follow(e app.Entry) {
	call, grid := strings.ToUpper(strings.TrimSpace(e.Call)), app.ExchangeGrid(e)
	key := call + " " + grid
	if key == p.located || !p.isOpen() {
		return
	}
	p.located = key
	p.v.later("worldmap-locate", func() {
		if p.located != key {
			return
		}
		p.v.u.runTask(func() {
			var l *app.Location
			if call != "" {
				loc := p.v.st.Locate(context.Background(), call, grid)
				l = &loc
			}
			fyne.Do(func() {
				if p.located == key {
					p.partner = l
					p.refresh()
				}
			})
		})
	})
}

// opened draws the map for the call already in the entry line.
func (p *worldMapPanel) opened() {
	p.located = "-"
	p.follow(p.v.entry.entry())
	p.refresh()
}

// barText is the info bar: the entry's call, bearing, country and
// distance, or the home station while no call is typed.
func barText(home app.Location, partner *app.Location) string {
	where := func(l app.Location) string {
		if l.Grid != "" {
			return fmt.Sprintf("%s (%s)", l.Grid, l.Source)
		}
		return "country"
	}
	if partner == nil {
		if !home.OK {
			return home.Call + "  home station not located"
		}
		return fmt.Sprintf("%s  home  %s  %s", home.Call, home.Country, where(home))
	}
	if !partner.OK {
		return partner.Call + "  unknown country"
	}
	return fmt.Sprintf("%s  Az %.0f°  %s  %s km  %s", partner.Call, partner.Bearing, partner.Country,
		thousands(int64(partner.Km+0.5)), where(*partner))
}

// refresh redraws the map in the background at the view's size in device
// pixels; nothing is drawn while the window is closed.
func (p *worldMapPanel) refresh() {
	if !p.isOpen() {
		return
	}
	size := p.view.Size()
	if size.Width < 8 || size.Height < 8 {
		return // not laid out yet; the first layout redraws
	}
	scale := p.v.u.Window.Canvas().Scale()
	px := image.Pt(int(size.Width*scale), int(size.Height*scale))
	cfg := p.v.u.Manager.Settings().WorldMap
	bands := [2]string{p.v.lines[0].band.Text, p.radio2}
	partner := p.partner
	p.gen++
	gen := p.gen
	p.v.u.runTask(func() {
		ctx := context.Background()
		img := p.v.st.WorldMap(ctx, px, time.Now().UTC(), cfg, bands, partner)
		text := barText(p.v.st.Home(ctx), partner)
		fyne.Do(func() {
			if gen == p.gen {
				p.moveTo(img, cfg.Projection)
				p.bar.SetText(text)
			}
		})
	})
}

// A change of view (zoom, fitting to a station) is shown as a move of
// mapMoveTime, a picture every mapMoveStep. Progress follows the clock, so
// a slow machine shows fewer pictures rather than a longer move; it also
// advances at least 1/mapMoveFrames per picture, so the move always ends.
const (
	mapMoveTime   = 250 * time.Millisecond
	mapMoveStep   = 16 * time.Millisecond
	mapMoveFrames = 15
)

// moveTo shows a new picture. When it shows another part of the earth than
// the picture on show, the map moves there smoothly (worldmap.Between,
// eased out) instead of jumping; a picture of the same part, such as the
// minute's gray line update, replaces it at once.
func (p *worldMapPanel) moveTo(to worldmap.Picture, projection string) {
	p.anim++
	from := p.pic
	if from.Image == nil || from.Same(to) || from.Image.Bounds() != to.Image.Bounds() {
		p.showPicture(to, projection)
		return
	}
	id, start := p.anim, time.Now()
	var step func(i int)
	step = func(i int) {
		p.v.u.runAfter(mapMoveStep, func() {
			t := math.Min(1, math.Max(float64(i)/mapMoveFrames, float64(time.Since(start))/float64(mapMoveTime)))
			pic, ok := worldmap.Between(from, to, 1-math.Pow(1-t, 3))
			last := t >= 1 || !ok
			if last {
				pic = to
			}
			fyne.Do(func() {
				if id != p.anim {
					return
				}
				p.showPicture(pic, projection)
				if !last {
					step(i + 1)
				}
			})
		})
	}
	step(1)
}

// showPicture puts a picture in the view.
func (p *worldMapPanel) showPicture(pic worldmap.Picture, projection string) {
	p.pic = pic
	p.view.show(pic.Image, projection)
}

// change applies a context menu choice, saves it and redraws.
func (p *worldMapPanel) change(f func(*config.WorldMap)) {
	if err := p.v.u.Manager.UpdateSettings(func(s *config.Settings) { f(&s.WorldMap) }); err != nil {
		p.v.u.showError(err)
	}
	p.refresh()
	p.v.entry.focusCall()
}

// menu is the map's context menu, with check marks for the current
// options.
func (p *worldMapPanel) menu() *fyne.Menu {
	cfg := p.v.u.Manager.Settings().WorldMap
	opt := func(label string, on bool, f func(*config.WorldMap)) *fyne.MenuItem {
		it := fyne.NewMenuItem(label, func() { p.change(f) })
		it.Checked = on
		return it
	}
	sub := func(label string, items ...*fyne.MenuItem) *fyne.MenuItem {
		it := fyne.NewMenuItem(label, nil)
		it.ChildMenu = fyne.NewMenu("", items...)
		return it
	}
	twilight := func(t worldmap.Twilight) func(*config.WorldMap) {
		return func(c *config.WorldMap) { c.Twilight = string(t) }
	}
	spotters := func(s string) func(*config.WorldMap) { return func(c *config.WorldMap) { c.Spotters = s } }
	projection := func(pr worldmap.Projection) func(*config.WorldMap) {
		return func(c *config.WorldMap) { c.Projection = string(pr) }
	}
	zoom := func(f float64) func(*config.WorldMap) {
		return func(c *config.WorldMap) { c.Zoom = worldmap.ClampZoom(c.Zoom * f) }
	}
	azimuthal := cfg.Projection == string(worldmap.Azimuthal)
	return fyne.NewMenu("",
		sub("Day and night",
			opt("Shade the night side", cfg.GrayLine, func(c *config.WorldMap) { c.GrayLine = !c.GrayLine }),
			opt("Day/night line only", cfg.TerminatorOnly, func(c *config.WorldMap) { c.TerminatorOnly = !c.TerminatorOnly }),
			sub("Twilight",
				opt("Civil (sun 6° down)", cfg.Twilight == string(worldmap.Civil), twilight(worldmap.Civil)),
				opt("Nautical (sun 12° down)", cfg.Twilight != string(worldmap.Civil), twilight(worldmap.Nautical))),
			opt("Ionospheric gray line (D to F layer)", cfg.DFLayer, func(c *config.WorldMap) { c.DFLayer = !c.DFLayer })),
		sub("Display spotters",
			opt("None", cfg.Spotters == config.SpottersNone, spotters(config.SpottersNone)),
			opt("On station's band(s)", cfg.Spotters == config.SpottersBand, spotters(config.SpottersBand)),
			opt("On all bands", cfg.Spotters == config.SpottersAll, spotters(config.SpottersAll))),
		sub("Projection",
			opt("Mercator", !azimuthal, projection(worldmap.Mercator)),
			opt("Azimuthal", azimuthal, projection(worldmap.Azimuthal))),
		fyne.NewMenuItemSeparator(),
		opt("Country prefixes", cfg.Prefixes, func(c *config.WorldMap) { c.Prefixes = !c.Prefixes }),
		fyne.NewMenuItemSeparator(),
		opt("Zoom to worked station", cfg.FitStation, func(c *config.WorldMap) { c.FitStation = !c.FitStation }),
		fyne.NewMenuItem("Zoom in", func() { p.change(zoom(worldmap.ZoomStep)) }),
		fyne.NewMenuItem("Zoom out", func() { p.change(zoom(1 / worldmap.ZoomStep)) }),
	)
}

// wheel zooms by 5 % per step of the mouse wheel; bursts
// of scroll events are drawn once.
func (p *worldMapPanel) wheel(dy float32) {
	if dy == 0 {
		return
	}
	step := 1 + worldmap.WheelStep
	if dy < 0 {
		step = 1 - worldmap.WheelStep
	}
	if err := p.v.u.Manager.UpdateSettings(func(s *config.Settings) {
		s.WorldMap.Zoom = worldmap.ClampZoom(s.WorldMap.Zoom * step)
	}); err != nil {
		p.v.u.showError(err)
	}
	p.v.later("worldmap", p.refresh)
}

// mapView shows the rendered map: stretched to the window for Mercator,
// a centred circle for azimuthal.
type mapView struct {
	widget.BaseWidget
	p    *worldMapPanel
	img  *canvas.Image
	size fyne.Size // last laid-out size
}

func newMapView(p *worldMapPanel) *mapView {
	m := &mapView{p: p, img: canvas.NewImageFromImage(nil)}
	m.img.FillMode = canvas.ImageFillStretch
	m.ExtendBaseWidget(m)
	return m
}

// show puts a rendered map in the view.
func (m *mapView) show(img image.Image, projection string) {
	m.img.Image = img
	m.img.FillMode = canvas.ImageFillStretch
	if projection == string(worldmap.Azimuthal) {
		m.img.FillMode = canvas.ImageFillContain
	}
	m.img.Refresh()
}

// TappedSecondary opens the map's context menu.
func (m *mapView) TappedSecondary(ev *fyne.PointEvent) {
	m.p.v.popMenu(m.p.menu(), ev)
}

// Scrolled zooms with the mouse wheel.
func (m *mapView) Scrolled(ev *fyne.ScrollEvent) { m.p.wheel(ev.Scrolled.DY) }

func (m *mapView) CreateRenderer() fyne.WidgetRenderer { return &mapRenderer{m} }

type mapRenderer struct{ m *mapView }

// Layout redraws the map (once resizing pauses) when the size changes.
func (r *mapRenderer) Layout(size fyne.Size) {
	r.m.img.Resize(size)
	if size != r.m.size {
		r.m.size = size
		r.m.p.v.later("worldmap", r.m.p.refresh)
	}
}

func (r *mapRenderer) MinSize() fyne.Size           { return fyne.NewSize(160, 80) }
func (r *mapRenderer) Refresh()                     { canvas.Refresh(r.m) }
func (r *mapRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.m.img} }
func (r *mapRenderer) Destroy()                     {}
