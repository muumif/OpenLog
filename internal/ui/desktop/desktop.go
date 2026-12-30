// Package desktop is the native desktop user interface, built with Fyne.
// One window shows either the log chooser (recent logs, open, new log) or
// the logging view: entry line, log, check partial, band map, summary,
// rate, multipliers, DX cluster and network panels. All logging logic
// stays in internal/app; this package only presents it.
package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/ui/icon"
	"github.com/muumif/openlog/internal/update"
)

// AppName is the window title and menu name.
const AppName = "OpenLog"

const appID = "io.github.muumif.openlog"

// UI is the desktop application.
type UI struct {
	App     fyne.App
	Manager *app.Manager
	Window  fyne.Window

	view    *logView        // nil while the log chooser is shown
	chooser *chooser        // nil while a log is shown
	release *update.Release // a newer release found by the update check, or nil

	// keys are the shortcuts the settings bind (keys.go) and keyItems the
	// menu items of their actions, both as the menus were last built.
	keys     keyMap
	keyItems map[string]*fyne.MenuItem

	// Concurrency hooks. Tests replace them so that everything runs on
	// the test goroutine, which is the UI thread of Fyne's test driver.
	runLoop  func(func())                // long-running loops: event pump, clock
	runTask  func(func())                // one-shot background work: CW, lookups
	runAfter func(time.Duration, func()) // delayed work: debounced checks and refreshes
	// discover finds network servers on the LAN (tests replace it).
	discover func(context.Context, time.Duration) ([]network.ServerInfo, error)
	// upcoming reads the contest calendar for the chooser; nil (tests)
	// leaves the calendar out.
	upcoming func(context.Context) ([]app.CalendarEntry, error)
}

// New creates the application and its main window.
func New(m *app.Manager) *UI {
	a := fyneapp.NewWithID(appID)
	a.SetIcon(fyne.NewStaticResource("icon.png", icon.PNG(256)))
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.upcoming = m.UpcomingContests
	return u
}

func newUI(a fyne.App, m *app.Manager) *UI {
	w := a.NewWindow(AppName)
	w.SetMaster()
	w.Resize(fyne.NewSize(1400, 880))
	return &UI{App: a, Manager: m, Window: w,
		runLoop:  func(f func()) { go f() },
		runTask:  func(f func()) { go f() },
		runAfter: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		discover: network.Discover,
	}
}

// Run shows the open log (or the chooser) and blocks until the window
// closes.
func (u *UI) Run() {
	if s, _ := u.Manager.Current(); s != nil {
		u.showLog()
	} else {
		u.showChooser()
	}
	if u.Manager.Settings().CheckUpdates {
		u.runTask(u.checkUpdateAtStart)
	}
	u.Window.ShowAndRun()
	u.closeView()
}

// showLog switches the window to the logging view of the open log.
func (u *UI) showLog() {
	u.closeView()
	ses, st := u.Manager.Current()
	if ses == nil {
		u.showChooser()
		return
	}
	u.view = newLogView(u, ses, st)
	u.Window.SetContent(u.view.content)
	u.Window.SetMainMenu(u.logMenu(u.view))
	u.Window.SetTitle(ses.Def.Name() + " — " + AppName)
	u.view.start()
}

// showChooser switches the window to the log chooser. An open log stays
// open until another one is opened or it is closed explicitly.
func (u *UI) showChooser() {
	u.closeView()
	c := newChooser(u)
	u.Window.SetContent(c.content)
	escapeKeys(u.Window.Canvas())
	u.chooser = c
	u.Window.SetMainMenu(u.chooserMenu())
	u.Window.SetTitle(AppName)
	c.focus()
	c.servers.start()
	if c.calendar != nil {
		c.calendar.load()
	}
}

func (u *UI) closeView() {
	if u.chooser != nil {
		u.chooser.servers.stop()
	}
	u.chooser = nil
	if u.view != nil {
		u.view.stop()
		u.view = nil
	}
}

// openLog opens a log file and shows it; a .dxn/.dxl log is opened as an
// .opl copy next to it.
func (u *UI) openLog(path string) {
	if err := u.Manager.Open(path); err != nil {
		u.showError(err)
		return
	}
	u.showLog()
	if app.IsForeignLog(path) && u.view != nil {
		u.view.entry.setStatus(fmt.Sprintf("Log opened as %s; %s is unchanged",
			filepath.Base(app.LogPath(path)), filepath.Base(path)))
	}
}

// closeLog closes the open log and returns to the chooser.
func (u *UI) closeLog() {
	u.closeView()
	if err := u.Manager.CloseLog(); err != nil {
		u.showError(err)
	}
	u.showChooser()
}

// focusCall gives the keyboard back to the call field when a log is open.
func (u *UI) focusCall() {
	if u.view != nil {
		u.view.entry.focusCall()
	}
}

func (u *UI) showError(err error) { showDialog(dialog.NewError(err, u.Window), u.Window) }
