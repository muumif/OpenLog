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

// ContestChoice is a contest offered by the new-log form. General marks
// a general log (contest.Definition.General), which needs no contest
// category.
type ContestChoice struct {
	ID, Name string
	General  bool
}

// NewLogOptions configure a NewLogCard.
type NewLogOptions struct {
	Window   fyne.Window
	Contests []ContestChoice
	// Category is preselected ("" is SINGLE-OP).
	Category string
	// DefaultPath proposes a file for a contest's log.
	DefaultPath func(contestID string) string
	// LastCall, if set, gives the callsign of the last log, filled in
	// when the callsign is empty.
	LastCall func() string
	// Create makes the log; path is "" or ends in app.LogExt.
	Create  func(path, contestID string, st scoring.Station) error
	OnError func(error)
}

// NewLogCard starts a new log: a contest search over a list on the
// start screen; picking a contest opens a dialog for the station data
// and the log file. The log chooser and the server window
// (internal/ui/serverdesktop) both use it, so contests are picked the
// same way in each.
type NewLogCard struct {
	// Content is the panel to place.
	Content fyne.CanvasObject

	o        NewLogOptions
	search   *widget.Entry
	list     *widget.List
	shown    []ContestChoice
	selected string        // contest ID of the open dialog
	name     string        // its name
	general  bool          // it is a general log
	dialog   dialog.Dialog // the station dialog, nil when closed
	// contestRows are the label and input of the rows a general log
	// does not need (sent exchange, category, power, assisted, band).
	contestRows []fyne.CanvasObject
	form        *fyne.Container

	call, operators, grid, exchange *fieldEntry
	category, power, assisted, band *widget.Select
	path                            *widget.Entry
	pathEdited, settingPath         bool
}

// NewNewLogCard builds the contest list and the station form.
func NewNewLogCard(o NewLogOptions) *NewLogCard {
	n := &NewLogCard{o: o}
	n.search = widget.NewEntry()
	n.search.SetPlaceHolder("Search contests, e.g. CQ WW, WPX, IARU, field day")
	n.search.OnChanged = n.filter
	n.search.OnSubmitted = func(string) { // Enter: the first one listed
		if len(n.shown) > 0 {
			n.Start(n.shown[0].ID)
		}
	}
	n.list = widget.NewList(
		func() int { return len(n.shown) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, obj fyne.CanvasObject) {
			obj.(*widget.Label).SetText(n.shown[i].Name + "  —  " + n.shown[i].ID)
		},
	)
	// A tap starts a log; the row is unselected again so the same
	// contest can be picked twice.
	n.list.OnSelected = func(i widget.ListItemID) {
		id := n.shown[i].ID
		n.list.UnselectAll()
		n.Start(id)
	}

	upper := func(placeholder string) *fieldEntry {
		e := newFieldEntry(textRune)
		e.SetPlaceHolder(placeholder)
		return e
	}
	n.call, n.operators, n.grid, n.exchange = upper("e.g. SM7IUN"), upper("optional"), upper("e.g. JO65"), upper("zone, state, power…")
	sel := func(options ...string) *widget.Select {
		s := widget.NewSelect(options, nil)
		s.SetSelectedIndex(0)
		return s
	}
	n.category = sel("SINGLE-OP", "MULTI-OP", "CHECKLOG")
	if o.Category != "" {
		n.category.SetSelected(o.Category)
	}
	n.power = sel("HIGH", "LOW", "QRP")
	n.assisted = sel("NON-ASSISTED", "ASSISTED")
	n.band = sel("ALL", "160M", "80M", "40M", "20M", "15M", "10M", "6M", "2M")
	n.path = widget.NewEntry()
	n.path.OnChanged = func(string) {
		if !n.settingPath {
			n.pathEdited = true
		}
	}
	folder := widget.NewButtonWithIcon("", theme.FolderIcon(), n.chooseFolder)

	// A form layout rather than widget.Form, so the contest rows can be
	// hidden for a general log.
	n.form = container.New(layout.NewFormLayout())
	row := func(label string, input fyne.CanvasObject, contestOnly bool) {
		l := widget.NewRichTextWithText(label)
		seg := l.Segments[0].(*widget.TextSegment)
		seg.Style.Alignment, seg.Style.TextStyle.Bold = fyne.TextAlignTrailing, true
		n.form.Add(l)
		n.form.Add(input)
		if contestOnly {
			n.contestRows = append(n.contestRows, l, input)
		}
	}
	row("Callsign", n.call, false)
	row("Operators", n.operators, false)
	row("Grid square", n.grid, false)
	row("Sent exchange", n.exchange, true)
	row("Category", n.category, true)
	row("Power", n.power, true)
	row("Assisted", n.assisted, true)
	row("Band", n.band, true)
	row("Log file", container.NewBorder(nil, nil, nil, folder, n.path), false)
	n.call.OnSubmitted = func(string) { n.create() }
	n.Content = Panel("New log", "Pick a contest to start a log", container.NewBorder(n.search, nil, nil, nil, n.list))
	n.filter("")
	return n
}

