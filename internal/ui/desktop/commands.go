package desktop

import (
	"errors"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/so2r"
)

// runCommand carries out a command typed in the call field (the list:
// app.Commands, docs/COMMANDS.md).
func (v *logView) runCommand(c app.Command) {
	u, status := v.u, v.entry.setStatus
	settings := func(tab string) { u.showSettings(tab) }
	switch c.Action {
	case app.CmdNewLog:
		u.showChooser()
	case app.CmdOpenLog:
		u.openLogDialog()
	case app.CmdCloseLog:
		showDialog(dialog.NewConfirm("Close log", "Close this log?", func(yes bool) {
			if yes {
				u.closeLog()
			}
		}, u.Window), u.Window)
	case app.CmdReopenLog:
		u.openLog(v.ses.Store.Path())
	case app.CmdReload:
		if err := u.Manager.Reload(); err != nil {
			u.showError(err)
			return
		}
		u.showLog()
	case app.CmdExport:
		v.exportDialog("cabrillo")
	case app.CmdImport:
		v.importDialog("")
	case app.CmdBackup:
		v.backupLog()
	case app.CmdDeleteAll:
		v.deleteAllDialog()
	case app.CmdRescore:
		v.rescore()
	case app.CmdQuit:
		showDialog(dialog.NewConfirm("Quit", "Quit OpenLog?", func(yes bool) {
			if yes {
				u.App.Quit()
			}
		}, u.Window), u.Window)
	case app.CmdOperator:
		v.operatorDialog()
	case app.CmdOperatorOut:
		v.ses.SetOperator("")
		v.updateOperator()
		status("operator logged out")
	case app.CmdRun:
		if !v.running() {
			v.toggleRunning()
		}
	case app.CmdSP:
		if v.running() {
			v.toggleRunning()
		}
	case app.CmdESM:
		v.setESM(!v.esm)
	case app.CmdRepeat:
		v.setRepeat(!v.repeating)
	case app.CmdSelfSpot:
		v.selfSpot()
	case app.CmdOnline:
		if v.st.Net == nil {
			u.connectDialog()
			return
		}
		v.st.Net.SetOnline(true)
		status("connecting to the network server")
	case app.CmdOffline:
		if v.st.Net == nil {
			status("this log is not on a network server")
			return
		}
		v.st.Net.SetOnline(false)
		status("offline: QSOs are kept here and sent when you go ONLINE")
	case app.CmdSyncAll:
		if err := v.st.Resync(); err != nil {
			status(err.Error())
			return
		}
		status("comparing the log with the server")
	case app.CmdSettings:
		settings("")
	case app.CmdNetwork:
		u.connectDialog()
	case app.CmdKeyer:
		settings("Keyer")
	case app.CmdMessages:
		v.messagesDialog()
	case app.CmdReconnect:
		v.resetInterfaces()
	case app.CmdVersion:
		u.showAbout()
	case app.CmdHelp:
		u.showKeyHelp()
	case app.CmdMode:
		v.selectMode(c)
	case app.CmdUnknown:
		status(app.UnknownCommandText(c))
	}
}

// selectMode switches the entry mode (and the radio) for CW, SSB, USB…
func (v *logView) selectMode(c app.Command) {
	if err := v.ses.SelectMode(c); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.mode.SetSelected(c.Arg)
	if err := v.st.SetRadioMode(v.entry.radio, radio.Mode(app.RadioMode(c, v.entry.band.Text))); err != nil && !errors.Is(err, app.ErrNoRadio) {
		v.entry.setStatus(err.Error())
	}
}

// setESM turns Enter Sends Message on or off and remembers it.
func (v *logView) setESM(on bool) {
	v.esm = on
	if v.esmItem != nil {
		v.esmItem.Checked = on
		v.u.Window.MainMenu().Refresh()
	}
	if err := v.u.Manager.UpdateSettings(func(c *config.Settings) { c.ESM = on }); err != nil {
		v.u.showError(err)
	}
	v.entry.setStatus(map[bool]string{true: "ESM on", false: "ESM off"}[on])
}

// backupLog writes a copy of the log to the backup folder, or beside the
// log when none is set (BACKUP).
func (v *logView) backupLog() {
	dir := v.u.Manager.Settings().AutoBackup.Dir
	if dir == "" {
		dir = filepath.Dir(v.ses.Store.Path())
	}
	path, err := v.ses.Backup(dir)
	if err != nil {
		v.u.showError(err)
		return
	}
	v.entry.setStatus("log copied to " + path)
}

