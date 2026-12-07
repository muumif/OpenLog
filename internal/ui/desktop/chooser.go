package desktop

import (
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/scoring"
)

// chooser is the start screen: recent logs, open a log, or create a new
// one for a contest.
type chooser struct {
	u       *UI
	content fyne.CanvasObject

	contests []ContestChoice
	newLog   *NewLogCard

	updateNote *fyne.Container // the newer release, when one is out (showUpdateNote)
	servers    *serversCard    // network servers on the LAN
	calendar   *calendarCard   // coming contests; nil when the setting is off
}

func newChooser(u *UI) *chooser {
	c := &chooser{u: u}
	title := widget.NewLabelWithStyle(AppName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameHeadingText
	settings := widget.NewButtonWithIcon("Settings…", theme.SettingsIcon(), func() { u.showSettings("") })
	header := container.NewHBox(title, layout.NewSpacer())
	if s, _ := u.Manager.Current(); s != nil {
		header.Add(widget.NewButtonWithIcon("Back to "+s.Def.Name(), theme.NavigateBackIcon(), u.showLog))
	}
	header.Add(settings)

	top := container.NewVBox(header)
	data, dataErr := u.Manager.Data()
	notice := func(text string, imp widget.Importance) {
		msg := widget.NewLabel(text)
		msg.Importance = imp
		msg.Wrapping = fyne.TextWrapWord
		top.Add(msg)
	}
	if dataErr != nil {
		notice("Contest definitions could not be loaded: "+dataErr.Error(), widget.DangerImportance)
	} else {
		if note := data.MissingNote(); note != "" {
			notice(note, widget.WarningImportance)
		}
		for _, d := range data.Contests.Definitions {
			c.contests = append(c.contests, ContestChoice{ID: d.ID, Name: d.Name(), General: d.General()})
		}
	}
	c.updateNote = container.NewVBox()
	top.Add(c.updateNote)
	if u.release != nil {
		c.showUpdateNote(*u.release)
	}
	top.Add(widget.NewSeparator())

	c.servers = newServersCard(c)
	left := c.openCard()
	if u.upcoming != nil && u.Manager.Settings().ContestCalendar {
		c.calendar = newCalendarCard(c)
		left = container.NewGridWithRows(2, left, c.calendar.content)
	}
	body := container.NewBorder(c.servers.content, nil, nil, nil, container.NewGridWithColumns(2, left, c.newCard()))
	// The panels keep PanelGap around themselves; this adds as much
	// again at the window's edges.
	c.content = container.NewBorder(top, nil, nil, nil,
		container.New(layout.NewCustomPaddedLayout(PanelGap, PanelGap, PanelGap, PanelGap), body))
	return c
}

func (c *chooser) focus() { c.newLog.Focus() }

// openCard lists recent logs and opens others through a file dialog.
func (c *chooser) openCard() fyne.CanvasObject {
	recent := container.NewVBox()
	for _, p := range c.u.Manager.Recent() {
		b := widget.NewButtonWithIcon(filepath.Base(p)+"   "+filepath.Dir(p), theme.DocumentIcon(), func() { c.u.openLog(p) })
		b.Alignment = widget.ButtonAlignLeading
		b.Importance = widget.LowImportance
		recent.Add(b)
	}
	if len(recent.Objects) == 0 {
		recent.Add(widget.NewLabel("No recent logs"))
	}
	open := widget.NewButtonWithIcon("Open Log…", theme.FolderOpenIcon(), c.u.openLogDialog)
	return Panel("Open a log", "", container.NewBorder(nil, open, nil, nil, container.NewVScroll(recent)))
}

// newCard is the new-log form (NewLogCard, shared with the server window).
func (c *chooser) newCard() fyne.CanvasObject {
	c.newLog = NewNewLogCard(NewLogOptions{
		Window:      c.u.Window,
		Contests:    c.contests,
		DefaultPath: c.u.Manager.DefaultLogPath,
		LastCall:    c.u.Manager.LastCall,
		Create: func(path, contestID string, st scoring.Station) error {
			if err := c.u.Manager.Create(path, contestID, st); err != nil {
				return err
			}
			c.u.showLog()
			return nil
		},
		OnError: c.u.showError,
	})
	return c.newLog.Content
}
