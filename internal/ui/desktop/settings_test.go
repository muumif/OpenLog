package desktop

import (
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/config"
)

// TestKeyerSettingsHiding checks that a CAT keyer hides the port, PTT and
// paddle settings, another keyer type shows them, and hidden settings keep
// their values.
func TestKeyerSettingsHiding(t *testing.T) {
	a := test.NewTempApp(t)
	cfg := config.Defaults()
	cfg.Keyer.Type, cfg.Keyer.Port = "cat", "serial:/dev/cu.wk"
	ed := &settingsEditor{w: a.NewWindow("s"), rows: map[string][]fyne.CanvasObject{}, selects: map[string]*widget.Select{}}
	ed.scroll(ed.form(reflect.ValueOf(&cfg).Elem().FieldByName("Keyer"), "keyer"))
	ed.wireHiding()
	visible := func(path string) bool { return ed.rows[path][0].Visible() && ed.rows[path][1].Visible() }

	for _, p := range settingsHiddenFor["keyer.type"]["cat"] {
		if visible(p) {
			t.Errorf("cat keyer: %s shown", p)
		}
	}
	if !visible("keyer.wpm") || !visible("keyer.type") {
		t.Error("cat keyer: WPM and type must stay")
	}
	ed.selects["keyer.type"].SetSelected("winkeyer")
	for _, p := range settingsHiddenFor["keyer.type"]["cat"] {
		if !visible(p) {
			t.Errorf("winkeyer: %s hidden", p)
		}
	}
	ed.selects["keyer.type"].SetSelected("cat")
	for _, apply := range ed.apply {
		if err := apply(); err != nil {
			t.Fatal(err)
		}
	}
	if cfg.Keyer.Type != "cat" || cfg.Keyer.Port != "serial:/dev/cu.wk" {
		t.Errorf("saved %+v", cfg.Keyer)
	}
}
