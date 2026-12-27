package desktop

import (
	"fmt"
	"net/url"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/qso"
)

// Right-click menus. Every window that has something to offer answers a
// right-click anywhere but in its text fields (which keep Cut, Copy and
// Paste), and its menus follow one order: what was clicked (a call, a
// spot, a QSO), the window's options with check marks, its actions, then
// its settings page. A right-click reaches only the deepest widget under
// the mouse that takes input, so a window's buttons, rows and cells open
// its menu themselves (menuButton, menuArea, tapCell, menuRow).

// popMenu shows m where the mouse was right-clicked.
func (v *logView) popMenu(m *fyne.Menu, ev *fyne.PointEvent) {
	if m == nil || len(m.Items) == 0 {
		return
	}
	v.lastMenu = m
	widget.ShowPopUpMenuAtPosition(m, v.u.Window.Canvas(), ev.AbsolutePosition)
}

// joinMenus makes one menu of groups of items, a separator between the
// groups that have any.
func joinMenus(groups ...[]*fyne.MenuItem) *fyne.Menu {
	var items []*fyne.MenuItem
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		if len(items) > 0 {
			items = append(items, fyne.NewMenuItemSeparator())
		}
		items = append(items, g...)
	}
	return fyne.NewMenu("", items...)
}

// settingsItem opens the settings on a page or section (app.SettingsPageFor).
func (v *logView) settingsItem(label, page string) *fyne.MenuItem {
	return fyne.NewMenuItem(label, func() { v.u.showSettings(page) })
}

// callItems are the menu items of a callsign: into the entry line, and
// looked up in Station info.
func (v *logView) callItems(call string) []*fyne.MenuItem {
	return []*fyne.MenuItem{
		fyne.NewMenuItem("Put in entry line", func() {
			v.entry.call.SetText(call)
			v.entry.focusCall()
		}),
		fyne.NewMenuItem("Look up callsign", func() { v.lookup.lookupCall(call) }),
	}
}

// rowMenu is a QSO's menu, in the log and on the check windows' QSO cells.
func (v *logView) rowMenu(q *qso.QSO) *fyne.Menu {
	edit := []*fyne.MenuItem{
		fyne.NewMenuItem("Edit QSO…", func() { v.editQSO(q) }),
		fyne.NewMenuItem("Note on QSO…", func() { v.noteDialog(q) }),
	}
	if q.RecFile > 0 {
		edit = append(edit, fyne.NewMenuItem("Play recording", func() {
			if err := v.st.PlayRecording(*q); err != nil {
				v.entry.setStatus(err.Error())
			}
			v.entry.focusCall()
		}))
	}
	x := fyne.NewMenuItem("Exclude from score (X-QSO)", func() { v.setXQSO(q, !q.XQSO) })
	x.Checked = q.XQSO
	lookup := fyne.NewMenuItem("Look up callsign", func() { v.lookup.lookupCall(q.Call) })
	return joinMenus(edit, []*fyne.MenuItem{x, lookup})
}

// setXQSO marks a QSO as not counted, or counted again.
func (v *logView) setXQSO(q *qso.QSO, on bool) {
	edit := *q
	edit.XQSO = on
	if err := v.ses.UpdateFrom(q, &edit); err != nil {
		v.entry.setStatus(err.Error())
		return
	}
	v.entry.setStatus(fmt.Sprintf("QSO %d with %s: X-QSO %s", q.ID, q.Call, map[bool]string{true: "on", false: "off"}[on]))
	v.entry.focusCall()
}

// openFolder shows a folder in the system's file manager.
func (v *logView) openFolder(dir, missing string) {
	if _, err := os.Stat(dir); dir == "" || err != nil {
		v.entry.setStatus(missing)
		return
	}
	v.u.openURL((&url.URL{Scheme: "file", Path: dir}).String())
}

// menuRow is a list row of text: a click does what the list does with
// it, a right-click opens the row's menu.
type menuRow struct {
	widget.BaseWidget
	label *widget.Label
	tap   func()
	popup func(*fyne.PointEvent)
}

func newMenuRow() *menuRow {
	r := &menuRow{label: widget.NewLabel("")}
	r.ExtendBaseWidget(r)
	return r
}

// Tapped does what a click on the row does.
func (r *menuRow) Tapped(*fyne.PointEvent) {
	if r.tap != nil {
		r.tap()
	}
}

// TappedSecondary opens the row's menu.
func (r *menuRow) TappedSecondary(ev *fyne.PointEvent) {
	if r.popup != nil {
		r.popup(ev)
	}
}

func (r *menuRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.label) }

// menuList is a list whose empty part below the rows opens its window's
// menu (the list takes focus, so a right-click stops there).
type menuList struct {
	widget.List
	popup func(*fyne.PointEvent)
}

// TappedSecondary opens the window's menu.
func (l *menuList) TappedSecondary(ev *fyne.PointEvent) { l.popup(ev) }
