package desktop

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/network"
)

// logView is the logging window for one open log. Session events arrive
// on a goroutine and are applied on the UI thread with fyne.Do.
type logView struct {
	u       *UI
	ses     *app.Session
	st      *app.Station
	content fyne.CanvasObject
	esm     bool // Enter Sends Message

	lastMenu *fyne.Menu // the right-click menu shown last (popMenu), for tests

	cols []column // log and entry line columns

	scoreLbl, radioLbl, opLbl, clockLbl *widget.Label
	radio2Lbl, stereoLbl                *widget.Label   // line 2's radio and the stereo mark, with two entry lines
	statusLbl                           *widget.Label   // the entry lines' status text, in the status strip
	bandLbl                             *widget.Label   // the band change rule; nil when the contest has none
	contestLbl                          *widget.Label   // the contest clock; nil when the contest's times are not known
	statusBar                           *fyne.Container // status strip, re-laid out when its texts grow
	modeBtn                             *widget.Button

	entry              *entryLine   // the entry line with the keyboard
	lines              []*entryLine // the entry lines: one, or one per radio (SO2V, SO2R)
	log                *logTable
	partner            *partnerLine // what the partner stations are typing
	partials, nplusone *checkPanel
	summary            *summaryPanel
	rate               *ratePanel
	mults              *multsPanel
	bandmap            *bandmapPanel
	bandmap2           *bandmapPanel // line 2's band map, nil with one entry line
	cluster            *clusterPanel
	network            *networkPanel
	lookup             *lookupPanel
	stats              *statsPanel
	checkCall          *checkCallPanel
	checkMults         *checkMultsPanel
	worldMap           *worldMapPanel
	solar              *solarPanel
	recorder           *recorderPanel

	logArea    fyne.CanvasObject // log + entry line, the fixed background
	logBlock   fyne.CanvasObject // the recent QSOs and entry lines, docked at the bottom left
	wm         *windowManager    // movable windows above it
	runItem    *fyne.MenuItem    // Radio → Running (CQ)
	esmItem    *fyne.MenuItem    // Keyer → Enter sends messages (ESM)
	repeatItem *fyne.MenuItem    // Keyer → Auto-repeat CQ
	repeating  bool              // CQ repeat loop running (RPT)
	repeatLine *entryLine        // the line the CQ repeat loop sends from
	repeatSeq  int               // invalidates pending repeats when restarted
	dualItem   *fyne.MenuItem    // Keyer → Dual CQ, nil with one entry line
	dualing    bool              // dual CQ running: CQ on one radio, then the other
	dualSeq    int               // invalidates a dual CQ's pending steps when stopped
	chords     []fyne.Shortcut   // entry chords registered on the canvas
	bandFreq   map[string]float64

	events  chan app.Event
	quit    chan struct{}
	pending map[string]bool // coalesced refreshes waiting to run
}

