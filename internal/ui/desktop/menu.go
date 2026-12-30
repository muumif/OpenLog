package desktop

import (
	"image/color"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/export"
)

// The menu bar: Log, QSO, Radio, Keyer, Spots, Team, View, Settings and
// Help. Only items this program
// implements are listed.

// shortcut builds a menu key binding; menu shortcuts work wherever the
// keyboard focus is.
func shortcut(key fyne.KeyName, mod fyne.KeyModifier) fyne.Shortcut {
	return &desktop.CustomShortcut{KeyName: key, Modifier: mod}
}

const (
	alt   = fyne.KeyModifierAlt
	ctrl  = fyne.KeyModifierControl
	shift = fyne.KeyModifierShift
)

// macShortcut is a Cmd shortcut on macOS (Cmd+N, Cmd+O, Cmd+,) and none
// elsewhere, where the Ctrl keys own those letters (Ctrl+O is
// operator login).
func macShortcut(key fyne.KeyName) fyne.Shortcut {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return shortcut(key, fyne.KeyModifierSuper)
}

func item(label string, sc fyne.Shortcut, action func()) *fyne.MenuItem {
	it := fyne.NewMenuItem(label, action)
	it.Shortcut = sc
	return it
}

func submenu(label string, items ...*fyne.MenuItem) *fyne.MenuItem {
	it := fyne.NewMenuItem(label, nil)
	it.ChildMenu = fyne.NewMenu("", items...)
	return it
}

func sep() *fyne.MenuItem { return fyne.NewMenuItemSeparator() }

// logFileMenu is the Log menu: log files, import/export and the recent
// logs. With no log open only the log items are enabled.
func (u *UI) logFileMenu(v *logView) *fyne.Menu {
	importItem := submenu("Import")
	exportItem := submenu("Export")
	closeItem := fyne.NewMenuItem("Close log", u.closeLog)
	if v != nil {
		for _, f := range export.Formats {
			if f.Import != nil {
				importItem.ChildMenu.Items = append(importItem.ChildMenu.Items, fyne.NewMenuItem(f.Label, func() { v.importDialog(f.Name) }))
			}
			exportItem.ChildMenu.Items = append(exportItem.ChildMenu.Items, fyne.NewMenuItem(f.Label, func() { v.exportDialog(f.Name) }))
		}
	} else {
		importItem.Disabled, exportItem.Disabled = true, true
		ses, _ := u.Manager.Current()
		closeItem.Disabled = ses == nil
	}
	recentItem := submenu("Recent logs")
	recent := u.Manager.Recent()
	for i, p := range recent[:min(8, len(recent))] {
		recentItem.ChildMenu.Items = append(recentItem.ChildMenu.Items, fyne.NewMenuItem(strconv.Itoa(i+1)+"  "+filepath.Base(p), func() { u.openLog(p) }))
	}
	recentItem.Disabled = len(recent) == 0
	return fyne.NewMenu("Log",
		item("New log…", macShortcut(fyne.KeyN), u.showChooser),
		item("Open log…", macShortcut(fyne.KeyO), u.openLogDialog),
		closeItem,
		sep(),
		importItem,
		exportItem,
		sep(),
		recentItem,
		sep(),
		fyne.NewMenuItem("Show settings folder", u.openConfigFolder),
	)
}

func (u *UI) chooserMenu() *fyne.MainMenu {
	settings := fyne.NewMenu("Settings", item("All settings…", macShortcut(fyne.KeyComma), func() { u.showSettings("") }))
	return u.modal(fyne.NewMainMenu(u.logFileMenu(nil), settings, u.helpMenu(nil)))
}

func (u *UI) logMenu(v *logView) *fyne.MainMenu {
	return u.modal(fyne.NewMainMenu(
		u.logFileMenu(v),
		v.qsoMenu(),
		v.radioMenu(),
		v.keyerMenu(),
		v.spotsMenu(),
		v.teamMenu(),
		v.viewMenu(),
		v.settingsMenu(),
		u.helpMenu(v),
	))
}

// modal makes every item of m do nothing while a dialog is over the
// window, as the menu of a window behind a modal dialog: otherwise a menu
// shortcut (Ctrl+G, …) pressed again opens a second copy of its dialog.
// The in-window menu bar is not an overlay, so its clicks still work when
// no dialog is open.
func (u *UI) modal(m *fyne.MainMenu) *fyne.MainMenu {
	var wrap func(items []*fyne.MenuItem)
	wrap = func(items []*fyne.MenuItem) {
		for _, it := range items {
			if it.ChildMenu != nil {
				wrap(it.ChildMenu.Items)
			}
			if act := it.Action; act != nil {
				it.Action = func() {
					if u.Window.Canvas().Overlays().Top() == nil {
						act()
					}
				}
			}
		}
	}
	for _, menu := range m.Items {
		wrap(menu.Items)
	}
	return m
}

