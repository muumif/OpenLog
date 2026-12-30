package desktop

import (
	"image/color"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/export"
)

// The menu bar: Log, QSO, Radio, Keyer, Spots, Team, View, Settings and
// Help. Only items this program
// implements are listed.

// Menu items with keys are made by UI.bound from the key table
// (keys.go); menu shortcuts work wherever the keyboard focus is.

func submenu(label string, items ...*fyne.MenuItem) *fyne.MenuItem {
	it := fyne.NewMenuItem(label, nil)
	it.ChildMenu = fyne.NewMenu("", items...)
	return it
}

func sep() *fyne.MenuItem { return fyne.NewMenuItemSeparator() }

// present leaves out the nil items: those that do not apply here.
func present(items ...*fyne.MenuItem) []*fyne.MenuItem {
	return slices.DeleteFunc(items, func(it *fyne.MenuItem) bool { return it == nil })
}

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
		u.bound("new_log", "New log…", u.showChooser),
		u.bound("open_log", "Open log…", u.openLogDialog),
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
	u.bindKeys()
	settings := fyne.NewMenu("Settings", u.bound("all_settings", "All settings…", func() { u.showSettings("") }))
	return u.modal(fyne.NewMainMenu(u.logFileMenu(nil), settings, u.helpMenu(nil)))
}

func (u *UI) logMenu(v *logView) *fyne.MainMenu {
	u.bindKeys()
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
		v.u.bound("undo_clear", "Undo clear", func() { v.entry.restore() }),
		v.u.bound("clear_entry", "Clear entry", func() { v.entry.initialize() }),
		sep(),
		v.u.bound("edit_last_qso", "Edit last QSO…", v.editLastQSO),
		v.u.bound("xqso", "Exclude from score (X-QSO)", v.toggleXQSO),
		v.u.bound("note_qso", "Note on QSO…", v.noteQSO),
		sep(),
		v.u.bound("jump_to_qso", "Jump to QSO…", v.gotoQSODialog),
		v.u.bound("jump_to_newest", "Jump to newest QSO", v.gotoLastQSO),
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
	run := v.u.bound("running", "Running (CQ)", nil) // Ctrl+Tab: run ↔ S&P
	run.Checked = v.running()
	run.Action = func() {
		v.toggleRunning()
		run.Checked = v.running()
		v.u.Window.MainMenu().Refresh()
	}
	v.runItem = run
	items := []*fyne.MenuItem{
		run,
		sep(),
		v.u.bound("band_down", "Band down", func() { v.qsyBand(-1) }),
		v.u.bound("band_up", "Band up", func() { v.qsyBand(1) }),
		v.u.bound("mode_previous", "Previous mode", func() { v.entry.cycleMode(-1) }),
		v.u.bound("mode_next", "Next mode", func() { v.entry.cycleMode(1) }),
	}
	if len(v.lines) == 2 {
		items = append(items, sep(),
			v.u.bound("line_1", "Entry line 1", func() { v.focusLine(1) }),
			v.u.bound("line_2", "Entry line 2", func() { v.focusLine(2) }),
			v.u.bound("line_other", "Other entry line", v.swapLine),
			v.u.bound("tx_other", "Transmit on the other radio", v.swapTX),
			v.u.bound("stereo", "Hear both radios (stereo)", v.toggleStereo),
		)
	}
	return fyne.NewMenu("Radio", append(items,
		sep(),
		v.u.bound("antenna", "Point antenna at station", func() { v.turnAntenna(false) }),
		v.u.bound("antenna_long_path", "Point antenna, long path", func() { v.turnAntenna(true) }),
		v.u.bound("rotator_stop", "Stop rotator", v.stopAntenna),
		sep(),
		v.u.bound("reconnect", "Reconnect hardware", v.resetInterfaces),
	)...)
}

