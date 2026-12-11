package contest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/muumif/openlog/internal/contest/expr"
)

// minimal is the smallest valid definition; tests append to it.
const minimal = "format: 1\nid: test\nname: Test Contest\nbands: [80, 40]\nmodes: [CW]\n"

func parse(t *testing.T, src string) *Definition {
	t.Helper()
	d, err := ParseYAML(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestYAMLLowering checks that each format feature becomes the expected
// engine keys.
func TestYAMLLowering(t *testing.T) {
	tests := []struct {
		name, src string
		want      map[string][]string
	}{
		{"basics", "", map[string][]string{
			"CONTESTNAME": {"Test Contest"}, "BANDS": {"80;40"}, "MODES": {"CW"},
			"DOUBLE_QSO": {"PER_BAND"}, "SCORE": {"BY_BAND"},
		}},
		{"mode groups", "mode_groups: {CW: [CWR, cw-r]}\n", map[string][]string{
			"MODE_GROUP": {"CW;CWR;CW-R"},
		}},
		{"dupes", "dupes: band_mode\ndupe_window: 30m\nportable_distinct: true\n", map[string][]string{
			"DOUBLE_QSO": {"PER_BAND_MODE_MINUTE_DIFFERENCE"}, "DOUBLE_QSO_MINUTE_DIFFERENCE": {"30"},
			"SLASH_MULTIPLE_QSOS": {"YES"},
		}},
		{"exchange", "exchange:\n  - {id: zone, kind: cq_zone, required: true, check: '[0-9]+', in_list: true}\n  - {id: rcvd_name, kind: name, hidden: true}\n",
			map[string][]string{
				"FIELD_RCVD_TYPE": {"CQZONE"}, "FIELD_RCVD_MANDATORY": {"YES"}, "FIELD_RCVD_NAME": {"zone"},
				"FIELD_RCVD_RGX_CHECK":  {"DEST->RCVD:^(?:[0-9]+)$;DEST->RCVD:CUSTOM_MULT_LIST"},
				"FIELD_RECINFO_TYPE":    {"NAME"},
				"FIELD_RECINFO_VISIBLE": {"NO"},
			}},
		{"points", "points:\n  - {when: {dest: {country: same}}, points: 0}\n  - {when: {my: {continent: NA}, dest: {continent: [NA, SA]}, band: [80]}, points: 2}\n  - {when: {dest: {call: {match: '/MM$'}, continent: {not: EU}}}, points: 5}\n  - {points: 3}\n",
			map[string][]string{"POINTS_FIELD_BAND_MODE": {
				"ALL;DEST->DXCC:SOURCE->DXCC;ALL;ALL;0",
				"SOURCE->CONT:^(?:NA)$;DEST->CONT:^(?:NA|SA)$;^(?:80)$;ALL;2",
				"ALL;DEST->CALL:/MM$;ALL;ALL;5;!DEST->CONT:^(?:EU)$",
				"ALL;ALL;ALL;ALL;3",
			}}},
		{"computed points", "points:\n  - {when: {dest: {continent: same}}, points: 1}\n  - {expr: 'max(1, ceil(qrb_km / 100))'}\n",
			map[string][]string{"POINTS_CALC_F": {"DEST->CONT:SOURCE->CONT;1", "ALL;program#1"}}},
		{"multipliers", "exchange: [{id: zone, kind: cq_zone}]\nmultipliers:\n  - {name: Countries, kind: country, per: band, skip: {dest: {call: {match: '/MM$'}}}, rules: [{when: {dest: {country: KH6}}, value: HI}]}\n  - {name: Zones, kind: cq_zone, field: zone, per: band_mode, weight: {'01': 2}}\n",
			map[string][]string{
				"MULT1_TYPE": {"DXCC"}, "MULT1_FIELD": {"FROM_DXCC"}, "MULT1_COUNT": {"PER_BAND"},
				"MULT1_EXCEPTION": {"DEST->CALL:/MM$;NONE", "DEST->DXCC:^(?:KH6)$;VALUE:HI"},
				"MULT2_TYPE":      {"CQZONE"}, "MULT2_FIELD": {"RCVD"}, "MULT2_COUNT": {"PER_BAND_MODE"},
				"MULT2_MULTIPLIER": {"01;2"},
			}},
		{"country list", "country_list: dxcc\n", map[string][]string{"DXCC_DB_USE_ARRL_LIST": {"YES"}}},
		{"score", "score: points\nscore_by: band_mode\n", map[string][]string{"MULT_SUM": {"NO"}, "SCORE": {"BY_BAND_MODE"}}},
		{"messages", "exchange: [{id: zone, kind: cq_zone}]\nmessages:\n  run: {f1: 'CQ {mycall} TEST', ins: '{call} {f2}', plus: '{zone} {log}'}\n  sp: {f1: '{mycall}'}\n",
			map[string][]string{
				"CW_MESSAGE_1": {"CQ {mycall} TEST"}, "CW_MESSAGE_INS": {"{call} {f2}"},
				"CW_MESSAGE_PLUS": {"{zone} {log}"}, "SP_CW_MESSAGE_1": {"{mycall}"},
			}},
		{"cabrillo and adif", "exchange: [{id: zone, kind: cq_zone}]\ncabrillo: {contest: 'T-{mode}', location: state, assisted: false, qso: [freq, mycall, rst, call, zone, transmitter]}\nadif: {CQZ: '{zone}'}\n",
			map[string][]string{
				"CABRILLO_CONTEST_NAME": {"T-{MODE}"}, "CABRILLO_LOCATION_FIELD": {"STATE"},
				"CABRILLO_ASSISTED_DISABLED": {"YES"}, "CABRILLO_LINE": {"FREQ;MYCALL;SENT;CALL;RCVD;(STN)"},
				"ADIF_KEYS": {"CQZ;{zone}"},
			}},
		{"periods", "periods: {count: 4, length: 6h, contest: 24h}\n", map[string][]string{
			"PERIOD_NUMBER": {"4"}, "PERIOD_LENGTH": {"360"}, "CONTEST_FIRST_HOUR": {"-1"}, "CONTEST_LENGTH": {"1440"},
			"PERIOD_ALIGN": {"YES"}, "PERIOD_AUTOSWITCH": {"YES"},
		}},
		{"fixed periods", "periods: {count: 4, length: 60m, first_hour: 5}\n", map[string][]string{
			"CONTEST_FIRST_HOUR": {"5"}, "PERIOD_ALIGN": nil,
		}},
		{"band changes", "band_changes: {min_time: 10m, per_hour: 8, running_only: true, categories: [multi-op]}\n", map[string][]string{
			"BAND_CHANGE_MIN_TIME": {"10"}, "BAND_CHANGE_PER_HOUR": {"8"}, "BAND_CHANGE_RUNNING_ONLY": {"YES"},
			"BAND_CHANGE_CATEGORIES": {"MULTI-OP"},
		}},
		{"schedule", "schedule: {start: [sat 0:00, '10:00'], length: 48h, operating: {single-op: 36h, all: 40h}}\n", map[string][]string{
			"CONTEST_START": {"SAT 00:00;10:00"}, "CONTEST_LENGTH": {"2880"},
			"OPERATING_TIME_MAX": {"ALL:2400;SINGLE-OP:2160"}, "PERIOD_NUMBER": nil,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := parse(t, minimal+tt.src)
			for key, want := range tt.want {
				if got := d.All(key); strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}

// TestYAMLConditionsEvaluate checks that conditions that become programs
// evaluate like their key=value counterparts.
func TestYAMLConditionsEvaluate(t *testing.T) {
	d := parse(t, minimal+"exchange: [{id: zone, kind: cq_zone}]\npoints:\n  - {when: {any: [{dest: {continent: AF}}, {dest: {zone: ['05', '06']}}]}, points: 9}\n  - {points: 1}\n")
	line := d.All("POINTS_FIELD_BAND_MODE")[0]
	cond := strings.Split(line, ";")[1]
	c, err := d.ParseCondition(cond)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		f    fakeFields
		want bool
	}{
		{fakeFields{"DEST->CONT": "AF"}, true},
		{fakeFields{"DEST->CONT": "EU", "DEST->RCVD": "05"}, true},
		{fakeFields{"DEST->CONT": "EU", "DEST->RCVD": "14"}, false},
	} {
		if got := c.Eval(tt.f, &expr.Env{}); got != tt.want {
			t.Errorf("%v: %v, want %v (%s)", tt.f, got, tt.want, line)
		}
	}
}

// TestYAMLList checks the multiplier list and its conditions.
func TestYAMLList(t *testing.T) {
	d := parse(t, minimal+"list:\n  - {id: ct, name: Connecticut, aliases: [conn], group: W1}\n  - {id: ON, name: Ontario, valid_for: {dest: {country: VE}}}\n")
	if len(d.MultList) != 2 || d.MultList[0].ID != "CT" || d.MultList[0].Aliases[0] != "CONN" || d.MultList[0].Group != "W1" {
		t.Fatalf("list: %+v", d.MultList)
	}
	e := d.MultList[1]
	if !e.HasValidFor() || !e.ValidFor.Eval(fakeFields{"DEST->DXCC": "VE"}, nil) || e.ValidFor.Eval(fakeFields{"DEST->DXCC": "K"}, nil) {
		t.Errorf("valid_for: %+v", e.ValidFor)
	}
}

// TestYAMLErrors checks that mistakes are reported with where they are.
func TestYAMLErrors(t *testing.T) {
	tests := []struct{ src, want string }{
		{"format: 1\nid: x\nname: X\nbands: [20]\nmodes: [CW]\nbandz: [10]\n", "line 6: field bandz not found"},
		{"format: 2\nid: x\nname: X\nbands: [20]\nmodes: [CW]\n", "format: 2 is not supported"},
		{minimal + "dupes: per_band\n", `dupes: unknown value "per_band"`},
		{minimal + "points:\n  - {when: {dest: {contnent: EU}}, points: 1}\n", "unknown field dest.contnent"},
		{minimal + "points:\n  - {expr: 'qrb_kms / 100'}\n", "points[0].expr"},
		{minimal + "multipliers:\n  - {name: X, kind: zones}\n", `multipliers[0].kind: unknown kind "zones"`},
		{minimal + "messages:\n  run: {f1: 'CQ {mycal}'}\n", "unknown name {mycal}"},
		{minimal + "exchange: [{id: call, kind: text}]\n", `"call" is a built-in name`},
		{minimal + "min_off_time: 60\n", "is not a duration"},
		{minimal + "mode_groups: {DIG: [RTTY]}\n", "mode_groups: DIG is not one of the modes"},
		{minimal + "points:\n  - {when: {dest: {continent: {match: '(EU'}}}, points: 1}\n", "missing closing )"},
		{minimal + "band_changes: {running_only: true}\n", "give min_time, per_hour or both"},
		{minimal + "schedule: {start: saturday 00:00, length: 48h}\n", `"saturday 00:00" is not a UTC start`},
		{minimal + "schedule: {start: sat 00:00}\n", "give start and length"},
		{minimal + "schedule: {start: sat 00:00, length: 24h, operating: {all: 36h}}\n", "between 0 and the contest length"},
		{minimal + "schedule: {start: sat 00:00, length: 24h}\nperiods: {count: 2, length: 6h, contest: 12h}\n", "schedule.length and periods.contest differ"},
	}
	for _, tt := range tests {
		_, err := ParseYAML(strings.NewReader(tt.src))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.src, err, tt.want)
		}
	}
}

// TestLibraryOverrides checks that a local YAML file replaces the
// built-in definition of the same contest, that aliases find their
// definitions and that other files in the folder are ignored.
func TestLibraryOverrides(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("OLD.txt", "CONTESTNAME=Old Name\nBANDS=20\n") // not a definition OpenLog reads
	write("same.yaml", strings.Replace(minimal, "id: test\nname: Test Contest", "id: same\nname: Same Contest (local)", 1))
	write("other.yaml", strings.Replace(minimal, "id: test\nname: Test Contest", "id: other\nname: Other", 1))
	builtin := fstest.MapFS{
		"new.yaml":  {Data: []byte(strings.Replace(minimal, "id: test\nname: Test Contest", "id: new\nname: New Name\naliases: [Old Name, OLD]", 1))},
		"same.yaml": {Data: []byte(strings.Replace(minimal, "id: test\nname: Test Contest", "id: same\nname: Same Contest", 1))},
	}
	lib, err := LoadLibraries(builtin, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.Errors) > 0 {
		t.Fatal(lib.Errors)
	}
	var names []string
	for _, d := range lib.Definitions {
		names = append(names, d.Name())
	}
	if got := strings.Join(names, ", "); got != "New Name, Other, Same Contest (local)" {
		t.Errorf("offered: %s", got)
	}
	for _, id := range []string{"Old Name", "OLD", "new", "New Name"} {
		if d := lib.Find(id); d == nil || d.ID != "new" {
			t.Errorf("Find(%q) = %v", id, d)
		}
	}
	if len(lib.All) != 4 {
		t.Errorf("All: %d definitions", len(lib.All))
	}
	// Without a contests folder the built-in definitions still load.
	for _, missing := range []string{filepath.Join(dir, "missing"), ""} {
		lib, err = LoadLibraries(builtin, missing)
		if err != nil || len(lib.Definitions) != 2 {
			t.Errorf("no contests folder %q: %v, %d definitions", missing, err, len(lib.Definitions))
		}
	}
}

// TestBuiltinDefinitions compiles every shipped definition.
func TestBuiltinDefinitions(t *testing.T) {
	files, err := fs.Glob(os.DirFS("../../contests"), "*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no definitions: %v", err)
	}
	for _, f := range files {
		d, err := LoadYAML(filepath.Join("../../contests", f))
		if err != nil {
			t.Error(err)
			continue
		}
		if d.ID+".yaml" != f {
			t.Errorf("%s: id %q does not match the file name", f, d.ID)
		}
	}
}
