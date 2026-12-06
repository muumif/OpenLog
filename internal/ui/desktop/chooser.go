package desktop

import (
	"errors"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
)

type contestItem struct{ ID, Name string }

// chooser is the start screen: recent logs, open a log, or create a new
// one for a contest.
type chooser struct {
	u       *UI
	content fyne.CanvasObject

	search   *widget.Entry
	list     *widget.List
	all      []contestItem
	shown    []contestItem
	selected string // contest ID

	call, operators, grid, exchange *fieldEntry
	category, power, assisted, band *widget.Select
	path                            *widget.Entry
	pathEdited, settingPath         bool

	updateNote *fyne.Container // the newer release, when one is out (showUpdateNote)
}

func newChooser(u *UI) *chooser {
	c := &chooser{u: u}
	title := widget.NewLabelWithStyle(AppName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameHeadingText
	settings := widget.NewButtonWithIcon("Settings…", theme.SettingsIcon(), func() { u.showSettings("") })
	header := container.NewHBox(title, widget.NewLabel("Contest logger"), layout.NewSpacer())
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
			c.all = append(c.all, contestItem{d.ID, d.Name()})
		}
	}
	c.updateNote = container.NewVBox()
	top.Add(c.updateNote)
	if u.release != nil {
		c.showUpdateNote(*u.release)
	}
	top.Add(widget.NewSeparator())

	body := container.NewGridWithColumns(2, c.openCard(), c.newCard())
	c.content = container.NewBorder(top, nil, nil, nil, container.NewPadded(body))
	c.filter("")
	return c
}

func (c *chooser) focus() { c.u.Window.Canvas().Focus(c.search) }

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
	return widget.NewCard("Open a log", "", container.NewBorder(nil, open, nil, nil, container.NewVScroll(recent)))
}

// newCard is the new-log form: contest search, station and file.
func (c *chooser) newCard() fyne.CanvasObject {
	c.search = widget.NewEntry()
	c.search.SetPlaceHolder("Search contests, e.g. CQ WW, WPX, IARU, field day")
	c.search.OnChanged = c.filter
	c.list = widget.NewList(
		func() int { return len(c.shown) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			o.(*widget.Label).SetText(c.shown[i].Name + "  —  " + c.shown[i].ID)
		},
	)
	c.list.OnSelected = func(i widget.ListItemID) {
		c.selected = c.shown[i].ID
		c.proposePath()
	}

	upper := func(placeholder string) *fieldEntry {
		e := newFieldEntry(textRune)
		e.SetPlaceHolder(placeholder)
		return e
	}
	c.call, c.operators, c.grid, c.exchange = upper("e.g. SM7IUN"), upper("optional"), upper("e.g. JO65"), upper("zone, state, power…")
	sel := func(options ...string) *widget.Select {
		s := widget.NewSelect(options, nil)
		s.SetSelectedIndex(0)
		return s
	}
	c.category = sel("SINGLE-OP", "MULTI-OP", "CHECKLOG")
	c.power = sel("HIGH", "LOW", "QRP")
	c.assisted = sel("NON-ASSISTED", "ASSISTED")
	c.band = sel("ALL", "160M", "80M", "40M", "20M", "15M", "10M", "6M", "2M")
	c.path = widget.NewEntry()
	c.path.OnChanged = func(string) {
		if !c.settingPath {
			c.pathEdited = true
		}
	}
	folder := widget.NewButtonWithIcon("", theme.FolderIcon(), c.chooseFolder)

	form := widget.NewForm(
		widget.NewFormItem("Callsign", c.call),
		widget.NewFormItem("Operators", c.operators),
		widget.NewFormItem("Grid square", c.grid),
		widget.NewFormItem("Sent exchange", c.exchange),
		widget.NewFormItem("Category", c.category),
		widget.NewFormItem("Power", c.power),
		widget.NewFormItem("Assisted", c.assisted),
		widget.NewFormItem("Band", c.band),
		widget.NewFormItem("Log file", container.NewBorder(nil, nil, nil, folder, c.path)),
	)
	create := widget.NewButtonWithIcon("Create Log", theme.DocumentCreateIcon(), c.create)
	create.Importance = widget.HighImportance
	c.call.OnSubmitted = func(string) { c.create() }
	return widget.NewCard("New log", "", container.NewBorder(c.search, container.NewVBox(form, create), nil, nil, c.list))
}

// filter shows the contests matching every word of the search.
func (c *chooser) filter(q string) {
	words := strings.Fields(strings.ToLower(q))
	c.shown = c.shown[:0]
	for _, it := range c.all {
		hay := strings.ToLower(it.ID + " " + it.Name)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			c.shown = append(c.shown, it)
		}
	}
	if c.list == nil {
		return
	}
	c.list.Refresh()
	c.list.UnselectAll()
	if len(c.shown) > 0 {
		c.list.Select(0)
	}
}

// proposePath fills in a file name for the contest until the operator
// types or chooses one.
func (c *chooser) proposePath() {
	if c.pathEdited || c.selected == "" {
		return
	}
	c.settingPath = true
	c.path.SetText(c.u.Manager.DefaultLogPath(c.selected))
	c.settingPath = false
}

// chooseFolder picks the folder for the new log, keeping the file name.
// A folder chooser cannot truncate an existing log the way a save dialog
// would.
func (c *chooser) chooseFolder() {
	d := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
		if err != nil {
			c.u.showError(err)
			return
		}
		if dir == nil {
			return
		}
		name := filepath.Base(c.path.Text)
		if name == "." || name == "" {
			name = c.selected + app.LogExt
		}
		c.path.SetText(filepath.Join(dir.Path(), name))
	}, c.u.Window)
	showFileDialog(d, filepath.Dir(c.path.Text), nil)
}

func (c *chooser) create() {
	if c.selected == "" {
		c.u.showError(errors.New("choose a contest"))
		return
	}
	st := scoring.Station{
		Call:      strings.ToUpper(strings.TrimSpace(c.call.Text)),
		Operators: strings.ToUpper(strings.TrimSpace(c.operators.Text)),
		Grid:      strings.ToUpper(strings.TrimSpace(c.grid.Text)),
		Exchange:  strings.ToUpper(strings.TrimSpace(c.exchange.Text)),
		Category:  c.category.Selected,
		Power:     c.power.Selected,
		Assisted:  c.assisted.Selected,
		Band:      c.band.Selected,
	}
	if st.Call == "" {
		c.u.showError(errors.New("enter your callsign"))
		c.u.Window.Canvas().Focus(c.call)
		return
	}
	path := strings.TrimSpace(c.path.Text)
	if path != "" {
		path = app.LogPath(path)
	}
	if err := c.u.Manager.Create(path, c.selected, st); err != nil {
		c.u.showError(err)
		return
	}
	c.u.showLog()
}
