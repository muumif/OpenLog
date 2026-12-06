package desktop

import (
	"context"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/solar"
)

// solarPanel is the Solar data window: solar flux, sunspots, A and K
// indices and the other solar-terrestrial readings, the calculated HF
// conditions by band group for day and night and the VHF conditions,
// coloured good / fair / poor, with when the source updated them. The
// reading is asked for when the window opens and every ten minutes while
// it is open; the feed itself goes to the service at most hourly.
type solarPanel struct {
	v       *logView
	box     *fyne.Container
	content fyne.CanvasObject
	gen     int // drops answers overtaken by newer requests
}

func newSolarPanel(v *logView) *solarPanel {
	p := &solarPanel{v: v, box: container.NewVBox(widget.NewLabel("Loading solar data…"))}
	p.content = container.NewVScroll(p.box)
	return p
}

// refresh asks for the reading in the background; nothing is asked while
// the window is closed.
func (p *solarPanel) refresh() {
	if w := p.v.wm.byID[winSolar]; w == nil || w.win == nil {
		return
	}
	p.gen++
	gen := p.gen
	feed := p.v.u.Manager.Solar()
	p.v.u.runTask(func() {
		st := feed.Get(context.Background())
		fyne.Do(func() {
			if gen == p.gen {
				p.show(st)
			}
		})
	})
}

// levelColor is the colour of a rated value.
func levelColor(l solar.Level) color.Color {
	switch l {
	case solar.Good:
		return theme.Color(theme.ColorNameSuccess)
	case solar.Fair:
		return theme.Color(theme.ColorNameWarning)
	case solar.Poor:
		return theme.Color(theme.ColorNameError)
	}
	return theme.Color(theme.ColorNameForeground)
}

// show lays the reading out: the values in two columns, the HF table,
// the VHF lines and the time and credit line.
func (p *solarPanel) show(st solar.Status) {
	p.box.Objects = nil
	muted := theme.Color(theme.ColorNameDisabled)
	text := func(s string, c color.Color, bold bool) *canvas.Text {
		t := canvas.NewText(s, c)
		t.TextStyle = fyne.TextStyle{Bold: bold}
		return t
	}
	// A value pair, with a gap before the next column.
	pair := func(label, value string, l solar.Level) fyne.CanvasObject {
		return container.New(layout.NewCustomPaddedLayout(0, 0, 0, 2*theme.Padding()),
			container.NewHBox(text(label, muted, false), layout.NewSpacer(), text(value, levelColor(l), true)))
	}
	heading := func(s string) {
		p.box.Add(widget.NewSeparator())
		p.box.Add(text(s, muted, true))
	}
	if !st.OK {
		msg := "No solar data yet."
		if st.Err != nil {
			msg = "No solar data: " + st.Err.Error()
		}
		l := widget.NewLabel(msg)
		l.Wrapping = fyne.TextWrapWord
		p.box.Add(l)
		p.content.Refresh()
		return
	}
	v := st.Report.View()

	values := container.NewGridWithColumns(2)
	for _, l := range v.Lines {
		values.Add(pair(l.Label, l.Value, l.Level))
	}
	p.box.Add(values)

	if len(v.Bands) > 0 {
		heading("HF conditions")
		hf := container.NewGridWithColumns(3, text("Bands", muted, false), text("Day", muted, false), text("Night", muted, false))
		for _, b := range v.Bands {
			hf.Add(text(b.Bands, theme.Color(theme.ColorNameForeground), false))
			hf.Add(text(b.Day, levelColor(b.DayLevel), true))
			hf.Add(text(b.Night, levelColor(b.NightLevel), true))
		}
		p.box.Add(hf)
	}
	if len(v.VHF) > 0 {
		heading("VHF conditions")
		for _, l := range v.VHF {
			c := levelColor(l.Level)
			if l.Level == solar.None {
				c = muted // closed
			}
			p.box.Add(container.NewHBox(text(l.Label, muted, false), layout.NewSpacer(), text(l.Value, c, true)))
		}
	}

	p.box.Add(widget.NewSeparator())
	foot := v.Source
	if !v.Updated.IsZero() {
		foot = "Updated " + v.Updated.Format("2006-01-02 15:04Z") + " · " + foot
	}
	p.box.Add(text(foot, muted, false))
	if st.Err != nil {
		p.box.Add(text("Could not refresh; showing the last reading.", theme.Color(theme.ColorNameWarning), false))
	}
	p.content.Refresh()
}
