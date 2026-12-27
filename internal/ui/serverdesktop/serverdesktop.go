// Package serverdesktop is the window of the OpenLog network server
// (cmd/openlog-server-desktop): the master log, the network settings,
// the DX clusters, the stations and the chat. It only presents
// internal/server; the headless server's web admin page
// (internal/ui/serverweb) offers the same.
package serverdesktop

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/desktop"
	"github.com/muumif/openlog/internal/ui/icon"
	"github.com/muumif/openlog/internal/update"
)

// AppName is the window title.
const AppName = "OpenLog Server"

const appID = "io.github.muumif.openlog.server"

// UI is the server window.
type UI struct {
	App    fyne.App
	Window fyne.Window
	srv    *server.Server

	status      *widget.Label
	updateNote  *fyne.Container // the newer release, when one is out
	shownUpdate string          // the version updateNote shows
	startStop   *widget.Button
	logPath     *widget.Label // the master log's file, on one line
	logInfo     *widget.Label
	stations    *widget.Label
	pairs       *fyne.Container // the paired stations, a row each
	pairsShown  []server.RadioPair
	pairIDs     []string // the stations offered in pairStation and pairFrom
	pairStation *widget.SelectEntry
	pairFrom    *widget.SelectEntry
	clusters    *fyne.Container
	clusterRows []*widget.Label        // the text of each row of clusters
	clusterCfgs []server.ClusterConfig // what the rows were made for
	clusterOut  *desktop.LineOutput
	cmdNode     *widget.Select
	spotModes   *widget.Button // the Clusters tab's settings menu: the modes passed on
	chat        *widget.Label
	chatBox     *container.Scroll
	net         netForm
	newLog      *desktop.NewLogCard

	warning  string // the last problem, shown until warnedAt + warnFor
	warnedAt time.Time

	pendingMu sync.Mutex
	pending   map[string]bool // refreshes waiting, by later's key

	// runLoop starts the event pump, runTask a background job such as
	// the update check (tests replace them).
	runLoop, runTask func(func())
	// runAfter calls a function on another goroutine after a pause
	// (tests replace it).
	runAfter func(time.Duration, func())
}

type netForm struct {
	name, listen, password, spotAge *widget.Entry
	discovery, autoStart, liveScore *widget.Check
	backup, checkUpdates            *widget.Check
}

// New makes the server window.
func New(srv *server.Server) *UI {
	a := fyneapp.NewWithID(appID)
	a.SetIcon(fyne.NewStaticResource("icon.png", icon.PNG(256)))
	a.Settings().SetTheme(desktop.Theme())
	return newUI(a, srv)
}

func newUI(a fyne.App, srv *server.Server) *UI {
	u := &UI{App: a, Window: a.NewWindow(AppName), srv: srv, runLoop: func(f func()) { go f() }, runTask: func(f func()) { go f() },
		runAfter: func(d time.Duration, f func()) { time.AfterFunc(d, f) }, pending: map[string]bool{}}
	u.Window.SetMaster()
	u.Window.Resize(fyne.NewSize(1100, 760))
	u.build()
	return u
}

// Run shows the window until it is closed.
func (u *UI) Run() {
	u.start()
	u.Window.ShowAndRun()
}

// start fills the window and follows the server's events.
func (u *UI) start() {
	u.refresh()
	u.refreshClusterLines()
	ch := u.srv.Events.Subscribe()
	u.runLoop(func() {
		for ev := range ch {
			u.handle(ev)
		}
	})
}

// handle follows one server event (off the UI thread).
func (u *UI) handle(ev app.Event) {
	switch ev.Type {
	case server.EventClusterLine:
		u.later("lines", u.refreshClusterLines)
		return
	case server.EventWarning:
		msg := fmt.Sprint(ev.Data)
		fyne.Do(func() { u.warning, u.warnedAt = msg, time.Now() })
	}
	u.later("state", u.refresh)
}

