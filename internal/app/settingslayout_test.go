package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/scoring"
)

// settingLeaves lists the JSON paths of every bool, number and string in
// v, array elements by index.
func settingLeaves(v reflect.Value, path string, out *[]string) {
	join := func(name string) string {
		if path == "" {
			return name
		}
		return path + "." + name
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			settingLeaves(v.Field(i), join(FieldJSONName(v.Type().Field(i))), out)
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			settingLeaves(v.Index(i), join(string(rune('0'+i))), out)
		}
	default:
		*out = append(*out, path)
	}
}

// TestSettingsLayoutComplete checks that every setting is in the dialog
// exactly once or deliberately left out, that each kind fits the value
// it edits, and that hiding conditions and choices name real values.
func TestSettingsLayoutComplete(t *testing.T) {
	cfg := config.Defaults()
	rv := reflect.ValueOf(&cfg).Elem()
	var leaves []string
	settingLeaves(rv, "", &leaves)

	seen := map[string]int{}
	pageTitles, sectionTitles := map[string]bool{}, map[string]bool{}
	condOK := func(where string, conds []SettingCond) {
		for _, c := range conds {
			if _, ok := SettingField(rv, c.Path); !ok {
				t.Errorf("%s: hides on unknown setting %s", where, c.Path)
			}
		}
	}
	for _, p := range SettingsLayout() {
		if pageTitles[p.Title] {
			t.Errorf("page %q twice", p.Title)
		}
		pageTitles[p.Title] = true
		for _, s := range p.Sections {
			if sectionTitles[s.Title] && s.Title != p.Title {
				t.Errorf("section %q twice", s.Title)
			}
			sectionTitles[s.Title] = true
			condOK(s.Title, s.HideWhen)
			for _, f := range s.Fields {
				seen[f.Path]++
				v, ok := SettingField(rv, f.Path)
				if !ok {
					t.Errorf("%s: no such setting", f.Path)
					continue
				}
				condOK(f.Path, f.HideWhen)
				want := map[reflect.Kind][]string{
					reflect.Bool:    {SettingCheck},
					reflect.Int:     {SettingNumber, SettingChoose, SettingCIVAddr},
					reflect.Float64: {SettingNumber},
					reflect.String:  {SettingText, SettingChoose, SettingCombo, SettingFolder, SettingPassword, SettingPort, SettingModel, SettingAudioIn},
					reflect.Map:     {SettingKeys},
				}[v.Kind()]
				if !strings.Contains(" "+strings.Join(want, " ")+" ", " "+f.Kind+" ") {
					t.Errorf("%s: kind %s for a %s", f.Path, f.Kind, v.Kind())
				}
				if f.Kind == SettingChoose {
					found := SettingValue(v) == "" && len(f.Choices) > 0
					for _, c := range f.Choices {
						found = found || c.Value == SettingValue(v)
					}
					if !found {
						t.Errorf("%s: default %q is not a choice", f.Path, SettingValue(v))
					}
				}
			}
		}
	}
	for _, leaf := range leaves {
		unlisted := false
		for _, u := range SettingsUnlisted {
			unlisted = unlisted || leaf == u || strings.HasPrefix(leaf, u+".")
		}
		switch {
		case unlisted && seen[leaf] > 0:
			t.Errorf("%s: both shown and unlisted", leaf)
		case !unlisted && seen[leaf] != 1:
			t.Errorf("%s: shown %d times, want once (or add it to SettingsUnlisted)", leaf, seen[leaf])
		}
	}
	for _, name := range []string{"Keyer", "Recorder", "Callsign lookup", "Radios", "Log columns", "Keyboard"} {
		if _, _, ok := SettingsPageFor(name); !ok {
			t.Errorf("SettingsPageFor(%q): not found", name)
		}
	}
}

// TestStationLayoutComplete checks that the contest and station dialog
// shows every station field that is kept in the log header.
func TestStationLayoutComplete(t *testing.T) {
	st := scoring.Station{}
	rv := reflect.ValueOf(&st).Elem()
	var leaves []string
	settingLeaves(rv, "", &leaves)
	seen := map[string]bool{}
	for _, s := range StationLayout {
		for _, f := range s.Fields {
			if _, ok := SettingField(rv, f.Name); !ok {
				t.Errorf("%s: no such station field", f.Name)
			}
			seen[f.Name] = true
		}
	}
	for _, leaf := range leaves {
		if !seen[leaf] && leaf != "ARRLRR" { // not kept in the header
			t.Errorf("%s: not in the contest and station dialog", leaf)
		}
	}
}

func TestCIVAddr(t *testing.T) {
	for in, want := range map[string]int{"7A": 0x7A, "7a": 0x7A, " 7Ah ": 0x7A, "0x7A": 0x7A, "94": 0x94, "1": 1, "DF": 0xDF, "": 0, "0": 0} {
		got, err := ParseCIVAddr(in)
		if err != nil || got != want {
			t.Errorf("%q: %#x, %v; want %#x", in, got, err, want)
		}
		if again, err := ParseCIVAddr(FormatCIVAddr(got)); err != nil || again != got {
			t.Errorf("%#x written as %q", got, FormatCIVAddr(got))
		}
	}
	for _, in := range []string{"E0", "122", "7G", "0x", "h", "-1"} {
		if got, err := ParseCIVAddr(in); err == nil {
			t.Errorf("%q taken as %#x", in, got)
		}
	}
}
