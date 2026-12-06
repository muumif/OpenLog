package desktop

import (
	"context"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/lookup"
)

// lookupPanel is the "Station info" window: QRZ.com or HamQTH
// data for the call in the entry line, looked up as the call is typed.
type lookupPanel struct {
	v         *logView
	table     *fyne.Container
	status    *widget.Label
	configure *widget.Button
	content   fyne.CanvasObject
	shown     string // call whose data is on show or being fetched
	seq       int    // drops answers for calls typed over meanwhile
}

func newLookupPanel(v *logView) *lookupPanel {
	p := &lookupPanel{v: v, table: container.New(textTable{cols: 2}), status: widget.NewLabel("")}
	p.status.Truncation = fyne.TextTruncateEllipsis
	p.configure = widget.NewButton("Configure QRZ.com / HamQTH…", func() { v.u.showSettings("Lookup") })
	p.content = container.NewVScroll(container.NewVBox(p.table, p.status, container.NewHBox(p.configure)))
	p.idle()
	return p
}

// idle shows the waiting state: a hint when no service is set up.
func (p *lookupPanel) idle() {
	p.table.Objects = nil
	p.table.Refresh()
	if p.v.st.Lookup == nil {
		p.status.SetText("No lookup service set up.")
		p.configure.Show()
		return
	}
	p.status.SetText("Type a callsign to look it up.")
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
	p.v.wm.show(winLookup)
	call := strings.ToUpper(strings.TrimSpace(p.v.entry.call.Text))
	if call == "" {
		if q := p.v.lastQSO(); q != nil {
			call = q.Call
		}
	}
	if call != "" {
		p.lookup(call, 0)
	}
}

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
		p.status.SetText("Looking up " + call + "…")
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
		p.status.SetText(call + ": " + err.Error() + note)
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
	p.status.SetText("from " + r.Source + note)
	p.content.Refresh()
}
