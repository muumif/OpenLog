package desktop

import (
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/radio"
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
		dialog.ShowConfirm("Close log", "Close this log?", func(yes bool) {
			if yes {
				u.closeLog()
			}
		}, u.Window)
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
		dialog.ShowConfirm("Quit", "Quit OpenLog?", func(yes bool) {
			if yes {
				u.App.Quit()
			}
		}, u.Window)
	case app.CmdOperator:
		v.operatorDialog()
	case app.CmdOperatorOut:
		v.ses.SetOperator("")
		v.updateOperator()
		status("operator logged out")
	case app.CmdRun:
		if !v.st.Running() {
			v.toggleRunning()
		}
	case app.CmdSP:
		if v.st.Running() {
			v.toggleRunning()
		}
	case app.CmdESM:
		v.setESM(!v.esm)
	case app.CmdRepeat:
		v.setRepeat(!v.repeating)
	case app.CmdSelfSpot:
		v.selfSpot()
	case app.CmdOnline:
		if u.Manager.Settings().Network.Mode == "off" {
			status("choose server or client mode to go online")
			settings("Network")
		} else {
			status("network is on")
		}
	case app.CmdOffline:
		cfg := u.Manager.Settings()
		cfg.Network.Mode = "off"
		if err := u.Manager.SetSettings(cfg); err != nil {
			u.showError(err)
			return
		}
		u.showLog()
		u.view.entry.setStatus("network off")
	case app.CmdSyncAll:
		n, err := v.st.BroadcastLog()
		if err != nil {
			status(err.Error())
			return
		}
		status(fmt.Sprintf("sent %d QSOs to the network", n))
	case app.CmdSettings:
		settings("")
	case app.CmdNetwork:
		settings("Network")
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
		status(c.Name + " is not a command (HELP lists them)")
	}
}

// selectMode switches the entry mode (and the radio) for CW, SSB, USB…
func (v *logView) selectMode(c app.Command) {
	if err := v.ses.SelectMode(c); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.mode.SetSelected(c.Arg)
	if rd := v.st.Radios[0]; rd != nil {
		if err := rd.SetMode(radio.Mode(app.RadioMode(c, v.entry.band.Text))); err != nil {
			v.entry.setStatus(err.Error())
		}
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
	v.repeating = on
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
	v.send("1")
	secs := max(1, v.u.Manager.Settings().RepeatSeconds)
	v.u.runAfter(time.Duration(secs)*time.Second, func() {
		fyne.Do(func() {
			select {
			case <-v.quit:
			default:
				v.repeatCQ(seq)
			}
		})
	})
}