// later coalesces bursts of events (a skimmer feed's lines) into one call
// of fn on the UI thread, 200 ms after the first. The next one is taken
// only when fn starts: Fyne's queue has no limit, so work must not be
// added to it faster than the window gets it done.
func (u *UI) later(key string, fn func()) {
	u.pendingMu.Lock()
	defer u.pendingMu.Unlock()
	if u.pending[key] {
		return
	}
	u.pending[key] = true
	u.runAfter(200*time.Millisecond, func() {
		fyne.Do(func() {
			u.pendingMu.Lock()
			delete(u.pending, key)
			u.pendingMu.Unlock()
			fn()
		})
	})
}

func (u *UI) showError(err error) { dialog.ShowError(err, u.Window) }

func (u *UI) build() {
	title := widget.NewLabelWithStyle(AppName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameHeadingText
	u.status = widget.NewLabel("")
	u.status.Truncation = fyne.TextTruncateEllipsis
	u.startStop = widget.NewButtonWithIcon("Start server", theme.MediaPlayIcon(), u.toggle)
	u.startStop.Importance = widget.HighImportance
	header := container.NewBorder(nil, nil, title, u.startStop, u.status)
	u.updateNote = container.NewVBox()
	tabs := container.NewAppTabs(
		container.NewTabItem("Log", u.logTab()),
		container.NewTabItem("Network", u.networkTab()),
		container.NewTabItem("Clusters", u.clustersTab()),
		container.NewTabItem("Stations", u.stationsTab()),
		container.NewTabItem("Chat", u.chatTab()),
	)
	u.Window.SetContent(container.NewBorder(container.NewVBox(header, u.updateNote, widget.NewSeparator()), nil, nil, nil, tabs))
}

func (u *UI) toggle() {
	if u.srv.Status().Running {
		u.srv.Stop()
	} else if err := u.srv.Start(); err != nil {
		u.showError(err)
	}
	u.refresh()
}

// ---- Log ----

func (u *UI) logTab() fyne.CanvasObject {
	u.logPath = widget.NewLabel("")
	u.logPath.Truncation = fyne.TextTruncateEllipsis
	u.logInfo = widget.NewLabel("")
	openPath := widget.NewEntry()
	openPath.SetPlaceHolder("/path/to/contest.opl")
	open := widget.NewButtonWithIcon("Open log…", theme.FolderOpenIcon(), func() {
		d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
			if err != nil || r == nil {
				return
			}
			r.Close()
			u.openLog(r.URI().Path())
		}, u.Window)
		d.Resize(fyne.NewSize(900, 600))
		d.Show()
	})

	var contests []desktop.ContestChoice
	for _, c := range u.srv.Contests() {
		contests = append(contests, desktop.ContestChoice{ID: c.ID, Name: c.Name, General: c.General})
	}
	// The same contest picker and station dialog as the logger's log
	// chooser.
	u.newLog = desktop.NewNewLogCard(desktop.NewLogOptions{
		Window:      u.Window,
		Contests:    contests,
		Category:    "MULTI-OP",
		DefaultPath: u.srv.DefaultLogPath,
		Create:      u.createLog,
		OnError:     u.showError,
	})
	openCard := desktop.Panel("Master log", "The log every station's copy follows",
		container.NewVBox(u.logPath, u.logInfo, container.NewBorder(nil, nil, nil, open, openPath)))
	openPath.OnSubmitted = u.openLog
	return container.NewPadded(container.NewGridWithColumns(2, container.NewVBox(openCard), u.newLog.Content))
}

func (u *UI) openLog(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if err := u.srv.OpenLog(strings.TrimSpace(path)); err != nil {
		u.showError(err)
	}
	u.refresh()
}

func (u *UI) createLog(path, contestID string, st scoring.Station) error {
	if path == "" {
		path = u.srv.DefaultLogPath(contestID)
	}
	if err := u.srv.CreateLog(path, contestID, st); err != nil {
		return err
	}
	u.newLog.Reset()
	u.refresh()
	return nil
}

// ---- Network ----