// qsoMenu is the QSO menu: the entry line and the logged QSOs.
func (v *logView) qsoMenu() *fyne.Menu {
	readOnly := fyne.NewMenuItem("Lock log (read only)", nil)
	readOnly.Checked = v.ses.ReadOnly
	readOnly.Action = func() {
		v.ses.ReadOnly = !v.ses.ReadOnly
		readOnly.Checked = v.ses.ReadOnly
		v.u.Window.MainMenu().Refresh()
		v.entry.setStatus(map[bool]string{true: "log is read-only", false: "log is writable"}[v.ses.ReadOnly])
	}
	return fyne.NewMenu("QSO",
		item("Undo clear", shortcut(fyne.KeyZ, ctrl), v.entry.restore),
		fyne.NewMenuItem("Clear entry  (Ctrl+W, Alt+W, F11)", v.entry.initialize),
		sep(),
		item("Edit last QSO…", shortcut(fyne.KeyF, alt), v.editLastQSO),
		item("Exclude from score (X-QSO)", shortcut(fyne.KeyX, ctrl), v.toggleXQSO),
		item("Note on QSO…", shortcut(fyne.KeyN, alt), v.noteQSO),
		sep(),
		item("Jump to QSO…", shortcut(fyne.KeyG, ctrl), v.gotoQSODialog),
		item("Jump to newest QSO", shortcut(fyne.KeyQ, ctrl), v.gotoLastQSO),
		sep(),
		fyne.NewMenuItem("Rescore log", v.rescore),
		fyne.NewMenuItem("Delete all QSOs…", v.deleteAllDialog),
		sep(),
		readOnly,
	)
}

// radioMenu is the Radio menu: running or S&P, band, mode, rotator and
// the hardware connections.
func (v *logView) radioMenu() *fyne.Menu {
	run := item("Running (CQ)", shortcut(fyne.KeyTab, ctrl), nil) // Ctrl+Tab: run ↔ S&P
	run.Checked = v.st.Running()
	run.Action = func() {
		v.toggleRunning()
		run.Checked = v.st.Running()
		v.u.Window.MainMenu().Refresh()
	}
	v.runItem = run
	return fyne.NewMenu("Radio",
		run,
		sep(),
		item("Band down", shortcut(fyne.KeyF1, alt), func() { v.qsyBand(-1) }),
		item("Band up", shortcut(fyne.KeyF2, alt), func() { v.qsyBand(1) }),
		item("Previous mode", shortcut(fyne.KeyF1, ctrl), func() { v.entry.cycleMode(-1) }),
		item("Next mode", shortcut(fyne.KeyF2, ctrl), func() { v.entry.cycleMode(1) }),
		sep(),
		item("Point antenna at station", shortcut(fyne.KeyF12, ctrl), func() { v.turnAntenna(false) }),
		item("Point antenna, long path", shortcut(fyne.KeyF12, alt), func() { v.turnAntenna(true) }),
		item("Stop rotator", shortcut(fyne.KeyF12, ctrl|shift), v.stopAntenna),
		sep(),
		item("Reconnect hardware", shortcut(fyne.KeyR, ctrl|alt), v.resetInterfaces),
	)
}

// keyerMenu is the Keyer menu: sending messages, ESM, the repeating CQ
// and the CW speed.
func (v *logView) keyerMenu() *fyne.Menu {
	var send []*fyne.MenuItem
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "INS", "PLUS"} {
		label := map[string]string{"INS": "Call and exchange (Ins)", "PLUS": "Thank and log (+)"}[k]
		if label == "" {
			label = "F" + k
		}
		send = append(send, fyne.NewMenuItem(label, func() { v.send(k) }))
	}
	esm := item("Enter sends messages (ESM)", shortcut(fyne.KeyM, ctrl), func() { v.setESM(!v.esm) })
	esm.Checked = v.esm
	v.esmItem = esm
	repeat := item("Auto-repeat CQ", shortcut(fyne.KeyR, ctrl), func() { v.setRepeat(!v.repeating) })
	repeat.Checked = v.repeating
	v.repeatItem = repeat
	return fyne.NewMenu("Keyer",
		submenu("Send", send...),
		sep(),
		esm,
		repeat,
		sep(),
		submenu("CW speed",
			item("Set…", shortcut(fyne.KeyV, alt), v.speedDialog),
			item("Slower", shortcut(fyne.KeyF9, alt), func() { v.speed(-2) }),
			item("Faster", shortcut(fyne.KeyF10, alt), func() { v.speed(2) }),
		),
		sep(),
		item("Edit messages…", shortcut(fyne.KeyC, ctrl|alt), v.messagesDialog),
	)
}

