package desktop

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"

	"github.com/muumif/openlog/internal/logstore"
)

// The log and entry line are the fixed background of the main window and
// the other panels are inner windows above it that can be moved, resized,
// closed and reopened. A window keeps the size it was given: content
// that outgrows it (a long name in Station info) scrolls inside it. Only a
// default placement is made big enough, as the window opens, for what it
// shows then. Layouts are kept per log in the formlayout table
// under form ids from layoutFormBase, so other rows in the same table
// are left alone.
const layoutFormBase = 9000

// Window ids, also used by the View menu and toolbar.
const (
	winPartials   = "partials"
	winNPlusOne   = "nplusone"
	winSummary    = "summary"
	winRate       = "rate"
	winBandmap    = "bandmap"
	winMults      = "mults"
	winCluster    = "cluster"
	winNetwork    = "network"
	winLookup     = "lookup"
	winStats      = "statistics"
	winCheckCall  = "checkcall"
	winCheckMults = "checkmults"
	winWorldMap   = "worldmap"
	winSolar      = "solar"
	winRecorder   = "recorder"
	winBandmap2   = "bandmap2" // with two entry lines: line 2's band
)

// rect is a window placement as fractions of the window area.
type rect struct{ x, y, w, h float32 }

// panelWindow is one inner window and its placement while closed.
type panelWindow struct {
	id, title string
	formID    int
	content   fyne.CanvasObject
	closable  bool
	open      bool
	place     rect // default placement
	pos       fyne.Position
	size      fyne.Size
	placed    bool // pos/size hold a real placement (restored or used)
	fit       bool // the placement is a default one: grow it to the content when opened
	win       *container.InnerWindow
	menu      *fyne.MenuItem // View menu item showing the open state
	restore   *placement     // placement before maximising
	onOpen    func()         // called when the window opens, e.g. to redraw
	onClose   func()         // called when it closes
}

type placement struct {
	pos  fyne.Position
	size fyne.Size
}

// windowManager arranges the windows of one logging view over the fixed
// log background.
type windowManager struct {
	v       *logView
	area    *fyne.Container // background first, then the open windows bottom to top
	windows []*panelWindow
	byID    map[string]*panelWindow
	size    fyne.Size // area size once laid out
	content fyne.CanvasObject
}

func newWindowManager(v *logView, background fyne.CanvasObject) *windowManager {
	wm := &windowManager{v: v, byID: map[string]*panelWindow{}}
	wm.area = container.New(&areaLayout{onSize: wm.arrange}, background)
	wm.content = wm.area
	return wm
}

// add registers a window; formID keeps its saved layout stable, open says
// whether it shows by default.
func (wm *windowManager) add(id, title string, formID int, content fyne.CanvasObject, place rect, open bool) {
	p := &panelWindow{id: id, title: title, formID: layoutFormBase + formID,
		content: content, place: place, open: open, closable: true}
	wm.windows = append(wm.windows, p)
	wm.byID[id] = p
}

// arrange places the windows the first time the area has a size: from
// the layout saved in the log, else the default arrangement.
func (wm *windowManager) arrange(size fyne.Size) {
	first := wm.size.IsZero()
	wm.size = size
	if !first {
		return
	}
	wm.restoreSaved()
	for _, p := range wm.windows {
		if p.open {
			wm.attach(p)
		}
	}
}

// defaultPlace converts a panel's default placement to the area size.
// A window that would reach down over the log block at the bottom left
// (taller or wider with two entry lines) ends above it.
func (wm *windowManager) defaultPlace(p *panelWindow) {
	s := wm.size
	p.pos = fyne.NewPos(p.place.x*s.Width, p.place.y*s.Height)
	p.size = fyne.NewSize(p.place.w*s.Width, p.place.h*s.Height)
	p.placed, p.fit = true, true
	if b := wm.v.logBlock; b != nil {
		block := b.MinSize()
		free := s.Height - block.Height // the top of the log block
		if p.pos.X < block.Width && p.pos.Y < free && p.pos.Y+p.size.Height > free {
			p.size.Height = free - p.pos.Y
		}
	}
}

