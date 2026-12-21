package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // photo formats of the lookup services
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/lookup"
)

// lookupPanel is the "Station info" window: QRZ.com or HamQTH
// data for the call in the entry line, looked up as the call is typed,
// with the operator's photo. Clicking "from QRZ.com" opens the call's
// page there.
type lookupPanel struct {
	v         *logView
	table     *fyne.Container
	photo     *canvas.Image
	status    *linkLabel // links to the call's page when there is one
	configure *menuButton
	content   fyne.CanvasObject
	shown     string // call whose data is on show or being fetched
	seq       int    // drops answers for calls typed over meanwhile

	photos   map[string]image.Image // photos fetched this run, by URL
	fetching string                 // URL of the photo being fetched
}

// Photo sizes: drawn in photoSize; larger files or pictures are not
// shown.
var (
	photoSize      = fyne.NewSize(120, 150)
	maxPhotoBytes  = int64(4 << 20)
	maxPhotoPixels = 16_000_000
)

func newLookupPanel(v *logView) *lookupPanel {
	p := &lookupPanel{v: v, table: container.New(textTable{cols: 2}), photos: map[string]image.Image{}}
	p.status = newLinkLabel(func(link string) {
		v.u.openURL(link)
		v.entry.focusCall()
	})
	p.status.Truncation = fyne.TextTruncateEllipsis
	p.configure = newMenuButton("Configure QRZ.com / HamQTH…", nil, p.showMenu, func() { v.u.showSettings("Callsign lookup") })
	p.photo = canvas.NewImageFromImage(nil)
	p.photo.FillMode = canvas.ImageFillContain
	p.photo.SetMinSize(photoSize)
	top := container.NewBorder(nil, nil, nil, container.NewVBox(p.photo), p.table)
	p.status.popup = p.showMenu
	p.content = newMenuArea(container.NewVScroll(container.NewVBox(top, p.status, container.NewHBox(p.configure))), p.showMenu)
	p.idle()
	return p
}

// idle shows the waiting state: a hint when no service is set up.
func (p *lookupPanel) idle() {
	p.table.Objects = nil
	p.table.Refresh()
	p.clearExtras()
	if p.v.st.Lookup == nil {
		p.status.setText("No lookup service set up.", "")
		p.configure.Show()
		return
	}
	p.status.setText("Type a callsign to look it up.", "")
	p.configure.Hide()
}

// follow looks up the call in the entry line once it stops changing; it
// does nothing while the window is closed.
func (p *lookupPanel) follow(call string) {
	if w := p.v.wm.byID[winLookup]; w == nil || w.win == nil {
		return
	}
	call = strings.ToUpper(strings.TrimSpace(call))
	if call == p.shown {
		return
	}
	if !cty.IsValidCallsign(call) {
		p.shown = ""
		p.seq++
		p.idle()
		return
	}
	p.lookup(call, 700*time.Millisecond)
}

// lookupNow fetches the entry call straight away (Team → Look up callsign).
func (p *lookupPanel) lookupNow() {
	call := strings.ToUpper(strings.TrimSpace(p.v.entry.call.Text))
	if call == "" {
		if q := p.v.lastQSO(); q != nil {
			call = q.Call
		}
	}
	p.lookupCall(call)
}

// lookupCall opens Station info and fetches call straight away (the
// "Look up callsign" items of the right-click menus).
func (p *lookupPanel) lookupCall(call string) {
	p.v.wm.show(winLookup)
	if call = strings.ToUpper(strings.TrimSpace(call)); call != "" {
		p.lookup(call, 0)
	}
	p.v.entry.focusCall()
}

// menu is Station info's right-click menu.
func (p *lookupPanel) menu() *fyne.Menu {
	again := fyne.NewMenuItem("Look up again", func() { p.lookupCall(p.shown) })
	again.Disabled = p.shown == "" || p.v.st.Lookup == nil
	items := []*fyne.MenuItem{again}
	if link := p.status.link; link != "" {
		items = append(items, fyne.NewMenuItem("Open the call's page", func() {
			p.v.u.openURL(link)
			p.v.entry.focusCall()
		}))
	}
	return joinMenus(items, []*fyne.MenuItem{p.v.settingsItem("Callsign lookup settings…", "Callsign lookup")})
}

func (p *lookupPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(), ev) }

func (p *lookupPanel) lookup(call string, delay time.Duration) {
	if p.v.st.Lookup == nil {
		p.idle()
		return
	}
	p.seq++
	seq := p.seq
	p.shown = call
	if e, ok := p.v.st.Lookup.Fresh(call); ok {
		p.show(call, e.Result, entryErr(e), "") // already asked this run
		return
	}
	if e, ok := p.v.st.Lookup.Cached(call); ok {
		// the saved answer at once, then the service's
		p.show(call, e.Result, entryErr(e), " (saved "+e.Fetched.Local().Format("2006-01-02")+", checking…)")
	} else {
		p.status.setText("Looking up "+call+"…", "")
	}
	p.v.u.runAfter(delay, func() {
		fyne.Do(func() {
			if seq != p.seq {
				return
			}
			svc := p.v.st.Lookup
			p.v.u.runTask(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				r, err := svc.Lookup(ctx, call)
				fyne.Do(func() {
					if seq == p.seq {
						p.show(call, r, err, "")
					}
				})
			})
		})
	})
}