func newLogView(u *UI, ses *app.Session, st *app.Station) *logView {
	v := &logView{u: u, ses: ses, st: st, esm: u.Manager.Settings().ESM, pending: map[string]bool{}, bandFreq: map[string]float64{}}
	v.cols = logColumns(ses, u.Manager.Settings(), st.Lines())

	v.scoreLbl = widget.NewLabelWithStyle("Score 0", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	v.scoreLbl.Importance = widget.HighImportance
	v.radioLbl = widget.NewLabel(noRadio)
	v.radio2Lbl = widget.NewLabel("")
	v.stereoLbl = widget.NewLabel("")
	v.statusLbl = widget.NewLabel("")
	v.statusLbl.Importance = widget.WarningImportance
	v.statusLbl.Truncation = fyne.TextTruncateEllipsis
	v.opLbl = widget.NewLabel("")
	v.clockLbl = widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Monospace: true})
	if _, ok := ses.BandChangeRule(); ok {
		v.bandLbl = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	}
	if ses.HasClock() {
		v.contestLbl = widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Monospace: true})
		v.contestLbl.Hide()
	}
	v.modeBtn = widget.NewButton("", v.toggleRunning)
	v.modeBtn.Importance = widget.HighImportance
	v.updateOperator()

	for n := 1; n <= st.Lines(); n++ {
		v.lines = append(v.lines, newEntryLine(v, n, v.statusLbl))
	}
	v.entry = v.lines[0]
	if st.Lines() == 2 {
		v.radioLbl.SetText(v.noCAT(1))
		v.radio2Lbl.SetText(v.noCAT(2))
	}
	v.updateModeButton() // the entry line's radio
	v.log = newLogTable(v, u.Manager.Settings().LogFields.Lines)
	v.partials = newCheckPanel(v)
	v.nplusone = newCheckPanel(v)
	v.summary = newSummaryPanel(v)
	v.rate = newRatePanel(v)
	v.mults = newMultsPanel(v)
	v.bandmap = newBandmapPanel(v, 0)
	if v.st.Lines() == 2 {
		v.bandmap2 = newBandmapPanel(v, 2)
	}
	v.cluster = newClusterPanel(v)
	v.network = newNetworkPanel(v)
	v.lookup = newLookupPanel(v)
	v.stats = newStatsPanel(v)
	v.checkCall = newCheckCallPanel(v)
	v.checkMults = newCheckMultsPanel(v)
	v.worldMap = newWorldMapPanel(v)
	v.solar = newSolarPanel(v)
	v.recorder = newRecorderPanel(v)
	v.partner = newPartnerLine(v)

	// The main window: toolbar, the log with the entry line as its last
	// row fixed in the background, movable windows above it (check
	// partials, check N+1, summary, band map…) and the status strip.
	// The log block (recent QSOs, entry line, info line) is docked at the
	// bottom left; the area above it is free for the windows.
	gap := func(h float32) fyne.CanvasObject { return container.New(&fixedHeight{h}) }
	logBlock := container.New(layout.NewCustomPaddedLayout(0, 4, 14, 14),
		container.NewVBox(v.indented(v.log.content), gap(6), widget.NewSeparator(), v.indented(v.partner.text), gap(4), v.entryLines()))
	v.logBlock = logBlock
	v.logArea = container.NewBorder(nil, container.NewHBox(logBlock), nil, nil, layout.NewSpacer())
	v.wm = newWindowManager(v, v.logArea)
	// Ids after the title keep layouts saved by earlier versions in place.
	// By default the check windows and band map fill the right, summary and
	// the others the space above the log block.
	const side, top = 0.62, 0.6
	v.wm.add(winPartials, "Check partials", 2, v.partials.content, rect{side, 0, 1 - side, 0.3}, true)
	v.wm.add(winNPlusOne, "Check N+1", 3, v.nplusone.content, rect{side, 0.3, 1 - side, 0.17}, true)
	v.wm.add(winSummary, "Summary", 4, v.summary.content, rect{0, 0, 0.3, top}, true)
	v.wm.add(winBandmap, "Band map", 5, v.bandmap.content, rect{side, 0.47, 1 - side, 0.53}, true)
	if v.bandmap2 != nil {
		v.wm.add(winBandmap2, "Band map 2", 17, v.bandmap2.content, rect{side - 0.2, 0.47, 0.2, 0.53}, false)
		v.wm.byID[winBandmap2].onOpen = v.bandmapOpened
		v.wm.byID[winBandmap2].onClose = v.bandmapOpened
	}
	v.wm.add(winMults, "Multipliers", 6, v.mults.content, rect{0.2, 0, side - 0.2, top}, false)
	v.wm.add(winRate, "Rate", 7, v.rate.content, rect{0.3, 0, side - 0.3, 0.36}, false)
	v.wm.byID[winRate].onOpen = v.rate.refresh
	v.wm.add(winCluster, "Cluster", 8, v.cluster.content, rect{0, 0, side, top}, false)
	v.wm.byID[winCluster].onOpen = v.cluster.refresh
	v.wm.add(winNetwork, "Network", 9, v.network.content, rect{0.3, top / 2, side - 0.3, top / 2}, false)
	v.wm.add(winLookup, "Station info", 10, v.lookup.content, rect{0.3, 0, side - 0.3, 0.2}, true)
	v.wm.add(winStats, "Statistics", 11, v.stats.content, rect{0, 0, side, top}, false)
	v.wm.add(winCheckCall, "Check callsign", 12, v.checkCall.content, rect{0.3, 0.2, side - 0.3, 0.17}, true)
	v.wm.add(winCheckMults, "Check multipliers", 13, v.checkMults.content, rect{0.3, 0.37, side - 0.3, 0.23}, true)
	v.wm.add(winWorldMap, "World map", 14, v.worldMap.content, rect{0.3, 0, side - 0.3, 0.3}, false)
	v.wm.byID[winWorldMap].onOpen = v.worldMap.opened
	v.wm.add(winSolar, "Solar data", 15, v.solar.content, rect{0.3, 0, side - 0.3, top}, false)
	v.wm.byID[winSolar].onOpen = v.solar.refresh
	v.wm.add(winRecorder, "Recorder", 16, v.recorder.content, rect{0.3, 0.36, side - 0.3, 0.16}, false)
	v.wm.byID[winRecorder].onOpen = v.recorder.refresh
	v.statusBar = container.NewBorder(nil, nil, nil, container.NewHBox(v.statusItems()...), v.statusLbl)
	statusBar := v.statusBar
	v.content = container.NewBorder(
		container.NewVBox(container.NewHScroll(v.toolbar()), widget.NewSeparator()),
		container.NewVBox(widget.NewSeparator(), statusBar),
		nil, nil, v.wm.content)
	return v
}