func (u *UI) networkTab() fyne.CanvasObject {
	n := &u.net
	n.name, n.listen, n.password, n.spotAge = widget.NewEntry(), widget.NewEntry(), widget.NewPasswordEntry(), widget.NewEntry()
	n.listen.SetPlaceHolder(":9888")
	n.password.SetPlaceHolder("none: any station on the network may join")
	n.discovery = widget.NewCheck("Stations on this network find the server", nil)
	n.autoStart = widget.NewCheck("Serve as soon as the program starts", nil)
	n.liveScore = widget.NewCheck("Post the score to contestonlinescore.com", nil)
	n.backup = widget.NewCheck("Back up the log every 10 minutes", nil)
	n.checkUpdates = widget.NewCheck("Check for updates at start", nil)
	cfg := u.srv.Config()
	n.name.SetText(cfg.Name)
	n.listen.SetText(cfg.Listen)
	n.password.SetText(cfg.Password)
	n.spotAge.SetText(strconv.Itoa(cfg.SpotAgeMin))
	n.discovery.SetChecked(cfg.Discovery)
	n.autoStart.SetChecked(cfg.AutoStart)
	n.liveScore.SetChecked(cfg.LiveScore.Enabled)
	n.backup.SetChecked(cfg.AutoBackup.Enabled)
	n.checkUpdates.SetChecked(cfg.CheckUpdates)
	save := widget.NewButtonWithIcon("Save", theme.DocumentSaveIcon(), u.saveNetwork)
	check := widget.NewButtonWithIcon("Check for updates", theme.DownloadIcon(), u.checkUpdates)
	form := widget.NewForm(
		widget.NewFormItem("Server name", n.name),
		widget.NewFormItem("Listen address", n.listen),
		widget.NewFormItem("Password", n.password),
		widget.NewFormItem("", n.discovery),
		widget.NewFormItem("", n.autoStart),
		widget.NewFormItem("Spot age (minutes)", n.spotAge),
		widget.NewFormItem("", n.liveScore),
		widget.NewFormItem("", n.backup),
		widget.NewFormItem("", n.checkUpdates),
	)
	note := widget.NewLabel("The password keeps casual visitors out of a contest LAN; it does not encrypt the traffic. Do not open the port to the internet.")
	note.Wrapping = fyne.TextWrapWord
	note.Importance = widget.LowImportance
	return container.NewVScroll(container.NewVBox(form, note, container.NewHBox(check, layout.NewSpacer(), save)))
}

func (u *UI) saveNetwork() {
	n := &u.net
	cfg := u.srv.Config()
	cfg.Name = strings.TrimSpace(n.name.Text)
	cfg.Listen = strings.TrimSpace(n.listen.Text)
	if cfg.Listen == "" {
		cfg.Listen = fmt.Sprintf(":%d", network.DefaultPort)
	}
	cfg.Password = n.password.Text
	if age, err := strconv.Atoi(strings.TrimSpace(n.spotAge.Text)); err == nil && age > 0 {
		cfg.SpotAgeMin = age
	}
	cfg.Discovery, cfg.AutoStart = n.discovery.Checked, n.autoStart.Checked
	cfg.LiveScore.Enabled, cfg.AutoBackup.Enabled = n.liveScore.Checked, n.backup.Checked
	cfg.CheckUpdates = n.checkUpdates.Checked
	if err := u.srv.SetConfig(cfg); err != nil {
		u.showError(err)
	}
	u.refresh()
}

// ---- Clusters ----