// keyerMenu is the Keyer menu: sending messages, ESM, the repeating CQ
// and the CW speed.
func (v *logView) keyerMenu() *fyne.Menu {
	var send []*fyne.MenuItem
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "INS", "PLUS"} {
		label := map[string]string{"INS": "Call and exchange (Ins)", "PLUS": "Thank and log (+)"}[k]
		if label == "" {
			send = append(send, v.u.bound("send_f"+k, "F"+k, func() { v.send(k) }))
			continue
		}
		send = append(send, fyne.NewMenuItem(label, func() { v.send(k) }))
	}
	esm := v.u.bound("esm", "Enter sends messages (ESM)", func() { v.setESM(!v.esm) })
	esm.Checked = v.esm
	v.esmItem = esm
	repeat := v.u.bound("repeat_cq", "Auto-repeat CQ", func() { v.setRepeat(!v.repeating) })
	repeat.Checked = v.repeating
	v.repeatItem = repeat
	var dual *fyne.MenuItem // nil leaves it out: one entry line
	if len(v.lines) == 2 {
		dual = v.u.bound("dual_cq", "Dual CQ", func() { v.setDualCQ(!v.dualing) })
		dual.Checked = v.dualing
		v.dualItem = dual
	}
	return fyne.NewMenu("Keyer", present(
		submenu("Send", send...),
		sep(),
		esm,
		repeat,
		dual,
		sep(),
		submenu("CW speed",
			v.u.bound("cw_speed", "Set…", v.speedDialog),
			v.u.bound("cw_slower", "Slower", func() { v.speed(-2) }),
			v.u.bound("cw_faster", "Faster", func() { v.speed(2) }),
		),
		sep(),
		v.u.bound("edit_messages", "Edit messages…", v.messagesDialog),
	)...)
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
		v.u.bound("cluster_command", "Cluster command…", v.clusterTalk),
		sep(),
		v.u.bound("spot_station", "Spot this station", v.spotEntry),
		v.u.bound("spot_myself", "Spot myself", v.selfSpot),
		sep(),
		v.u.bound("next_spot_up", "Next spot up", func() { v.nextSpot(true) }),
		v.u.bound("next_spot_down", "Next spot down", func() { v.nextSpot(false) }),
		fyne.NewMenuItem("Clear band map", v.clearBandmap),
	)
}

// teamMenu is the Team menu: operator, network chat and callsign lookup.
func (v *logView) teamMenu() *fyne.Menu {
	return fyne.NewMenu("Team",
		v.u.bound("change_operator", "Change operator…", v.operatorDialog),
		v.u.bound("chat_message", "Message to chat…", v.gabDialog),
		sep(),
		fyne.NewMenuItem("Look up callsign (QRZ / HamQTH)", v.lookup.lookupNow),
	)
}

// viewMenu toggles the movable windows (check marks show which are open)
// and saves or restores their layout.
func (v *logView) viewMenu() *fyne.Menu {
	win := func(label, id string) *fyne.MenuItem {
		it := v.u.bound("view_"+id, label, func() { v.wm.toggle(id) })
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
	chat := v.u.bound("network_chat", "Network chat", func() {
		v.wm.show(winNetwork)
		focusField(v.u.Window.Canvas(), v.network.talk)
	})
	var bandmap2 *fyne.MenuItem // nil leaves it out: one entry line
	if v.wm.byID[winBandmap2] != nil {
		bandmap2 = win("Band map 2", winBandmap2)
	}
	saveLayout := fyne.NewMenuItem("Save window layout", func() {
		if err := v.wm.save(); err != nil {
			v.u.showError(err)
			return
		}
		v.entry.setStatus("window layout saved in the log")
	})
	return fyne.NewMenu("View", present(
		win("Summary", winSummary),
		win("Rate", winRate),
		win("Multipliers", winMults),
		submenu("Statistics",
			statsItem("Activity by hour", tabStatistics),
			statsItem("Operators", tabOperators),
			statsItem("Beam headings", tabAzimuth),
		),
		sep(),
		win("Check partials", winPartials),
		win("Check N+1", winNPlusOne),
		win("Check callsign", winCheckCall),
		win("Check multipliers", winCheckMults),
		win("Station info", winLookup),
		sep(),
		win("Band map", winBandmap),
		bandmap2,
		win("World map", winWorldMap),
		win("Cluster", winCluster),
		win("Solar data", winSolar),
		win("Recorder", winRecorder),
		sep(),
		win("Network", winNetwork),
		chat,
		sep(),
		saveLayout,
		fyne.NewMenuItem("Restore window layout", v.wm.load),
		fyne.NewMenuItem("Reset window positions", v.wm.resetPositions),
	)...)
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
		fyne.NewMenuItem("Keyboard…", settings("Keyboard")),
		sep(),
		fyne.NewMenuItem("Cluster…", settings("Cluster")),
		fyne.NewMenuItem("Network and services…", settings("Network and services")),
		sep(),
		v.u.bound("all_settings", "All settings…", settings("")),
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
	text := widget.NewLabelWithStyle(keyHelp(keyBindings(u.Manager.Settings().Keys), ""), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	scroll := container.NewVScroll(text)
	scroll.SetMinSize(fyne.NewSize(600, 460))
	search := newTextEntry()
	search.SetPlaceHolder("Search keys, commands and placeholders, e.g. band, spot, {call}")
	search.OnChanged = func(q string) {
		if t := keyHelp(keyBindings(u.Manager.Settings().Keys), q); t != "" {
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
