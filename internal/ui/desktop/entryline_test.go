package desktop

import (
	"os"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/qso"
)

// TestEntryLineTab checks that Tab goes round the entry line's fields in
// column order, from the last back to the call, and Shift+Tab the other
// way, instead of leaving for the windows around it.
func TestEntryLineTab(t *testing.T) {
	v := cwView(t, config.Keyer{})
	l := v.entry
	c := v.u.Window.Canvas()
	tab := func() { c.Focused().TypedKey(&fyne.KeyEvent{Name: fyne.KeyTab}) }

	want := []*fieldEntry{l.call, l.rstSnt, l.rstRcv, l.fields["RCVD"]} // CQWW: call sent rcv zone
	if len(l.tabOrder) != len(want) {
		t.Fatalf("Tab order has %d fields, want %d", len(l.tabOrder), len(want))
	}
	for _, f := range l.tabOrder {
		if !f.AcceptsTab() {
			t.Error("an entry-line field lets Fyne move the focus on Tab")
		}
	}
	if newFieldEntry(textRune).AcceptsTab() {
		t.Error("a dialog field keeps Tab from moving the focus")
	}

	test.Type(l.call, "w1aw")
	c.Focus(l.call)
	for i := 1; i <= len(want); i++ {
		tab()
		if got, w := c.Focused(), want[i%len(want)]; got != w {
			t.Fatalf("Tab %d: focus on %p, want %p", i, got, w)
		}
	}
	if l.rstSnt.Text != "599" || l.rstRcv.Text != "599" {
		t.Errorf("reports after Tab from the call: %q / %q", l.rstSnt.Text, l.rstRcv.Text)
	}

	l.tab(true) // Shift+Tab on the call: round to the last field
	if c.Focused() != want[len(want)-1] {
		t.Error("Shift+Tab on the call did not go to the last field")
	}
	l.tab(true)
	if c.Focused() != want[len(want)-2] {
		t.Error("Shift+Tab did not go back one field")
	}
}

// TestQSONote checks Alt+N: it notes the QSO selected in the log, the
// in-line edit of that QSO then saves without a conflict and keeps the
// note, and without a selection it notes the last QSO.
func TestQSONote(t *testing.T) {
	v := cwView(t, config.Keyer{})
	c := v.u.Window.Canvas()
	for _, call := range []string{"W1AW", "K1ZZ"} {
		if _, err := v.ses.Log(app.Entry{Call: call, RST: "599", RSTRcvd: "599", Rcvd: "5", FreqKHz: 14025, Mode: "CW"}); err != nil {
			t.Fatal(err)
		}
	}
	v.refreshAll()
	if it := findMenuItem(v.u.Window.MainMenu(), "Note on QSO…"); it == nil {
		t.Fatal("no Note on QSO… menu item")
	} else if sc, ok := it.Shortcut.(*desktop.CustomShortcut); !ok || sc.KeyName != fyne.KeyN || sc.Modifier != fyne.KeyModifierAlt {
		t.Errorf("Note on QSO… shortcut %v, want Alt+N", it.Shortcut)
	}
	note := func(text string) {
		t.Helper()
		v.noteQSO()
		e, ok := c.Focused().(*fieldEntry)
		if !ok {
			t.Fatalf("the note dialog's field has no focus (%T)", c.Focused())
		}
		e.SetText(text)
		tapButton(t, c, "Save")
	}
	noteOf := func(id int) string {
		q, _ := v.ses.QSO(id)
		return q.Note
	}

	first := v.ses.QSOs()[0]
	v.entry.beginEdit(first) // selected in the log
	note("QSL via bureau")
	if got := noteOf(first.ID); got != "QSL via bureau" {
		t.Fatalf("selected QSO's note %q", got)
	}
	if q, _ := v.ses.QSO(first.ID); q.NoteBy != app.DefaultStationID() || time.Since(q.NoteTime) > time.Minute {
		t.Errorf("note signed %q at %v, want this station now", q.NoteBy, q.NoteTime)
	}
	if _, err := os.Stat(logstore.NotesPath(v.ses.Store.Path())); err != nil {
		t.Errorf("no notes file beside the log: %v", err)
	}
	v.entry.rstRcv.SetText("579")
	v.entry.saveEdit() // Enter on the in-line edit
	if v.entry.editing != nil {
		t.Fatalf("in-line edit not saved: %s", v.entry.status.Text)
	}
	if q, _ := v.ses.QSO(first.ID); q.RSTRcvd != "579" || q.Note != "QSL via bureau" {
		t.Errorf("after the in-line edit: report %q, note %q", q.RSTRcvd, q.Note)
	}

	last := v.ses.QSOs()[1]
	note("worked on 80 too") // nothing selected: the last QSO
	if noteOf(last.ID) != "worked on 80 too" || noteOf(first.ID) != "QSL via bureau" {
		t.Errorf("notes %q / %q", noteOf(first.ID), noteOf(last.ID))
	}
	note("  ") // emptied: removed
	if got := noteOf(last.ID); got != "" {
		t.Errorf("emptied note kept as %q", got)
	}
	if c.Focused() != v.entry.call {
		t.Error("focus did not return to the call field")
	}
}

// tapButton taps the button labelled text in the dialog on top.
func tapButton(t *testing.T, c fyne.Canvas, text string) {
	t.Helper()
	var find func(o fyne.CanvasObject) *widget.Button
	find = func(o fyne.CanvasObject) *widget.Button {
		if b, ok := o.(*widget.Button); ok && b.Text == text {
			return b
		}
		if w, ok := o.(fyne.Widget); ok {
			for _, ch := range test.WidgetRenderer(w).Objects() {
				if b := find(ch); b != nil {
					return b
				}
			}
		}
		if ct, ok := o.(*fyne.Container); ok {
			for _, ch := range ct.Objects {
				if b := find(ch); b != nil {
					return b
				}
			}
		}
		return nil
	}
	top := c.Overlays().Top()
	if top == nil {
		t.Fatalf("no dialog to tap %s in", text)
	}
	b := find(top)
	if b == nil {
		t.Fatalf("no %s button in the dialog", text)
	}
	test.Tap(b)
}