func (u *UI) clustersTab() fyne.CanvasObject {
	u.clusters = container.NewVBox()
	node := widget.NewSelectEntry(server.KnownNodes())
	node.SetPlaceHolder("node name or host:port")
	login := widget.NewEntry()
	login.SetPlaceHolder("login call (default: the log's)")
	add := widget.NewButtonWithIcon("Add cluster", theme.ContentAddIcon(), func() {
		name := strings.TrimSpace(node.Text)
		if name == "" {
			return
		}
		u.changeClusters(func(cs []server.ClusterConfig) []server.ClusterConfig {
			return append(cs, server.ClusterConfig{Node: name, LoginCall: strings.ToUpper(strings.TrimSpace(login.Text)), Enabled: true})
		})
		node.SetText("")
		login.SetText("")
	})
	u.clusterOut = desktop.NewLineOutput()
	u.cmdNode = widget.NewSelect(nil, nil)
	cmd := widget.NewEntry()
	cmd.SetPlaceHolder("command, e.g. SH/DX 20")
	cmd.OnSubmitted = func(line string) {
		node := u.cmdNode.Selected
		if node == "first connected" {
			node = ""
		}
		if err := u.srv.ClusterCommand(node, line); err != nil {
			u.status.SetText(err.Error())
			return
		}
		cmd.SetText("")
	}
	u.spotModes = widget.NewButtonWithIcon("", theme.SettingsIcon(), nil)
	u.spotModes.OnTapped = func() {
		widget.ShowPopUpMenuAtRelativePosition(u.spotMenu(), u.Window.Canvas(),
			fyne.NewPos(0, u.spotModes.Size().Height), u.spotModes)
	}
	addRow := container.NewBorder(nil, nil, nil, container.NewHBox(add, u.spotModes), container.NewGridWithColumns(2, node, login))
	top := container.NewVBox(u.clusters, addRow, widget.NewSeparator())
	return container.NewBorder(top, container.NewBorder(nil, nil, u.cmdNode, nil, cmd), nil, nil, u.clusterOut)
}

// spotMenu is the Clusters tab's settings menu: the modes whose spots
// are passed on to the stations, with check marks.
func (u *UI) spotMenu() *fyne.Menu {
	hide := cluster.ModeFilter(u.srv.Config().HideSpotModes)
	items := make([]*fyne.MenuItem, 0, len(cluster.Modes)+2)
	for _, m := range cluster.Modes {
		it := fyne.NewMenuItem("Pass on "+cluster.ModeLabel(m)+" spots", func() {
			if slices.Contains(hide, m) {
				u.setSpotModes(slices.DeleteFunc(slices.Clone(hide), func(s string) bool { return s == m }))
			} else {
				u.setSpotModes(append(slices.Clone(hide), m))
			}
		})
		it.Checked = hide.Pass(m)
		items = append(items, it)
	}
	all := fyne.NewMenuItem("Pass on spots of all modes", func() { u.setSpotModes(nil) })
	all.Disabled = len(hide) == 0
	return fyne.NewMenu("", append(items, fyne.NewMenuItemSeparator(), all)...)
}

// setSpotModes saves the modes whose spots are not passed on.
func (u *UI) setSpotModes(hide []string) {
	cfg := u.srv.Config()
	cfg.HideSpotModes = hide
	if err := u.srv.SetConfig(cfg); err != nil {
		u.showError(err)
	}
	u.refresh()
}

// spotModesText is the settings button's caption: which modes pass.
func spotModesText(hide cluster.ModeFilter) string {
	if len(hide) == 0 {
		return "Spots: all modes"
	}
	var pass []string
	for _, m := range cluster.Modes {
		if hide.Pass(m) {
			pass = append(pass, strings.SplitN(cluster.ModeLabel(m), " ", 2)[0])
		}
	}
	if len(pass) == 0 {
		return "Spots: none"
	}
	return "Spots: " + strings.Join(pass, ", ")
}

func (u *UI) changeClusters(change func([]server.ClusterConfig) []server.ClusterConfig) {
	cfg := u.srv.Config()
	cfg.Clusters = change(append([]server.ClusterConfig(nil), cfg.Clusters...))
	if err := u.srv.SetConfig(cfg); err != nil {
		u.showError(err)
	}
	u.refresh()
}

