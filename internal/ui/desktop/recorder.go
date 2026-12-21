package desktop

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/audio"
)

// recorderPanel is the Recorder window: Start and Stop, how long the
// recorder has been running, and the file it writes with the disk space
// an hour takes. Its right-click menu opens the recorder settings. The
// timer follows the log view's one-second tick, and only while the
// window is open.
type recorderPanel struct {
	v           *logView
	start, stop *menuButton
	dot         *canvas.Circle // red while recording
	elapsed     *canvas.Text
	status      *widget.Label
	content     fyne.CanvasObject
}

func newRecorderPanel(v *logView) *recorderPanel {
	p := &recorderPanel{v: v}
	p.start = newMenuButton("Start", theme.MediaRecordIcon(), p.showMenu, func() { p.run(v.st.Recorder.Start) })
	p.start.Importance = widget.HighImportance
	p.stop = newMenuButton("Stop", theme.MediaStopIcon(), p.showMenu, func() {
		p.run(func() error { v.st.Recorder.Stop(); return nil })
	})
	p.dot = canvas.NewCircle(theme.Color(theme.ColorNameDisabled))
	dot := container.NewGridWrap(fyne.NewSquareSize(theme.TextSize()), p.dot)
	p.elapsed = canvas.NewText("0:00:00", theme.Color(theme.ColorNameForeground))
	p.elapsed.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	p.elapsed.TextSize = theme.TextSize() * 2
	p.status = widget.NewLabel("")
	p.status.Wrapping = fyne.TextWrapWord
	top := container.NewHBox(p.start, p.stop, layout.NewSpacer(), container.NewCenter(dot),
		container.New(layout.NewCustomPaddedLayout(0, 0, 0, theme.Padding()), p.elapsed))
	p.content = newMenuArea(container.NewVScroll(container.NewVBox(top, p.status)), p.showMenu)
	p.show(v.st.RecorderState())
	return p
}

// run starts or stops the recorder in the background (stopping waits
// for ffmpeg to finish the file); the recorder event redraws the window.
func (p *recorderPanel) run(f func() error) {
	p.v.u.runTask(func() {
		err := f()
		fyne.Do(func() {
			if err != nil {
				p.v.entry.setStatus("recorder: " + err.Error())
			}
			p.refresh()
		})
	})
	p.v.entry.focusCall()
}

// refresh shows the recorder's state; nothing is done while the window
// is closed.
func (p *recorderPanel) refresh() {
	if w := p.v.wm.byID[winRecorder]; w == nil || w.win == nil {
		return
	}
	p.show(p.v.st.RecorderState())
}

// changed handles a recorder event: the window is redrawn, and a run
// that stopped by itself is reported even with the window closed.
func (p *recorderPanel) changed(s audio.RecorderState) {
	if s.Error != "" && !s.Recording {
		p.v.entry.setStatus(s.Error)
	}
	p.refresh()
}

func (p *recorderPanel) show(s audio.RecorderState) {
	cfg := p.v.u.Manager.Settings().Recorder
	setEnabled(p.start, !s.Recording)
	setEnabled(p.stop, s.Recording)
	p.dot.FillColor = theme.Color(theme.ColorNameDisabled)
	if s.Recording {
		p.dot.FillColor = theme.Color(theme.ColorNameError)
	}
	p.dot.Refresh()
	p.elapsed.Text = clockHMS(time.Duration(s.Seconds) * time.Second)
	p.elapsed.Refresh()
	p.status.Importance = widget.MediumImportance
	switch {
	case s.Error != "" && !s.Recording:
		p.status.Importance = widget.DangerImportance
		p.status.SetText(s.Error)
	case cfg.RadioDevice == "" && cfg.MicDevice == "":
		p.status.SetText("Choose the radio audio and the microphone in the recorder settings (right-click).")
	case s.Recording:
		p.status.SetText(fmt.Sprintf("Recording to %s · %s", s.File, diskPerHour(cfg.BitrateKbps)))
	case s.File != "":
		p.status.SetText("Stopped · last file " + s.File)
	default:
		p.status.SetText("Stopped · " + diskPerHour(cfg.BitrateKbps))
	}
}

// menu is the window's right-click menu: what its buttons do, the
// recordings folder and the settings.
func (p *recorderPanel) menu() *fyne.Menu {
	rec := p.v.st.RecorderState().Recording
	start := fyne.NewMenuItem("Start recording", p.start.OnTapped)
	start.Disabled = rec
	stop := fyne.NewMenuItem("Stop recording", p.stop.OnTapped)
	stop.Disabled = !rec
	folder := fyne.NewMenuItem("Open recordings folder", func() {
		p.v.openFolder(p.v.st.Recorder.Dir, "no recordings of this log yet")
	})
	return joinMenus([]*fyne.MenuItem{start, stop}, []*fyne.MenuItem{folder},
		[]*fyne.MenuItem{p.v.settingsItem("Recorder settings…", "Recorder")})
}

// showMenu opens the menu.
func (p *recorderPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(), ev) }

// diskPerHour is the disk space an hour of recording takes at a
// bitrate, as the settings and the Recorder window show it.
func diskPerHour(kbps int) string {
	if kbps <= 0 {
		kbps = audio.DefaultBitrate
	}
	return fmt.Sprintf("about %.0f MB per hour", audio.MBPerHour(kbps))
}

func setEnabled(w fyne.Disableable, on bool) {
	if on {
		w.Enable()
	} else {
		w.Disable()
	}
}

// menuButton is a button that opens its window's right-click menu: a
// right-click reaches only the widget under the mouse.
type menuButton struct {
	widget.Button
	menu func(*fyne.PointEvent)
}

func newMenuButton(label string, icon fyne.Resource, menu func(*fyne.PointEvent), tapped func()) *menuButton {
	b := &menuButton{menu: menu}
	b.Text, b.Icon, b.OnTapped = label, icon, tapped
	b.ExtendBaseWidget(b)
	return b
}

// TappedSecondary opens the window's menu.
func (b *menuButton) TappedSecondary(ev *fyne.PointEvent) { b.menu(ev) }

// menuArea is a window's background that opens its right-click menu
// where no widget of its own takes the click.
type menuArea struct {
	widget.BaseWidget
	content fyne.CanvasObject
	menu    func(*fyne.PointEvent)
}

func newMenuArea(content fyne.CanvasObject, menu func(*fyne.PointEvent)) *menuArea {
	a := &menuArea{content: content, menu: menu}
	a.ExtendBaseWidget(a)
	return a
}

// TappedSecondary opens the window's menu.
func (a *menuArea) TappedSecondary(ev *fyne.PointEvent) { a.menu(ev) }

func (a *menuArea) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(a.content) }