// spotsMenu is the Spots menu: the cluster connection, spotting and the
// band map.
// On a network server they are greyed out: the server connects to the
// clusters.
func (v *logView) spotsMenu() *fyne.Menu {
	connect := fyne.NewMenuItem("Connect to cluster", func() { v.cluster.connect(v.u.Manager.Settings().Cluster.Node) })
	choose := fyne.NewMenuItem("Choose cluster node…", func() { v.wm.show(winCluster); v.u.Window.Canvas().Focus(v.cluster.search) })
	disconnect := fyne.NewMenuItem("Disconnect", v.cluster.disconnect)
	if v.st.Net != nil {
		connect.Disabled, choose.Disabled, disconnect.Disabled = true, true, true
	}
	return fyne.NewMenu("Spots",
		connect, choose, disconnect,
		item("Cluster command…", shortcut(fyne.KeyT, alt), v.clusterTalk),
		sep(),
		item("Spot this station", shortcut(fyne.KeyF3, alt), v.spotEntry),
		item("Spot myself", shortcut(fyne.KeyS, ctrl), v.selfSpot),
		sep(),
		item("Next spot up", shortcut(fyne.KeyUp, ctrl), func() { v.nextSpot(true) }),
		item("Next spot down", shortcut(fyne.KeyDown, ctrl), func() { v.nextSpot(false) }),
		fyne.NewMenuItem("Clear band map", v.clearBandmap),
	)
}

// teamMenu is the Team menu: operator, network chat and callsign lookup.
func (v *logView) teamMenu() *fyne.Menu {
	return fyne.NewMenu("Team",
		item("Change operator…", shortcut(fyne.KeyO, ctrl), v.operatorDialog),
		item("Message to chat…", shortcut(fyne.KeyG, alt), v.gabDialog),
		sep(),
		fyne.NewMenuItem("Look up callsign (QRZ / HamQTH)", v.lookup.lookupNow),
	)
}

// viewMenu toggles the movable windows (check marks show which are open)
// and saves or restores their layout.
func (v *logView) viewMenu() *fyne.Menu {
	win := func(label, id string, sc fyne.Shortcut) *fyne.MenuItem {
		it := item(label, sc, func() { v.wm.toggle(id) })
		if p := v.wm.byID[id]; p != nil {
			it.Checked = p.open
			p.menu = it
		}
		return it
	}
	statsItem := func(label, tab string) *fyne.MenuItem {
		it := fyne.NewMenuItem(label, func() { v.stats.open(tab) })
		if tab == tabStatistics {
			v.wm.byID[winStats].menu = it // checked while the window is open
		}
		return it
	}
	chat := item("Network chat", shortcut(fyne.KeyI, alt), func() {
		v.wm.show(winNetwork)
		focusField(v.u.Window.Canvas(), v.network.talk)
	})
	saveLayout := fyne.NewMenuItem("Save window layout", func() {
		if err := v.wm.save(); err != nil {
			v.u.showError(err)
			return
		}
		v.entry.setStatus("window layout saved in the log")
	})
	return fyne.NewMenu("View",
		win("Summary", winSummary, shortcut(fyne.KeyS, alt)),
		win("Rate", winRate, shortcut(fyne.KeyR, alt)),
		win("Multipliers", winMults, shortcut(fyne.KeyZ, alt)),
		submenu("Statistics",
			statsItem("Activity by hour", tabStatistics),
			statsItem("Operators", tabOperators),
			statsItem("Beam headings", tabAzimuth),
		),
		sep(),
		win("Check partials", winPartials, nil),
		win("Check N+1", winNPlusOne, nil),
		win("Check callsign", winCheckCall, nil),
		win("Check multipliers", winCheckMults, nil),
		win("Station info", winLookup, nil),
		sep(),
		win("Band map", winBandmap, nil),
		win("World map", winWorldMap, nil),
		win("Cluster", winCluster, shortcut(fyne.KeyO, alt)),
		win("Solar data", winSolar, nil),
		win("Recorder", winRecorder, nil),
		sep(),
		win("Network", winNetwork, shortcut(fyne.KeyJ, alt)),
		chat,
		sep(),
		saveLayout,
		fyne.NewMenuItem("Restore window layout", v.wm.load),
		fyne.NewMenuItem("Reset window positions", v.wm.resetPositions),
	)
}