// entryErr is the error a lookup entry stands for.
func entryErr(e lookup.Entry) error {
	if e.NotFound {
		return lookup.ErrNotFound
	}
	return nil
}

// show draws a lookup answer; note follows the status line (the date of
// a saved answer).
func (p *lookupPanel) show(call string, r lookup.Result, err error, note string) {
	if err != nil {
		p.table.Objects = nil
		p.table.Refresh()
		p.clearExtras()
		p.status.setText(call+": "+err.Error()+note, "")
		return
	}
	fg := theme.Color(theme.ColorNameForeground)
	muted := theme.Color(theme.ColorNamePlaceHolder)
	text := func(s string, c color.Color, bold bool) fyne.CanvasObject {
		t := canvas.NewText(s, c)
		t.TextStyle = fyne.TextStyle{Monospace: true, Bold: bold}
		return t
	}
	var cells []fyne.CanvasObject
	for _, row := range [][2]string{
		{"Call", r.Call}, {"Name", r.Name}, {"QTH", r.QTH}, {"State", r.State}, {"County", r.County},
		{"Country", r.Country}, {"Grid", r.Grid}, {"CQ / ITU", strings.Trim(r.CQZone+" / "+r.ITUZone, " /")},
		{"E-mail", r.Email},
	} {
		if row[1] != "" {
			cells = append(cells, text(row[0], muted, false), text(row[1], fg, row[0] == "Call"))
		}
	}
	p.table.Objects = cells
	p.table.Refresh()
	p.status.setText("from "+r.Source+note, r.Page())
	p.showPhoto(r.Image)
	p.content.Refresh()
}

// clearExtras hides the photo.
func (p *lookupPanel) clearExtras() {
	p.photo.Image = nil
	p.photo.Hide()
}

// showPhoto shows the photo at link, fetching it the first time; none
// when there is no photo or it cannot be had.
func (p *lookupPanel) showPhoto(link string) {
	if img, ok := p.photos[link]; ok && img != nil {
		p.photo.Image = img
		p.photo.Show()
		p.photo.Refresh()
		return
	}
	p.photo.Image = nil
	p.photo.Hide()
	if link == "" || link == p.fetching {
		return
	}
	if _, tried := p.photos[link]; tried {
		return // could not be had earlier this run
	}
	p.fetching = link
	seq := p.seq
	p.v.u.runTask(func() {
		img, err := fetchPhoto(link)
		fyne.Do(func() {
			p.fetching = ""
			if len(p.photos) > 200 {
				clear(p.photos)
			}
			if err != nil {
				img = nil
			}
			p.photos[link] = img
			if seq == p.seq && img != nil {
				p.showPhoto(link)
			}
		})
	})
}

// fetchPhoto downloads and decodes a lookup service's photo.
func fetchPhoto(link string) (image.Image, error) {
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("not a web address")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	data, err := httpx.Request{UserAgent: export.UserAgent, Limit: maxPhotoBytes}.Get(ctx, link)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > maxPhotoPixels {
		return nil, errors.New("photo too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// linkLabel is a status text that opens a web page when clicked, if it
// has one. It reads as plain text; with the mouse over it, it is
// underlined and the pointer is a hand.
type linkLabel struct {
	widget.Label
	link  string
	open  func(link string)
	popup func(*fyne.PointEvent) // the window's right-click menu
}

func newLinkLabel(open func(link string)) *linkLabel {
	l := &linkLabel{open: open}
	l.ExtendBaseWidget(l)
	return l
}

// setText shows text, a link to link ("" for none).
func (l *linkLabel) setText(text, link string) {
	l.link = link
	l.TextStyle.Underline = false
	l.SetText(text)
}

// TappedSecondary opens the window's menu.
func (l *linkLabel) TappedSecondary(ev *fyne.PointEvent) {
	if l.popup != nil {
		l.popup(ev)
	}
}

// Tapped opens the link.
func (l *linkLabel) Tapped(*fyne.PointEvent) {
	if l.link != "" {
		l.open(l.link)
	}
}

// Cursor is a hand over a link.
func (l *linkLabel) Cursor() desktop.Cursor {
	if l.link != "" {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (l *linkLabel) MouseIn(*desktop.MouseEvent)    { l.hover(true) }
func (l *linkLabel) MouseMoved(*desktop.MouseEvent) {}
func (l *linkLabel) MouseOut()                      { l.hover(false) }

// hover underlines a link while the mouse is over it.
func (l *linkLabel) hover(on bool) {
	if on = on && l.link != ""; l.TextStyle.Underline != on {
		l.TextStyle.Underline = on
		l.Refresh()
	}
}