// statusItems are the right-hand cells of the status strip: frequency
// and mode (unless they are log columns), the current period, radio,
// Run/S&P, operator, score and UTC.
func (v *logView) statusItems() []fyne.CanvasObject {
	items := []fyne.CanvasObject{}
	add := func(o fyne.CanvasObject) { items = append(items, widget.NewSeparator(), o) }
	fixed := func(o fyne.CanvasObject, w float32) fyne.CanvasObject {
		return container.NewGridWrap(fyne.NewSize(w, o.MinSize().Height), o)
	}
	if !hasColumn(v.cols, "freq") {
		add(container.NewHBox(widget.NewLabel("Freq"), fixed(v.entry.freq, 96)))
	}
	if !hasColumn(v.cols, "mode") && len(v.lines) == 1 {
		// With two lines each radio's mode is in its status (Radio 1:
		// 14025.0 CW); the keys and the call field change it.
		add(fixed(v.entry.mode, 84))
	}
	if p := v.ses.Rules.Periods; p.LengthMin > 0 && p.Auto {
		add(v.entry.periodInfo)
	}
	if v.bandLbl != nil {
		add(v.bandLbl)
	}
	add(v.radioLbl)
	if len(v.lines) == 2 {
		add(v.radio2Lbl)
		items = append(items, v.stereoLbl)
	}
	for _, o := range []fyne.CanvasObject{v.modeBtn, v.opLbl, v.scoreLbl} {
		add(o)
	}
	if v.contestLbl != nil {
		add(v.contestLbl)
	}
	add(v.clockLbl)
	return items
}