// refreshClusters shows the state of the nodes.
func (u *UI) refreshClusters() {
	cfg := u.srv.Config()
	cfgs, sts := cfg.Clusters, u.srv.Clusters()
	if u.clusterCfgs == nil || !slices.Equal(cfgs, u.clusterCfgs) {
		u.buildClusterRows(cfgs)
	}
	for i, label := range u.clusterRows {
		c, st := cfgs[i], server.ClusterStatus{State: server.ClusterOff}
		if i < len(sts) {
			st = sts[i]
		}
		login := c.LoginCall
		if login == "" {
			login = "log call"
		}
		text := fmt.Sprintf("%s   (%s)   %s, %d spots", c.Node, login, st.State, st.Spots)
		if st.Err != "" {
			text += " — " + st.Err
		}
		label.Importance = widget.MediumImportance
		if st.State == server.ClusterWaiting {
			label.Importance = widget.WarningImportance
		}
		setText(label, text)
	}
	if t := spotModesText(cfg.HideSpotModes); u.spotModes.Text != t {
		u.spotModes.SetText(t)
	}
}

// buildClusterRows makes a row with its buttons for every configured
// node. The rows stay until the configuration changes, so that a button
// is not replaced while it is being clicked.
func (u *UI) buildClusterRows(cfgs []server.ClusterConfig) {
	u.clusterCfgs = append([]server.ClusterConfig{}, cfgs...)
	u.clusterRows = nil
	u.clusters.RemoveAll()
	if len(cfgs) == 0 {
		hint := widget.NewLabel("No cluster yet: add one below. Every enabled cluster is connected at once; their spots reach the stations once.")
		hint.Wrapping = fyne.TextWrapWord
		hint.Importance = widget.LowImportance
		u.clusters.Add(hint)
	}
	nodes := []string{"first connected"}
	for i, c := range cfgs {
		i := i
		label := widget.NewLabel("")
		label.Truncation = fyne.TextTruncateEllipsis
		u.clusterRows = append(u.clusterRows, label)
		toggle := "Disable"
		if !c.Enabled {
			toggle = "Enable"
		}
		u.clusters.Add(container.NewBorder(nil, nil, nil, container.NewHBox(
			widget.NewButton(toggle, func() {
				u.changeClusters(func(cs []server.ClusterConfig) []server.ClusterConfig { cs[i].Enabled = !cs[i].Enabled; return cs })
			}),
			widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
				u.changeClusters(func(cs []server.ClusterConfig) []server.ClusterConfig { return append(cs[:i], cs[i+1:]...) })
			}),
		), label))
		nodes = append(nodes, c.Node)
	}
	sel := u.cmdNode.Selected
	u.cmdNode.SetOptions(nodes)
	if sel == "" {
		sel = nodes[0]
	}
	u.cmdNode.SetSelected(sel)
}

// clusterKeep bounds the lines shown.
const clusterKeep = 300

// refreshClusterLines shows the latest output of the nodes.
func (u *UI) refreshClusterLines() {
	ls := u.srv.ClusterLines()
	if len(ls) > clusterKeep {
		ls = ls[len(ls)-clusterKeep:]
	}
	lines := make([]string, len(ls))
	for i, l := range ls {
		lines[i] = l.Node + ": " + l.Text
	}
	u.clusterOut.SetLines(lines)
}

// ---- Stations, Chat ----