// fitSize is the smallest size of p's window that shows its content
// whole, as it is now; the window itself only needs room for its title
// bar, the content scrolling in it.
func fitSize(p *panelWindow) fyne.Size {
	body := p.win.Content.Objects[0]
	p.win.Content.Objects[0] = p.content
	min := p.win.MinSize()
	p.win.Content.Objects[0] = body
	return min
}

// sizeWindow gives p's open window its placement, grown to fit the
// content when the placement is a default one.
func sizeWindow(p *panelWindow) {
	size := p.size
	if p.fit {
		size = size.Max(fitSize(p))
		p.fit = false
	}
	p.win.Move(p.pos)
	p.win.Resize(size)
}

// attach creates the inner window for an open panel.
func (wm *windowManager) attach(p *panelWindow) {
	if !p.placed {
		wm.defaultPlace(p)
	}
	w := container.NewInnerWindow(p.title, container.NewScroll(p.content))
	w.CloseIntercept = func() {
		if p.closable {
			wm.hide(p.id)
		}
	}
	w.OnMinimized = w.CloseIntercept
	w.OnMaximized = func() { wm.toggleMaximized(p) }
	w.OnTappedBar = func() { wm.raise(w) }
	w.OnDragged = func(ev *fyne.DragEvent) {
		// Follow the pointer while it stays inside the window area.
		rel := ev.AbsolutePosition.Subtract(fyne.CurrentApp().Driver().AbsolutePositionForObject(wm.area))
		if rel.X < 0 || rel.Y < 0 || rel.X > wm.size.Width || rel.Y > wm.size.Height {
			return
		}
		w.Move(w.Position().Add(ev.Dragged))
	}
	w.OnResized = func(ev *fyne.DragEvent) {
		min, size := w.MinSize(), w.Size().Add(ev.Dragged)
		w.Resize(fyne.NewSize(max(min.Width, size.Width), max(min.Height, size.Height)))
	}
	p.win, p.open = w, true
	sizeWindow(p)
	wm.area.Add(w)
	wm.raise(w)
	wm.syncMenu(p)
	if p.onOpen != nil {
		p.onOpen()
	}
}

// raise brings a window above the others and marks it active.
func (wm *windowManager) raise(w *container.InnerWindow) {
	objs := wm.area.Objects[:1] // the log background stays at the bottom
	for _, o := range wm.area.Objects[1:] {
		if o != w {
			objs = append(objs, o)
		}
	}
	wm.area.Objects = append(objs, w)
	for _, o := range wm.area.Objects[1:] {
		o.(*container.InnerWindow).SetActive(o == w)
	}
	wm.area.Refresh()
}

// show opens a window if needed and raises it.
func (wm *windowManager) show(id string) {
	p := wm.byID[id]
	if p == nil {
		return
	}
	if p.win == nil {
		if wm.size.IsZero() {
			p.open = true // arrange() opens it
			return
		}
		wm.attach(p)
	}
	wm.raise(p.win)
}

// hide closes a window, keeping its placement for when it reopens.
func (wm *windowManager) hide(id string) {
	p := wm.byID[id]
	if p == nil || p.win == nil || !p.closable {
		return
	}
	p.pos, p.size = p.win.Position(), p.win.Size()
	wm.area.Remove(p.win)
	p.win, p.open = nil, false
	wm.syncMenu(p)
	if p.onClose != nil {
		p.onClose()
	}
	wm.v.entry.focusCall()
}

// isOpen reports whether a window is on screen.
func (wm *windowManager) isOpen(id string) bool {
	p := wm.byID[id]
	return p != nil && p.win != nil
}

// toggle opens a closed window or closes an open one (View menu).
func (wm *windowManager) toggle(id string) {
	if p := wm.byID[id]; p != nil && p.win != nil && p.closable {
		wm.hide(id)
		return
	}
	wm.show(id)
}