// toolbar is the main toolbar: log files, band change, messages and
// spots, and the windows.
func (v *logView) toolbar() fyne.CanvasObject {
	button := func(label string, icon fyne.Resource, action func()) fyne.CanvasObject {
		b := widget.NewButtonWithIcon(label, icon, action)
		b.Importance = widget.LowImportance
		return b
	}
	window := func(label string, icon fyne.Resource, open func()) fyne.CanvasObject {
		return button(label, icon, func() { open(); v.entry.focusCall() })
	}
	return container.NewHBox(
		button("New", theme.DocumentCreateIcon(), v.u.showChooser),
		button("Open", theme.FolderOpenIcon(), v.u.openLogDialog),
		button("Close", theme.CancelIcon(), v.u.closeLog),
		widget.NewSeparator(),
		window("Band", theme.MoveDownIcon(), func() { v.qsyBand(-1) }),
		window("Band", theme.MoveUpIcon(), func() { v.qsyBand(1) }),
		widget.NewSeparator(),
		button("Chat", theme.MailSendIcon(), v.gabDialog),
		button("Cluster cmd", theme.MailComposeIcon(), v.clusterTalk),
		window("Spot", theme.UploadIcon(), v.spotEntry),
		widget.NewSeparator(),
		window("Check mults", theme.ListIcon(), func() { v.wm.toggle(winCheckMults) }),
		window("Summary", theme.DocumentIcon(), func() { v.wm.toggle(winSummary) }),
		window("Partials", theme.SearchIcon(), func() { v.wm.toggle(winPartials) }),
		window("N+1", theme.SearchReplaceIcon(), func() { v.wm.toggle(winNPlusOne) }),
		window("Rate", theme.HistoryIcon(), func() { v.wm.toggle(winRate) }),
		window("Statistics", theme.GridIcon(), v.toggleStats),
		window("Band map", theme.ViewFullScreenIcon(), func() { v.wm.toggle(winBandmap) }),
		window("World map", theme.MediaPhotoIcon(), func() { v.wm.toggle(winWorldMap) }),
		window("Cluster", theme.ComputerIcon(), func() { v.wm.toggle(winCluster) }),
		window("Network", theme.AccountIcon(), func() { v.wm.toggle(winNetwork) }),
	)
}

func (v *logView) updateOperator() {
	op := v.ses.Operator()
	if op == "" {
		op = v.ses.Station().Call
	}
	v.opLbl.SetText("Op: " + op)
}

// start subscribes to session events and starts the clock.
func (v *logView) start() {
	v.events = v.ses.Events.Subscribe()
	v.quit = make(chan struct{})
	ch := v.events
	v.u.runLoop(func() {
		for ev := range ch {
			fyne.Do(func() { v.handle(ev) })
		}
	})
	v.u.runLoop(v.tick)
	for _, rs := range v.st.RadioStatuses() { // a radio that answered before the view opened
		v.onRadio(rs)
	}
	v.showFocus()
	v.captureKeys(true)
	v.refreshAll()
	v.entry.focusCall()
}

func (v *logView) stop() {
	v.captureKeys(false)
	if err := v.wm.save(); err != nil {
		log.Printf("save window layout: %v", err)
	}
	close(v.quit)
	v.ses.Events.Unsubscribe(v.events)
}

// tick updates the UTC clock every second and the rate every 30 seconds.
func (v *logView) tick() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-v.quit:
			return
		case now := <-t.C:
			fyne.Do(func() {
				v.clockLbl.SetText(now.UTC().Format("15:04:05Z"))
				v.updateBandChange(now)
				v.updateContestClock(now)
				v.recorder.refresh() // the timer
				if now.Second() == 0 {
					for _, l := range v.lines {
						l.refreshInfo() // time and period columns
					}
					v.worldMap.refresh() // the gray line moves
					if now.Minute()%10 == 0 {
						v.solar.refresh()
					}
				}
				if n%30 == 0 {
					v.rate.refresh()
					v.refreshBandmaps()
				}
			})
		}
	}
}

