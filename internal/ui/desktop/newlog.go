package desktop

import (
	"errors"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
)

// ContestChoice is a contest offered by the new-log form.
type ContestChoice struct{ ID, Name string }

// NewLogOptions configure a NewLogCard.
type NewLogOptions struct {
	Window   fyne.Window
	Contests []ContestChoice
	// Category is preselected ("" is SINGLE-OP).
	Category string
	// DefaultPath proposes a file for a contest's log.
	DefaultPath func(contestID string) string
	// Create makes the log; path is "" or ends in app.LogExt.
	Create  func(path, contestID string, st scoring.Station) error
	OnError func(error)
}

// NewLogCard is the new-log form: a contest search over a list, the
// station data and the log file. The log chooser and the server window
// (internal/ui/serverdesktop) both use it, so contests are picked the
// same way in each.
type NewLogCard struct {
	// Content is the card to place.
	Content fyne.CanvasObject

	o        NewLogOptions
	search   *widget.Entry
	list     *widget.List
	shown    []ContestChoice
	selected string // contest ID

	call, operators, grid, exchange *fieldEntry
	category, power, assisted, band *widget.Select
	path                            *widget.Entry
	pathEdited, settingPath         bool
}

// NewNewLogCard builds the form, with the first contest selected.
func NewNewLogCard(o NewLogOptions) *NewLogCard {
	n := &NewLogCard{o: o}
	n.search = widget.NewEntry()
	n.search.SetPlaceHolder("Search contests, e.g. CQ WW, WPX, IARU, field day")
	n.search.OnChanged = n.filter
	n.list = widget.NewList(
		func() int { return len(n.shown) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, obj fyne.CanvasObject) {
			obj.(*widget.Label).SetText(n.shown[i].Name + "  —  " + n.shown[i].ID)
		},
	)
	n.list.OnSelected = func(i widget.ListItemID) {
		n.selected = n.shown[i].ID
		n.proposePath()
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

	form := widget.NewForm(
		widget.NewFormItem("Callsign", n.call),
		widget.NewFormItem("Operators", n.operators),
		widget.NewFormItem("Grid square", n.grid),
		widget.NewFormItem("Sent exchange", n.exchange),
		widget.NewFormItem("Category", n.category),
		widget.NewFormItem("Power", n.power),
		widget.NewFormItem("Assisted", n.assisted),
		widget.NewFormItem("Band", n.band),
		widget.NewFormItem("Log file", container.NewBorder(nil, nil, nil, folder, n.path)),
	)
	create := widget.NewButtonWithIcon("Create Log", theme.DocumentCreateIcon(), n.create)
	create.Importance = widget.HighImportance
	n.call.OnSubmitted = func(string) { n.create() }
	n.Content = widget.NewCard("New log", "", container.NewBorder(n.search, container.NewVBox(form, create), nil, nil, n.list))
	n.filter("")
	return n
}

// Focus puts the cursor in the contest search.
func (n *NewLogCard) Focus() { n.o.Window.Canvas().Focus(n.search) }

// Selected is the chosen contest's ID.
func (n *NewLogCard) Selected() string { return n.selected }

// Reset clears the station data and proposes a new file for the
// selected contest, after a log was made.
func (n *NewLogCard) Reset() {
	for _, e := range []*fieldEntry{n.call, n.operators, n.grid, n.exchange} {
		e.SetText("")
	}
	n.pathEdited = false
	n.proposePath()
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
	n.list.Refresh()
	n.list.UnselectAll()
	if len(n.shown) > 0 {
		n.list.Select(0)
	}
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
	}
}