// Start opens the station dialog for a new log of the contest with this
// ID: callsign (the last log's when empty), operators, grid, the contest
// category unless it is a general log, and the log file.
func (n *NewLogCard) Start(id string) {
	var c *ContestChoice
	for i := range n.o.Contests {
		if n.o.Contests[i].ID == id {
			c = &n.o.Contests[i]
		}
	}
	if c == nil {
		return
	}
	if n.dialog != nil {
		n.dialog.Hide()
	}
	n.selected, n.name = c.ID, c.Name
	n.setGeneral(c.General)
	if strings.TrimSpace(n.call.Text) == "" && n.o.LastCall != nil {
		n.call.SetText(n.o.LastCall())
	}
	n.pathEdited = false
	n.proposePath()

	cancel := widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), func() { n.closeDialog() })
	create := widget.NewButtonWithIcon("Create log", theme.DocumentCreateIcon(), n.create)
	create.Importance = widget.HighImportance
	d := dialog.NewCustomWithoutButtons("New log: "+c.Name, n.form, n.o.Window)
	d.SetButtons([]fyne.CanvasObject{cancel, create})
	d.SetOnClosed(func() {
		if n.dialog == d {
			n.dialog = nil
		}
	})
	n.dialog = d
	d.Resize(fyne.NewSize(620, n.form.MinSize().Height+120))
	d.Show()
	n.o.Window.Canvas().Focus(n.call)
}

// closeDialog closes the station dialog.
func (n *NewLogCard) closeDialog() {
	if d := n.dialog; d != nil {
		n.dialog = nil
		d.Hide()
	}
}

// setGeneral shows the contest rows, or hides them for a general log.
func (n *NewLogCard) setGeneral(general bool) {
	n.general = general
	for _, o := range n.contestRows {
		if general {
			o.Hide()
		} else {
			o.Show()
		}
	}
	n.form.Refresh()
}

// General reports whether the contest being started is a general log.
func (n *NewLogCard) General() bool { return n.general }

// Focus puts the cursor in the contest search.
func (n *NewLogCard) Focus() { n.o.Window.Canvas().Focus(n.search) }

// Selected is the ID of the contest being started ("" before one was
// picked).
func (n *NewLogCard) Selected() string { return n.selected }

// Reset clears the station data, after a log was made.
func (n *NewLogCard) Reset() {
	for _, e := range []*fieldEntry{n.call, n.operators, n.grid, n.exchange} {
		e.SetText("")
	}
	n.pathEdited = false
}

// filter shows the contests matching every word of the search.
func (n *NewLogCard) filter(q string) {
	words := strings.Fields(strings.ToLower(q))
	n.shown = n.shown[:0]
	for _, it := range n.o.Contests {
		hay := strings.ToLower(it.ID + " " + it.Name)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			n.shown = append(n.shown, it)
		}
	}
	if n.list == nil {
		return
	}
	n.list.UnselectAll()
	n.list.Refresh()
	n.list.ScrollToTop()
}

// proposePath fills in a file name for the contest until the operator
// types or chooses one.
func (n *NewLogCard) proposePath() {
	if n.pathEdited || n.selected == "" || n.o.DefaultPath == nil {
		return
	}
	n.settingPath = true
	n.path.SetText(n.o.DefaultPath(n.selected))
	n.settingPath = false
}

// chooseFolder picks the folder for the new log, keeping the file name.
// A folder chooser cannot truncate an existing log the way a save dialog
// would.
func (n *NewLogCard) chooseFolder() {
	d := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
		if err != nil {
			n.o.OnError(err)
			return
		}
		if dir == nil {
			return
		}
		name := filepath.Base(n.path.Text)
		if name == "." || name == "" {
			name = n.selected + app.LogExt
		}
		n.path.SetText(filepath.Join(dir.Path(), name))
	}, n.o.Window)
	showFileDialog(d, filepath.Dir(n.path.Text), nil)
}

func (n *NewLogCard) create() {
	if n.selected == "" {
		n.o.OnError(errors.New("choose a contest"))
		return
	}
	st := scoring.Station{
		Call:      strings.ToUpper(strings.TrimSpace(n.call.Text)),
		Operators: strings.ToUpper(strings.TrimSpace(n.operators.Text)),
		Grid:      strings.ToUpper(strings.TrimSpace(n.grid.Text)),
		Exchange:  strings.ToUpper(strings.TrimSpace(n.exchange.Text)),
		Category:  n.category.Selected,
		Power:     n.power.Selected,
		Assisted:  n.assisted.Selected,
		Band:      n.band.Selected,
	}
	if st.Call == "" {
		n.o.OnError(errors.New("enter your callsign"))
		n.o.Window.Canvas().Focus(n.call)
		return
	}
	path := strings.TrimSpace(n.path.Text)
	if path != "" {
		path = app.LogPath(path)
	}
	if err := n.o.Create(path, n.selected, st); err != nil {
		n.o.OnError(err)
		return
	}
	n.closeDialog()
}