// handle applies one session event on the UI thread.
func (v *logView) handle(ev app.Event) {
	switch ev.Type {
	case app.EventQSO, app.EventDelete, app.EventRescore:
		v.later("log", v.refreshAll)
	case app.EventRadio:
		if rs, ok := ev.Data.(app.RadioStatus); ok {
			v.onRadio(rs)
		}
	case app.EventSpot:
		v.later("bandmap", v.refreshBandmaps)
	case app.EventOwnSpot:
		v.later("worldmap", v.worldMap.refresh)
		if s, ok := ev.Data.(app.Spotted); ok && s.Note != "" {
			v.entry.setStatus(s.Note)
		}
	case app.EventClusterLine:
		if line, ok := ev.Data.(string); ok {
			v.cluster.append(line)
		}
	case app.EventNetwork:
		var m network.Message
		switch d := ev.Data.(type) {
		case network.Message:
			m = d
		case *network.Message:
			m = *d
		}
		if m.Kind == network.KindChat {
			for _, c := range m.Chat {
				v.entry.setStatus(c.From + ": " + c.Text)
			}
			if v.st.Net != nil && v.st.Net.FromOthers(m) && v.wm.isOpen(winNetwork) {
				v.network.flash()
			}
		}
		if m.Kind == network.KindClusters || m.Kind == "state" {
			v.later("clusterstate", v.cluster.netState)
		}
		if m.Kind == network.KindTyping || m.Kind == network.KindStations {
			v.later("partner", v.partner.refresh)
		}
		v.later("network", v.network.refresh)
	case app.EventWarning:
		v.entry.setStatus(fmt.Sprint(ev.Data))
	case app.EventRecorder:
		if s, ok := ev.Data.(audio.RecorderState); ok {
			v.recorder.changed(s)
		}
	case app.EventCW:
		if c, ok := ev.Data.(app.CWSent); ok {
			v.showCW(c)
		}
	case app.EventFocus:
		v.showFocus()
	}
}

// later coalesces bursts of events (network sync, cluster floods) into
// one refresh 200 ms after the first.
func (v *logView) later(key string, fn func()) {
	if v.pending[key] {
		return
	}
	v.pending[key] = true
	v.u.runAfter(200*time.Millisecond, func() {
		fyne.Do(func() {
			delete(v.pending, key)
			select {
			case <-v.quit:
			default:
				fn()
			}
		})
	})
}

func (v *logView) refreshAll() {
	v.log.refresh()
	v.summary.refresh()
	v.rate.refresh()
	v.mults.refresh()
	v.refreshBandmaps()
	v.network.refresh()
	v.partner.refresh()
	v.stats.refresh()
	v.updateBandChange(time.Now())
	v.updateContestClock(time.Now())
}

// updateContestClock shows the time to the contest's start or end and,
// where the rules limit it, the operating time used: red once it is all
// used. Hidden when no contest is under way or near.
func (v *logView) updateContestClock(now time.Time) {
	if v.contestLbl == nil {
		return
	}
	c, ok := v.st.Clock(now)
	if !ok {
		v.contestLbl.Hide()
		return
	}
	text, imp := contestClockText(c)
	if v.contestLbl.Text != text || v.contestLbl.Importance != imp || !v.contestLbl.Visible() {
		v.contestLbl.Importance = imp
		v.contestLbl.SetText(text)
		v.contestLbl.Show()
	}
}

// contestClockText is the contest clock in words: "Starts in 1:05:00",
// "Ends in 31:12:05 · operated 16:48 of 36:00", "Contest over".
func contestClockText(c app.ContestClock) (string, widget.Importance) {
	imp := widget.MediumImportance
	var text string
	switch {
	case !c.Started():
		return "Starts in " + clockHMS(c.Start.Sub(c.Now)), imp
	case c.Over():
		text = "Contest over"
	default:
		text = "Ends in " + clockHMS(c.End.Sub(c.Now))
	}
	if c.MaxOperating > 0 {
		text += " · operated " + clockHM(c.Operated) + " of " + clockHM(c.MaxOperating)
		if c.Operated >= c.MaxOperating && !c.Over() {
			imp = widget.DangerImportance
		}
	}
	return text, imp
}

