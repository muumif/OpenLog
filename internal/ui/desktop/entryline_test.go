package desktop

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/config"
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