func (u *UI) stationsTab() fyne.CanvasObject {
	u.stations = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	head := widget.NewLabelWithStyle("Radio pairing", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	hint := widget.NewLabel("Paired stations see each other's call as it is typed; a station without a radio follows the other's frequency and mode.")
	hint.Importance = widget.LowImportance
	u.pairs = container.NewVBox()
	u.pairStation, u.pairFrom = widget.NewSelectEntry(nil), widget.NewSelectEntry(nil)
	u.pairStation.SetPlaceHolder("station, e.g. RUN2")
	u.pairFrom.SetPlaceHolder("follows, e.g. RUN1")
	add := widget.NewButtonWithIcon("Pair", theme.ContentAddIcon(), func() {
		if strings.TrimSpace(u.pairStation.Text) == "" || strings.TrimSpace(u.pairFrom.Text) == "" {
			return
		}
		if u.pairRadio(u.pairStation.Text, u.pairFrom.Text) {
			u.pairStation.SetText("")
			u.pairFrom.SetText("")
		}
	})
	pairing := container.NewVBox(widget.NewSeparator(), container.NewHBox(head, hint), u.pairs,
		container.NewBorder(nil, nil, nil, add, container.NewGridWithColumns(2, u.pairStation, u.pairFrom)))
	return container.NewBorder(nil, pairing, nil, nil, container.NewVScroll(u.stations))
}

// pairRadio makes a station follow another's radio ("" ends it) and
// reports whether the server took it.
func (u *UI) pairRadio(station, from string) bool {
	err := u.srv.PairRadio(station, from)
	if err != nil {
		u.showError(err)
	}
	u.refresh()
	return err == nil
}

// refreshPairs shows the paired stations. The rows and the choices are
// made again only when they changed, not whenever a station tunes.
func (u *UI) refreshPairs() {
	var ids []string
	for _, s := range u.srv.Stations() {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, u.pairIDs) {
		u.pairIDs = ids
		u.pairStation.SetOptions(ids)
		u.pairFrom.SetOptions(ids)
	}
	pairs := u.srv.RadioPairs()
	if slices.Equal(pairs, u.pairsShown) {
		return
	}
	u.pairsShown = pairs
	u.pairs.RemoveAll()
	for _, p := range pairs {
		u.pairs.Add(container.NewBorder(nil, nil, nil,
			widget.NewButtonWithIcon("", theme.DeleteIcon(), func() { u.pairRadio(p.Station, "") }),
			widget.NewLabel(p.Station+" follows "+p.From)))
	}
}

func (u *UI) chatTab() fyne.CanvasObject {
	u.chat = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	u.chat.Wrapping = fyne.TextWrapWord
	u.chatBox = container.NewVScroll(u.chat)
	to, text := widget.NewEntry(), widget.NewEntry()
	to.SetPlaceHolder("all stations")
	text.SetPlaceHolder("message from the server")
	send := func() {
		if err := u.srv.SendChat(to.Text, text.Text); err != nil {
			u.showError(err)
			return
		}
		text.SetText("")
	}
	text.OnSubmitted = func(string) { send() }
	bar := container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(140, to.MinSize().Height), to),
		widget.NewButtonWithIcon("Send", theme.MailSendIcon(), send), text)
	return container.NewBorder(nil, bar, nil, nil, u.chatBox)
}

// warnFor is how long a problem stays in the status line.
const warnFor = time.Minute

// setText changes a label's text if it is different, and reports whether
// it was: laying out a long text again takes tens of milliseconds.
func setText(l *widget.Label, text string) bool {
	if l.Text == text {
		return false
	}
	l.SetText(text)
	return true
}