// toggleMaximized fills the area with a window, or puts it back.
func (wm *windowManager) toggleMaximized(p *panelWindow) {
	if p.win == nil {
		return
	}
	if p.restore == nil {
		p.restore = &placement{p.win.Position(), p.win.Size()}
		p.win.Move(fyne.NewPos(0, 0))
		p.win.Resize(wm.size)
		p.win.SetMaximized(true)
		wm.raise(p.win)
		return
	}
	p.win.Move(p.restore.pos)
	p.win.Resize(p.restore.size)
	p.win.SetMaximized(false)
	p.restore = nil
}

// resetPositions puts every window back to the default arrangement
// (View → Reset window positions).
func (wm *windowManager) resetPositions() {
	if wm.size.IsZero() {
		return
	}
	for _, p := range wm.windows {
		wm.defaultPlace(p)
		if p.win != nil {
			sizeWindow(p)
		}
	}
}

func (wm *windowManager) syncMenu(p *panelWindow) {
	if p.menu != nil {
		p.menu.Checked = p.win != nil
		if mm := wm.v.u.Window.MainMenu(); mm != nil {
			mm.Refresh()
		}
	}
}

// layouts captures every window's placement for saving.
func (wm *windowManager) layouts() []logstore.WindowLayout {
	var out []logstore.WindowLayout
	for _, p := range wm.windows {
		if p.win != nil {
			p.pos, p.size = p.win.Position(), p.win.Size()
			if p.restore != nil {
				p.pos, p.size = p.restore.pos, p.restore.size
			}
		}
		if !p.placed {
			continue
		}
		out = append(out, logstore.WindowLayout{FormID: p.formID, Visible: p.win != nil,
			X: int(p.pos.X), Y: int(p.pos.Y), Width: int(p.size.Width), Height: int(p.size.Height), Flag: "GO"})
	}
	return out
}

// save writes the layout to the log (View → Save window layout, and when
// the log closes).
func (wm *windowManager) save() error {
	if wm.size.IsZero() {
		return nil
	}
	return wm.v.ses.Store.SaveLayouts(wm.layouts())
}

// restoreSaved applies the placements saved in the log, if any.
func (wm *windowManager) restoreSaved() bool {
	saved, err := wm.v.ses.Store.Layouts()
	if err != nil {
		return false
	}
	found := false
	for _, l := range saved {
		for _, p := range wm.windows {
			if l.FormID == p.formID && l.Width > 0 && l.Height > 0 {
				p.pos = fyne.NewPos(float32(l.X), float32(l.Y))
				p.size = fyne.NewSize(float32(l.Width), float32(l.Height))
				p.fit = false
				p.open = l.Visible || !p.closable
				p.placed, found = true, true
			}
		}
	}
	return found
}

// load reapplies the layout saved in the log (View → Restore window layout).
func (wm *windowManager) load() {
	if !wm.restoreSaved() {
		wm.v.entry.setStatus("no window layout saved in this log")
		return
	}
	for _, p := range wm.windows {
		switch {
		case p.open && p.win == nil:
			wm.attach(p)
		case !p.open && p.win != nil:
			wm.hide(p.id)
		case p.win != nil:
			p.win.Move(p.pos)
			p.win.Resize(p.size)
		}
	}
}

// areaLayout fills the area with the background (the log) and leaves the
// windows where and as large as they were put: they do not grow with
// their content. It reports the first real size, which the default
// arrangement is computed from.
type areaLayout struct{ onSize func(fyne.Size) }

func (l *areaLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) > 0 {
		objs[0].Move(fyne.NewPos(0, 0))
		objs[0].Resize(size)
	}
	if size.Width > 0 && size.Height > 0 {
		l.onSize(size)
	}
}

func (l *areaLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) > 0 {
		return objs[0].MinSize()
	}
	return fyne.NewSize(400, 300)
}