// setRepeat starts or stops the CQ repeat loop (REPEAT, Keyer →
// Auto-repeat CQ): F1 every repeat_seconds until stopped, Esc or typing a call.
func (v *logView) setRepeat(on bool) {
	if on && v.dualing {
		v.setDualCQ(false) // one CQ loop at a time
	}
	v.repeating = on
	if on {
		v.repeatLine = v.entry // the CQ goes on there while the other line is worked
	}
	if v.repeatItem != nil {
		v.repeatItem.Checked = on
		v.u.Window.MainMenu().Refresh()
	}
	if !on {
		v.entry.setStatus("repeat off")
		return
	}
	v.repeatSeq++
	v.repeatCQ(v.repeatSeq)
}

func (v *logView) repeatCQ(seq int) {
	if !v.repeating || seq != v.repeatSeq {
		return
	}
	if v.otherSending(v.repeatLine) { // CQ when it is done, not over it
		v.after(dualPoll, func() { v.repeatCQ(seq) })
		return
	}
	v.sendFrom(v.repeatLine, "1")
	secs := max(1, v.u.Manager.Settings().RepeatSeconds)
	v.after(time.Duration(secs)*time.Second, func() { v.repeatCQ(seq) })
}

// after runs fn on the UI thread in d, unless the log view has closed
// meanwhile.
func (v *logView) after(d time.Duration, fn func()) {
	v.u.runAfter(d, func() {
		fyne.Do(func() {
			select {
			case <-v.quit:
			default:
				fn()
			}
		})
	})
}

// dualPoll is how often a CQ loop looks whether the message going out has
// ended; dualStart how long a message has to start before a keyer says
// it is busy.
const (
	dualPoll  = 100 * time.Millisecond
	dualStart = 300 * time.Millisecond
)

// otherSending reports whether a message goes out on the other radio than
// line l's.
func (v *logView) otherSending(l *entryLine) bool {
	return len(v.lines) == 2 && v.st.Focus().TX != l.radio && v.st.Sending()
}

// setDualCQ starts or stops dual CQ (Keyer → Dual CQ): the CQ (F1) goes
// out on the focused line's radio, then, once it has ended, on the other
// radio, and so on, both radios in run mode. Typing a call, Esc or the
// CQ repeat stops it.
func (v *logView) setDualCQ(on bool) {
	on = on && len(v.lines) == 2
	if on && v.repeating {
		v.setRepeat(false)
	}
	v.dualing = on
	v.dualSeq++
	if v.dualItem != nil {
		v.dualItem.Checked = on
		v.u.Window.MainMenu().Refresh()
	}
	if !on {
		v.entry.setStatus("dual CQ off")
		return
	}
	for _, l := range v.lines {
		v.st.SetRunning(l.radio, true)
	}
	v.updateModeButton()
	if v.runItem != nil {
		v.runItem.Checked = true
		v.u.Window.MainMenu().Refresh()
	}
	v.dualCQ(v.dualSeq, v.entry)
}

// dualCQ sends the CQ on line l, and the next on the other line once it
// has ended. A CQ that cannot go out stops dual CQ.
func (v *logView) dualCQ(seq int, l *entryLine) {
	if !v.dualing || seq != v.dualSeq {
		return
	}
	e := l.entry()
	v.u.runTask(func() {
		text, err := v.st.SendMessage("1", e)
		fyne.Do(func() {
			if err != nil {
				l.setStatus(err.Error())
				if v.dualing && seq == v.dualSeq {
					v.setDualCQ(false)
				}
				return
			}
			l.setStatus(macro.Display(text))
			v.dualNext(seq, v.lineOf(so2r.Other(l.radio)), time.Now())
		})
	})
}

// dualNext sends the CQ on line next when the message that went out at
// since has ended.
func (v *logView) dualNext(seq int, next *entryLine, since time.Time) {
	v.after(dualPoll, func() {
		if !v.dualing || seq != v.dualSeq {
			return
		}
		if time.Since(since) < dualStart || v.st.Sending() {
			v.dualNext(seq, next, since)
			return
		}
		v.dualCQ(seq, next)
	})
}