// settingsMenu opens the contest and station dialog or a settings page
// (app.SettingsLayout).
func (v *logView) settingsMenu() *fyne.Menu {
	settings := func(page string) func() { return func() { v.u.showSettings(page) } }
	return fyne.NewMenu("Settings",
		fyne.NewMenuItem("Contest and station…", v.stationDialog),
		sep(),
		fyne.NewMenuItem("Operating and log columns…", settings("Operating")),
		fyne.NewMenuItem("Radios…", settings("Radios")),
		fyne.NewMenuItem("CW and voice…", settings("CW and voice")),
		fyne.NewMenuItem("Recorder…", settings("Recorder")),
		fyne.NewMenuItem("Station accessories…", settings("Station accessories")),
		sep(),
		fyne.NewMenuItem("Cluster…", settings("Cluster")),
		fyne.NewMenuItem("Network and services…", settings("Network and services")),
		sep(),
		item("All settings…", macShortcut(fyne.KeyComma), settings("")),
	)
}

// helpMenu is the Help menu; the contest items need an open log.
func (u *UI) helpMenu(v *logView) *fyne.Menu {
	items := []*fyne.MenuItem{fyne.NewMenuItem("Keyboard and commands", u.showKeyHelp)}
	if v != nil {
		items = append(items, sep(), fyne.NewMenuItem("Contest details", v.contestInfo))
		for _, link := range []struct{ Label, Key string }{{"Contest rules", "CONTESTRULES"}, {"Contest website", "CONTESTWEB"}} {
			it := fyne.NewMenuItem(link.Label, func() { u.openURL(v.ses.Def.Get(link.Key)) })
			it.Disabled = v.ses.Def.Get(link.Key) == ""
			items = append(items, it)
		}
	}
	items = append(items, sep(), fyne.NewMenuItem("Check for updates", u.checkUpdates), fyne.NewMenuItem("About "+AppName, u.showAbout))
	return fyne.NewMenu("Help", items...)
}

// showKeyHelp shows the keys, call-field commands and message
// placeholders (Help → Keyboard and commands, HELP).
// The search above them narrows the list as it is typed.
func (u *UI) showKeyHelp() {
	text := widget.NewLabelWithStyle(keyHelp(""), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	scroll := container.NewVScroll(text)
	scroll.SetMinSize(fyne.NewSize(600, 460))
	search := newTextEntry()
	search.SetPlaceHolder("Search keys, commands and placeholders, e.g. band, spot, {call}")
	search.OnChanged = func(q string) {
		if t := keyHelp(q); t != "" {
			text.SetText(t)
		} else {
			text.SetText("Nothing matches \u201c" + strings.TrimSpace(q) + "\u201d.")
		}
		scroll.ScrollToTop()
	}
	d := dialog.NewCustom("Keyboard and commands", "Close", container.NewBorder(search, nil, nil, nil, scroll), u.Window)
	d.SetOnClosed(u.focusCall)
	showDialog(d, u.Window)
	u.Window.Canvas().Focus(search)
}

// showAbout shows the version, copyright and licence notice, and where
// the contest definitions and reference data come from.
func (u *UI) showAbout() {
	title := widget.NewLabelWithStyle(AppName+" "+export.ProgramVersion, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	body := widget.NewLabel("Contest logger. " + export.Copyright + ".\n\n" + export.LicenseNotice +
		"\n\nContest definitions: CC BY 4.0. Country files: AD1C, country-files.com. Call database: supercheckpartial.com. " +
		"Third-party licences: THIRD_PARTY_LICENSES.txt, shipped with the program.")
	body.Wrapping = fyne.TextWrapWord
	width := canvas.NewRectangle(color.Transparent)
	width.SetMinSize(fyne.NewSize(440, 0))
	showDialog(dialog.NewCustom(AppName, "Close", container.NewVBox(title, body, width), u.Window), u.Window)
}

func (u *UI) openURL(link string) {
	if err := OpenURL(u.App, link); err != nil {
		u.showError(err)
	}
}

// OpenURL opens a web page or a file:// folder with the system's browser
// or file manager; an empty or malformed link opens nothing. The server
// window opens its links with it too.
func OpenURL(a fyne.App, link string) error {
	l, err := url.Parse(link)
	if err != nil || link == "" {
		return nil
	}
	return a.OpenURL(l)
}

func (u *UI) openConfigFolder() {
	u.openURL((&url.URL{Scheme: "file", Path: filepath.Dir(u.Manager.SettingsPath)}).String())
}