// clockHMS is a duration as hours:minutes:seconds, rounded up to the
// second (a countdown reaches 0:00:00 at the moment).
func clockHMS(d time.Duration) string {
	s := int((d + time.Second - 1) / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// clockHM is a duration as hours:minutes.
func clockHM(d time.Duration) string {
	m := int(d / time.Minute)
	return fmt.Sprintf("%d:%02d", m/60, m%60)
}

// updateBandChange shows where the station stands under the contest's
// band change rule (YOTA: 10 minutes on a band for run stations): the time
// left on its band, red while the radio is on another band before then,
// and the changes this hour when they are limited. Hidden while the rule
// is not for the station (S&P, another category).
func (v *logView) updateBandChange(now time.Time) {
	if v.bandLbl == nil {
		return
	}
	b, ok := v.st.BandChanges(now, v.entry.radio)
	if !ok {
		v.bandLbl.Hide()
		return
	}
	entryBand := ""
	if bb, found := band.FromKHz(v.entry.entry().FreqKHz); found {
		entryBand = bb.Name
	}
	text, imp := "Band change OK", widget.SuccessImportance
	if w := b.Wait(); w > 0 {
		sec := int((w + time.Second - 1) / time.Second)
		text, imp = fmt.Sprintf("Stay on %s m %d:%02d", b.Band, sec/60, sec%60), widget.MediumImportance
	}
	if b.PerHour > 0 {
		text += fmt.Sprintf(" · %d/%d changes this hour", b.Changes, b.PerHour)
	}
	if b.Warning(entryBand) != "" {
		imp = widget.DangerImportance
	}
	if v.bandLbl.Text != text || v.bandLbl.Importance != imp || !v.bandLbl.Visible() {
		v.bandLbl.Importance = imp
		v.bandLbl.SetText(text)
		v.bandLbl.Show()
	}
}

// noRadio is the status bar's radio text while no radio answers.
const noRadio = "Radio 1: no CAT"

// noCAT is line n's radio text in the status strip while it does not
// answer, with two entry lines.
func (v *logView) noCAT(n int) string {
	return v.radioName(n) + ": no CAT, " + v.lineOf(n).mode.Selected
}

// showMode puts entry line n's mode in its radio's status while the
// radio has not answered: with two lines it has no mode box.
func (v *logView) showMode(n int) {
	lbl := v.radioLbl
	if n == 2 {
		lbl = v.radio2Lbl
	}
	if lbl != nil && strings.HasPrefix(lbl.Text, v.radioName(n)+": no CAT") {
		lbl.SetText(v.noCAT(n))
	}
}

// onRadio shows a radio's status in the status strip and its entry line.
// With one entry line, radio 2's status is only shown and drawn on the
// world map.
func (v *logView) onRadio(rs app.RadioStatus) {
	two := len(v.lines) == 2
	lbl := v.radioLbl
	if two && rs.Radio == 2 {
		lbl = v.radio2Lbl
	}
	if rs.Lost { // the paired station's: its last frequency stays
		if two {
			lbl.SetText(v.noCAT(rs.Radio))
		} else {
			lbl.SetText(noRadio)
		}
		return
	}
	tx := ""
	if rs.State.TX {
		tx = " TX"
	}
	khz := rs.State.FreqA / 1000
	name := "Radio " + strconv.Itoa(rs.Radio)
	switch {
	case rs.From != "":
		name = "Radio " + rs.From
	case two:
		name = v.radioName(rs.Radio)
	}
	lbl.SetText(fmt.Sprintf("%s: %.1f %s%s", name, khz, rs.Mode, tx))
	if rs.Radio == 2 && rs.Band != v.worldMap.radio2 {
		v.worldMap.radio2 = rs.Band
		v.later("worldmap", v.worldMap.refresh)
	}
	if rs.Radio != 1 && !two {
		return
	}
	l := v.lineOf(rs.Radio)
	l.radioBand = rs.Band
	l.setRadio(khz, rs.Mode)
	v.followBand()
}

// running reports whether the entry line's radio is in run (CQ) mode.
func (v *logView) running() bool { return v.st.Running(v.entry.radio) }

func (v *logView) toggleRunning() {
	v.st.SetRunning(v.entry.radio, !v.running())
	v.updateModeButton()
	v.updateBandChange(time.Now())
	if v.runItem != nil {
		v.runItem.Checked = v.running()
		v.u.Window.MainMenu().Refresh()
	}
}

// clusterTalk opens the DX cluster window at its command line.
func (v *logView) clusterTalk() {
	v.wm.show(winCluster)
	v.u.Window.Canvas().Focus(v.cluster.cmd)
}

// showCheck fills the check windows for the call being typed.
func (v *logView) showCheck(r app.CheckResult) {
	e := v.checkEntry(r)
	v.drawCheck(r, e, v.checkWindows(e, v.checkCall.isOpen(), v.checkMults.isOpen()))
}

// checkEntry is the entry the check windows show for a check result:
// none when the result is empty.
func (v *logView) checkEntry(r app.CheckResult) app.Entry {
	e := v.entry.entry()
	if r.Call == "" {
		e.Call = ""
	}
	return e
}

// checkResults is what the Check callsign and Check multipliers windows
// show, nil for a closed window.
type checkResults struct {
	grid  *app.CallGrid
	mults *app.MultInfo
}

// checkWindows works out the open check windows' contents. It only uses
// the session, so it runs off the UI goroutine.
func (v *logView) checkWindows(e app.Entry, grid, mults bool) checkResults {
	var x checkResults
	if grid {
		g := v.ses.CheckCall(e)
		x.grid = &g
	}
	if mults {
		mi := v.ses.CheckMults(e)
		x.mults = &mi
	}
	return x
}

// drawCheck fills the check windows.
func (v *logView) drawCheck(r app.CheckResult, e app.Entry, x checkResults) {
	v.partials.show(partialCalls(r), r.CallStatus)
	v.nplusone.show(r.NPlusOne, r.CallStatus)
	if x.grid != nil {
		v.checkCall.draw(*x.grid)
	}
	if x.mults != nil {
		v.checkMults.draw(*x.mults)
	}
	v.worldMap.follow(e)
}

func (v *logView) updateModeButton() {
	if v.running() {
		v.modeBtn.SetText("RUN")
	} else {
		v.modeBtn.SetText("S&P")
	}
}

func (v *logView) setScore(score float64) {
	text := fmt.Sprintf("Score %s", thousands(int64(score+0.5)))
	if text == v.scoreLbl.Text {
		return
	}
	v.scoreLbl.SetText(text)
	if v.statusBar != nil {
		v.statusBar.Refresh() // re-lay out: the score may have grown wider
	}
}

// thousands formats n with space-separated digit groups, e.g. 1 234 567.
func thousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	return s
}

// captureKeys sends typing to the call field whenever no input has the
// keyboard, e.g. after moving a window or clicking the background, so the
// operator can keep typing.
func (v *logView) captureKeys(on bool) {
	c := v.u.Window.Canvas()
	for _, sc := range v.chords {
		c.RemoveShortcut(sc)
	}
	v.chords = nil
	if !on {
		c.SetOnTypedRune(nil)
		escapeKeys(c)
		return
	}
	c.SetOnTypedRune(func(r rune) {
		if v.dialogOpen() {
			return
		}
		v.entry.focusCall()
		v.entry.call.TypedRune(r)
	})
	c.SetOnTypedKey(func(k *fyne.KeyEvent) {
		if v.dialogOpen() {
			if k.Name == fyne.KeyEscape {
				escape(c) // nothing in the dialog has the keyboard
			}
			return
		}
		if k.Name == fyne.KeyTab {
			return
		}
		v.entry.focusCall()
		v.entry.call.TypedKey(k)
	})
	for _, sc := range v.u.chordShortcuts() {
		v.chords = append(v.chords, sc)
		c.AddShortcut(sc, func(fyne.Shortcut) {
			if !v.dialogOpen() {
				v.entry.focusCall()
				v.runChord(sc)
			}
		})
	}
}

// dialogOpen reports a dialog or menu over the window; typing then
// belongs to it.
func (v *logView) dialogOpen() bool { return v.u.Window.Canvas().Overlays().Top() != nil }

// toggleStats opens the statistics window, or closes it when open.
func (v *logView) toggleStats() {
	if p := v.wm.byID[winStats]; p != nil && p.win != nil {
		v.wm.hide(winStats)
		return
	}
	v.stats.open(tabStatistics)
}