// refresh shows the server's current state. It runs whenever a station
// tunes, so it touches only what changed.
func (u *UI) refresh() {
	st := u.srv.Status()
	switch {
	case st.Log == "":
		u.status.SetText("No log open: open or create the master log (Log tab), then start the server.")
	case st.Running:
		u.status.SetText(fmt.Sprintf("Serving on %s — %s — %s — %d QSOs, %.0f points — %d stations", st.Listen, st.Contest, st.Call, st.QSOs, st.Score, st.Stations))
	default:
		text := fmt.Sprintf("Stopped — %s — %s — %d QSOs", st.Contest, st.Call, st.QSOs)
		if st.Err != "" {
			text += " — " + st.Err
		}
		u.status.SetText(text)
	}
	if u.warning != "" && time.Since(u.warnedAt) < warnFor {
		u.status.SetText(u.warning)
	}
	switch {
	case st.Running && u.startStop.Text != "Stop server":
		u.startStop.Text, u.startStop.Icon = "Stop server", theme.MediaStopIcon()
		u.startStop.Importance = widget.MediumImportance
		u.startStop.Refresh()
	case !st.Running && u.startStop.Text != "Start server":
		u.startStop.Text, u.startStop.Icon = "Start server", theme.MediaPlayIcon()
		u.startStop.Importance = widget.HighImportance
		u.startStop.Refresh()
	}
	if st.Log == "" {
		u.logPath.SetText("No log open.")
		u.logInfo.SetText("")
	} else {
		u.logPath.SetText(st.Log)
		u.logInfo.SetText(fmt.Sprintf("%s, %s: %d QSOs, %.0f points", st.Contest, st.Call, st.QSOs, st.Score))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%-10s %-8s %4s %-5s %9s %-6s %5s  %s\n", "Station", "Op", "Band", "Mode", "kHz", "", "QSOs", "Address")
	for _, s := range u.srv.Stations() {
		role := "S&P"
		if s.Running {
			role = "RUN"
		}
		if s.TX {
			role += " TX"
		}
		if !s.Online {
			role = "off"
		}
		fmt.Fprintf(&b, "%-10s %-8s %4s %-5s %9.1f %-6s %5d  %s\n", s.ID, s.Operator, s.Band, s.Mode, network.KHzOf(s.FreqHz), role, s.QSOs, s.Addr)
	}
	if len(u.srv.Stations()) == 0 {
		b.WriteString("No station has joined yet. Stations join from their log chooser (Network servers).\n")
	}
	setText(u.stations, strings.TrimRight(b.String(), "\n"))
	u.refreshPairs()

	var cb strings.Builder
	for _, m := range u.srv.Chat() {
		to := ""
		if m.To != "" {
			to = "→" + m.To
		}
		fmt.Fprintf(&cb, "%s %s%s: %s\n", m.Time.UTC().Format("15:04"), m.From, to, m.Text)
	}
	if setText(u.chat, strings.TrimRight(cb.String(), "\n")) {
		u.chatBox.Refresh()
		u.chatBox.ScrollToBottom()
	}

	u.refreshUpdate()
	u.refreshClusters()
}

// ---- Update check ----

// refreshUpdate shows the newer release the update check found, with a
// download button, under the header.
func (u *UI) refreshUpdate() {
	rel, ok := u.srv.NewerRelease()
	if !ok || rel.Version == u.shownUpdate {
		return
	}
	u.shownUpdate = rel.Version
	get := widget.NewButton("Download…", func() { u.openURL(rel.URL) })
	get.Importance = widget.HighImportance
	u.updateNote.Objects = []fyne.CanvasObject{container.NewHBox(widget.NewLabel(updateText(rel)), get)}
	u.updateNote.Refresh()
}

// updateText announces a newer release.
func updateText(rel update.Release) string {
	return export.ProgramName + " " + rel.Version + " is available (this is " + export.ProgramVersion + ")."
}

// checkUpdates is the Network tab's Check for updates: asks GitHub now
// and says whether a newer release is out, with its notes.
func (u *UI) checkUpdates() {
	u.runTask(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := u.srv.CheckUpdate(ctx, true)
		fyne.Do(func() { u.showUpdateResult(res, err) })
	})
}

func (u *UI) showUpdateResult(res update.Result, err error) {
	if err != nil {
		u.showError(err)
		return
	}
	u.refreshUpdate()
	if !res.Newer {
		dialog.ShowInformation("Check for updates", export.ProgramName+" "+res.Current+" is the latest version.", u.Window)
		return
	}
	head := widget.NewLabelWithStyle(updateText(res.Latest), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	scroll := container.NewVScroll(desktop.ReleaseNotes(res.Latest.Notes))
	scroll.SetMinSize(fyne.NewSize(520, 260))
	dialog.ShowCustomConfirm("Check for updates", "Download…", "Later", container.NewBorder(head, nil, nil, nil, scroll),
		func(ok bool) {
			if ok {
				u.openURL(res.Latest.URL)
			}
		}, u.Window)
}

func (u *UI) openURL(link string) {
	if l, err := url.Parse(link); err == nil && link != "" {
		if err := u.App.OpenURL(l); err != nil {
			u.showError(err)
		}
	}
}
