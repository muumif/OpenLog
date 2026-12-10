package desktop

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// searchSelect is a drop-down over a long list (the radio models) whose
// list opens with a search box, as the contest search on the start
// screen: typing narrows the list to the options containing every word,
// Enter picks the first one listed, Esc closes the list.
type searchSelect struct {
	escSelect
	popup  *widget.PopUp // the list, nil when never opened
	search *fieldEntry
	shown  []string // the options the search leaves
	forget func()   // drops the list's Esc
}

func newSearchSelect(options []string, changed func(string)) *searchSelect {
	s := &searchSelect{}
	s.Options, s.OnChanged = options, changed
	s.PlaceHolder = widget.NewSelect(nil, nil).PlaceHolder
	s.ExtendBaseWidget(s)
	return s
}

// Tapped opens the list with its search box.
func (s *searchSelect) Tapped(*fyne.PointEvent) { s.open() }

// TypedKey opens the list on the keys that open a select's list.
func (s *searchSelect) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeySpace, fyne.KeyUp, fyne.KeyDown, fyne.KeyReturn, fyne.KeyEnter:
		s.open()
	default:
		s.escSelect.TypedKey(k)
	}
}

// optionText is how an option is listed: the empty one is "none".
func optionText(o string) string {
	if o == "" {
		return "none"
	}
	return o
}

func (s *searchSelect) open() {
	c := fyne.CurrentApp().Driver().CanvasForObject(s)
	if s.Disabled() || c == nil || s.popup != nil && s.popup.Visible() {
		return
	}
	if s.forget != nil {
		s.forget() // the last list was closed by a click outside it
	}
	s.shown = slices.Clone(s.Options)
	list := widget.NewList(
		func() int { return len(s.shown) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(optionText(s.shown[i])) },
	)
	s.search = newTextEntry()
	s.search.SetPlaceHolder("Search, e.g. 7300, FTDX101, Kenwood")
	closeList := func() {
		s.forget()
		s.popup.Hide()
		c.Focus(s)
	}
	pick := func(o string) {
		closeList()
		s.SetSelected(o)
	}
	list.OnSelected = func(i widget.ListItemID) { pick(s.shown[i]) }
	s.search.OnChanged = func(q string) {
		words := strings.Fields(strings.ToLower(q))
		s.shown = slices.DeleteFunc(slices.Clone(s.Options), func(o string) bool { return !hasWords(optionText(o), words) })
		list.UnselectAll()
		list.Refresh()
		list.ScrollToTop()
	}
	s.search.OnSubmitted = func(string) { // Enter: the first one listed
		if len(s.shown) > 0 {
			pick(s.shown[0])
		}
	}
	s.popup = widget.NewPopUp(container.NewBorder(s.search, nil, nil, nil, list), c)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(s).AddXY(0, s.Size().Height)
	s.popup.ShowAtPosition(pos)
	s.popup.Resize(fyne.NewSize(max(s.Size().Width, 320), 320))
	s.forget = onEscape(c, closeList)
	c.Focus(s.search)
	if i := slices.Index(s.shown, s.Selected); i >= 0 {
		list.ScrollTo(i)
	}
}

// hasWords reports whether s contains every one of words (lower case),
// ignoring case: the search of the contest list, the help and the radio
// models.
func hasWords(s string, words []string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}