// TestDialogFocus checks that a dialog opens with the cursor in its first
// text field, after the text already there, and that a dialog without
// one leaves nothing focused.
func TestDialogFocus(t *testing.T) {
	v := cwView(t, config.Keyer{})
	c := v.u.Window.Canvas()
	typed := func(name string, open func(), first, want string) {
		t.Helper()
		open()
		e, ok := c.Focused().(*fieldEntry)
		if !ok {
			t.Fatalf("%s: focus on %T, want its first field", name, c.Focused())
		}
		if e.Text != first {
			t.Errorf("%s: focused field holds %q, want %q", name, e.Text, first)
		}
		for _, r := range "/P" {
			e.TypedRune(r)
		}
		if e.Text != want {
			t.Errorf("%s: typing gave %q, want %q", name, e.Text, want)
		}
		c.Overlays().Top().Hide()
	}
	typed("note", func() { v.noteDialog(&qso.QSO{ID: 1, Call: "W1AW", Note: "weak"}) }, "weak", "weak/P")
	typed("operator", v.operatorDialog, "ES2MU", "ES2MU/P")
	msgs := v.ses.Messages()
	typed("messages", v.messagesDialog, msgs[app.MessageKeys[0].RunID()], msgs[app.MessageKeys[0].RunID()]+"/P")
	typed("station", v.stationDialog, v.ses.Station().Call, v.ses.Station().Call+"/P")

	v.deleteAllDialog()
	if c.Overlays().Top() == nil || c.Focused() != nil {
		t.Errorf("confirm dialog: open %v, focus on %T, want none", c.Overlays().Top() != nil, c.Focused())
	}
	c.Overlays().Top().Hide()
}

// TestDeadKeyAccent checks that the first letter typed after a macOS
// Option shortcut loses its dead key's accent, and only the first.
func TestDeadKeyAccent(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"ãbc", "abc"}, {"˜x", "x"}, {"Ñote", "Note"}, {"éé", "eé"}, {"ôk", "ok"}, {"üb", "ub"}, {"àa", "aa"},
		{"abc", "abc"}, {"çа", "çа"}, {"ø", "ø"},
	} {
		e := newTextEntry()
		e.deadKey = true
		for _, r := range tc.typed {
			e.TypedRune(r)
		}
		if e.Text != tc.want {
			t.Errorf("typed %q after a dead key: %q, want %q", tc.typed, e.Text, tc.want)
		}
	}
}

// TestPrefillFollowsCall checks, on YOTA, that the age prefilled from an
// earlier QSO goes when the call is corrected to another station or a
// band map spot is taken, while an age typed by hand stays on a
// correction; and that a spot taken during an edit of a logged QSO
// leaves that QSO and its age behind.
func TestPrefillFollowsCall(t *testing.T) {
	v := contestView(t, "yota", config.Keyer{})
	l := v.entry
	if len(l.order) < 2 {
		t.Fatal("YOTA entry line has no exchange field")
	}
	age := l.order[1]
	l.freq.SetText("14025")
	l.mode.SetSelected("CW")
	l.call.SetText("OH2AB")
	age.SetText("15")
	v.logQSO(l.entry())
	if n := len(v.ses.QSOs()); n != 1 {
		t.Fatalf("%d QSOs logged: %s", n, l.status.Text)
	}

	l.call.SetText("OH2AB") // worked on 20: the age comes from that QSO
	if age.Text != "15" {
		t.Fatalf("age prefilled %q, want 15", age.Text)
	}
	l.call.SetText("OH2ABC") // corrected: not the station worked before
	if age.Text != "" {
		t.Errorf("after correcting the call the age is %q, want empty", age.Text)
	}
	age.SetText("20")
	l.call.SetText("OH2AD")
	if age.Text != "20" {
		t.Errorf("an age typed by hand became %q on a call change", age.Text)
	}

	l.initialize()
	l.call.SetText("OH2AB")
	spot := cluster.Entry{Spot: cluster.Spot{Call: "DL1XYZ", FreqKHz: 14030}}
	v.tuneSpot(spot)
	if l.call.Text != "DL1XYZ" || age.Text != "" {
		t.Errorf("after Alt+W, OH2AB and a spot: call %q, age %q, want DL1XYZ and no age", l.call.Text, age.Text)
	}
	l.call.SetText("OH2AB")
	age.SetText("17") // typed for this call
	v.tuneSpot(spot)
	if age.Text != "" {
		t.Errorf("spot taken: age %q of the station before kept", age.Text)
	}
	l.restore() // Ctrl+Z brings the station before back
	if l.call.Text != "OH2AB" || age.Text != "17" {
		t.Errorf("Ctrl+Z after a spot: call %q, age %q", l.call.Text, age.Text)
	}

	l.initialize()
	l.beginEdit(v.ses.QSOs()[0]) // a logged QSO open in the entry line
	v.tuneSpot(spot)
	if l.editing != nil || l.call.Text != "DL1XYZ" || age.Text != "" {
		t.Errorf("spot during an edit: editing %v, call %q, age %q", l.editing != nil, l.call.Text, age.Text)
	}
	if q := v.ses.QSOs()[0]; q.Call != "OH2AB" {
		t.Errorf("the edited QSO became %s", q.Call)
	}
}
