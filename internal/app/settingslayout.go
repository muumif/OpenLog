package app

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
)

// SettingsPage is one page of the settings dialog. Both front ends draw
// the dialog from SettingsLayout, so its order, labels, choices and hiding
// rules are written once.
type SettingsPage struct {
	Title    string            `json:"title"`
	Sections []SettingsSection `json:"sections"`
}

// SettingsSection is a titled group of settings on a page.
type SettingsSection struct {
	Title    string `json:"title"`
	Hint     string `json:"hint,omitempty"`
	Advanced bool   `json:"advanced,omitempty"` // folded away until opened
	// HideWhen hides the whole section (a radio's details while it has
	// no model).
	HideWhen []SettingCond `json:"hide_when,omitempty"`
	Fields   []Setting     `json:"fields"`
}

// Setting is one editable setting.
type Setting struct {
	Path        string `json:"path"` // JSON path in settings.json, array index included: radios.0.model
	Label       string `json:"label"`
	Kind        string `json:"kind"` // a Setting… constant
	Hint        string `json:"hint,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Choices are offered by SettingChoose and SettingCombo. An empty
	// value shows as the first choice ("" is "none" for a device type).
	Choices []SettingChoice `json:"choices,omitempty"`
	// HideWhen hides the setting while any condition holds. A hidden
	// setting keeps its value.
	HideWhen []SettingCond `json:"hide_when,omitempty"`
}

// SettingChoice is one choice of an enumerated setting: the value stored
// and the text shown.
type SettingChoice struct {
	Value string `json:"value"`
	Text  string `json:"text"`
}

// SettingCond holds while the setting at Path has one of Values, written
// as SettingValue writes them.
type SettingCond struct {
	Path   string   `json:"path"`
	Values []string `json:"values"`
}

// Setting kinds: how a setting is edited.
const (
	SettingCheck    = "check"    // a bool
	SettingText     = "text"     // free text
	SettingNumber   = "number"   // a whole or decimal number
	SettingCIVAddr  = "civ_addr" // an Icom address: hex, as the radio shows it (ParseCIVAddr)
	SettingChoose   = "choose"   // one of Choices; whole numbers too
	SettingCombo    = "combo"    // Choices offered, any text accepted
	SettingFolder   = "folder"   // a folder, with a chooser
	SettingPassword = "password" // hidden text
	SettingPort     = "port"     // a transport spec, the serial ports offered
	SettingModel    = "model"    // a radio model, searchable
	SettingAudioIn  = "audio_in" // a capture device, the devices offered
	SettingKeys     = "keys"     // the keyboard shortcuts: each front end lists its own commands
)

// SettingsUnlisted are the settings the dialog leaves out, by path
// prefix: what the program remembers (the logs, the last server) and the
// options windows keep in their own right-click menus.
var SettingsUnlisted = []string{
	"last_log", "recent_logs", "last_call", "network.last_server",
	"cluster.hide_modes", "cluster.sort", "world_map",
}

// SettingsPageFor returns the page and section titled name, or the page
// of that title with section "", or ok false.
func SettingsPageFor(name string) (page, section string, ok bool) {
	for _, p := range SettingsLayout() {
		if p.Title == name {
			return p.Title, "", true
		}
		for _, s := range p.Sections {
			if s.Title == name {
				return p.Title, s.Title, true
			}
		}
	}
	return "", "", false
}

// settingsLayout is built once; SettingsLayout hands out copies.
var settingsLayout = buildSettingsLayout()

// SettingsLayout is the settings dialog: pages of sections of settings, in
// the order shown. Every setting in config.Settings is either here or in
// SettingsUnlisted.
func SettingsLayout() []SettingsPage {
	out := make([]SettingsPage, len(settingsLayout))
	copy(out, settingsLayout)
	return out
}

func buildSettingsLayout() []SettingsPage {
	check := func(path, label string) Setting { return Setting{Path: path, Label: label, Kind: SettingCheck} }
	text := func(path, label, hint string) Setting {
		return Setting{Path: path, Label: label, Kind: SettingText, Hint: hint}
	}
	number := func(path, label string) Setting { return Setting{Path: path, Label: label, Kind: SettingNumber} }
	folder := func(path, label, hint string) Setting {
		return Setting{Path: path, Label: label, Kind: SettingFolder, Hint: hint}
	}
	choose := func(path, label string, choices ...string) Setting {
		s := Setting{Path: path, Label: label, Kind: SettingChoose}
		for i := 0; i+1 < len(choices); i += 2 {
			s.Choices = append(s.Choices, SettingChoice{Value: choices[i], Text: choices[i+1]})
		}
		return s
	}
	port := func(path string) Setting {
		return Setting{Path: path, Label: "Port", Kind: SettingPort, Placeholder: "serial:/dev/cu.usbserial:38400 or tcp:host:port"}
	}
	hide := func(s Setting, path string, values ...string) Setting {
		s.HideWhen = append(s.HideWhen, SettingCond{Path: path, Values: values})
		return s
	}
	// switched hides every setting after the first (the switch) while the
	// switch has one of the values given.
	switched := func(values []string, fields ...Setting) []Setting {
		for i := 1; i < len(fields); i++ {
			fields[i] = hide(fields[i], fields[0].Path, values...)
		}
		return fields
	}
	off, none := []string{"false"}, []string{"none"}

	radio := func(i int) []SettingsSection {
		p := "radios." + strconv.Itoa(i) + "."
		n := strconv.Itoa(i + 1)
		noModel := []SettingCond{{Path: p + "model", Values: []string{""}}}
		model := Setting{Path: p + "model", Label: "Model", Kind: SettingModel}
		portField := port(p + "port")
		portField.HideWhen = noModel
		def := func(v, t string) []string { return []string{v, t} }
		lines := []string{"default", "Radio default", "on", "On", "off", "Off"}
		return []SettingsSection{
			{Title: "Radio " + n, Fields: []Setting{model, portField}},
			{Title: "Radio " + n + " connection details", Advanced: true, HideWhen: noModel, Fields: []Setting{
				choose(p+"baud", "Baud rate", append(def("0", "Default"), intChoices(1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200)...)...),
				choose(p+"data_bits", "Data bits", "0", "Default (8)", "7", "7", "8", "8"),
				choose(p+"stop_bits", "Stop bits", "0", "Default (1)", "1", "1", "2", "2"),
				choose(p+"parity", "Parity", config.ParityNone, "None", config.ParityEven, "Even", config.ParityOdd, "Odd"),
				choose(p+"rts", "RTS", lines...),
				choose(p+"dtr", "DTR", lines...),
				number(p+"poll_ms", "Poll interval (ms)"),
				{Path: p + "civ_addr", Label: "CI-V address", Kind: SettingCIVAddr, Placeholder: "the model's own", Hint: "Icom only, in hex as the radio shows it, e.g. 7A"},
				number(p+"transverter_offset_khz", "Transverter offset (kHz)"),
			}},
		}
	}

	keyerType := "keyer.type"
	keyer := switched(none,
		choose(keyerType, "Keyer", "none", "None", "winkeyer", "WinKeyer", "serial", "Serial port (DTR/RTS keying)", "cat", "Through the radio (CAT)"),
		hide(port("keyer.port"), keyerType, "cat"),
		number("keyer.wpm", "Speed (WPM)"),
		hide(choose("keyer.paddle", "Paddle mode", "Iambic A", "Iambic A", "Iambic B", "Iambic B", "Ultimatic", "Ultimatic", "Bug", "Bug"), keyerType, "serial", "cat"),
		hide(check("keyer.swap", "Swap paddles"), keyerType, "serial", "cat"),
		hide(check("keyer.key_rts", "Key on RTS (else DTR)"), keyerType, "winkeyer", "cat"),
		hide(check("keyer.ptt", "PTT on the other line"), keyerType, "winkeyer", "cat"),
		hide(number("keyer.ptt_lead_ms", "PTT lead (ms)"), keyerType, "serial", "cat"),
		hide(number("keyer.ptt_tail_ms", "PTT tail (ms)"), keyerType, "serial", "cat"),
		hide(check("keyer.show_sent", "Show the CW being sent under the entry line"), keyerType, "cat"),
	)

	var nodes []SettingChoice
	for _, n := range cluster.Nodes {
		nodes = append(nodes, SettingChoice{Value: n.Name, Text: n.Name})
	}
	broadcast := func(path, label string) Setting {
		return Setting{Path: path, Label: label, Kind: SettingText, Placeholder: "off"}
	}

	return []SettingsPage{
		{Title: "General", Sections: []SettingsSection{
			{Title: "Folders", Fields: []Setting{
				folder("data_dir", "Data folder", "Country files and the call database. Empty: “data” beside the settings file."),
				folder("log_dir", "Log folder", "Where new logs go. Empty: Documents/OpenLog."),
			}},
			{Title: "At start", Fields: []Setting{
				check("check_updates", "Check for a new version of OpenLog"),
				check("update_reference_data", "Keep country files and call database up to date"),
				check("contest_calendar", "Show the contest calendar on the start screen"),
			}},
		}},
		{Title: "Operating", Sections: []SettingsSection{
			{Title: "Entry", Fields: []Setting{
				check("esm", "Enter sends message (ESM)"),
				number("repeat_seconds", "CQ repeat interval (s)"),
				check("read_only", "Open logs read-only"),
			}},
			{Title: "Log columns", Hint: "Optional columns of the log and entry line; the others follow the contest.", Fields: []Setting{
				check("log_fields.qso", "QSO number"),
				check("log_fields.freq", "Frequency"),
				check("log_fields.mode", "Mode"),
				check("log_fields.period", "Period"),
				check("log_fields.az", "Beam heading"),
				{Path: "log_fields.lines", Label: "Recent QSOs", Kind: SettingNumber, Hint: "Shown above the entry line."},
			}},
			{Title: "Backups", Fields: switched(off,
				check("auto_backup.enabled", "Back up the log automatically"),
				number("auto_backup.interval_min", "Every (min)"),
				folder("auto_backup.dir", "Folder", "Empty: beside the log."),
			)},
		}},
		{Title: "Keyboard", Sections: []SettingsSection{
			{Title: "Shortcuts", Hint: "Click a box and press the keys: the first replaces the keys shown, more add to them. " +
				"Backspace takes them away; the arrow puts the default back. A shortcut needs Ctrl, Alt or Cmd. " +
				"Keys the desktop keeps for itself (Alt+F10 on some Linux desktops) never reach OpenLog.",
				Fields: []Setting{{Path: "keys", Label: "Shortcuts", Kind: SettingKeys}}},
		}},
		{Title: "Radios", Sections: append(append([]SettingsSection{
			{Title: "Setup", Fields: []Setting{
				func() Setting {
					s := choose("so2r.setup", "Operating", config.SetupSO1R, "One radio (SO1R)",
						config.SetupSO2V, "Two VFOs of radio 1 (SO2V)", config.SetupSO2R, "Two radios (SO2R)")
					s.Hint = "An entry line for each radio or VFO. SO2V leaves radio 2 unused."
					return s
				}(),
				hide(func() Setting {
					s := choose("so2r.layout", "Entry lines", config.LayoutStacked, "One above the other",
						config.LayoutSide, "Side by side")
					s.Hint = "Side by side needs a wide window: twice the entry line."
					return s
				}(), "so2r.setup", "", config.SetupSO1R),
				hide(Setting{Path: "so2r.listen_other", Label: "Listen to the other radio while transmitting", Kind: SettingCheck,
					Hint: "Through the SO2R controller."}, "so2r.setup", "", config.SetupSO1R, config.SetupSO2V),
			}},
		}, radio(0)...), radio(1)...)},
		{Title: "CW and voice", Sections: []SettingsSection{
			{Title: "Keyer", Fields: keyer},
			{Title: "Voice keyer", Fields: []Setting{
				folder("dvk.dir", "Messages folder", "F1.wav … F12.wav, played for the function keys. Empty: no voice keyer."),
				{Path: "dvk.player", Label: "Player command", Kind: SettingText,
					Hint: "Plays a message; %s is the file. Empty: the system's own player."},
				{Path: "dvk.data_mode", Label: "Switch the radio to data mode while a message plays", Kind: SettingCheck,
					Hint: "For radios that send the computer's audio only in data mode (USB-D), such as the IC-7600."},
			}},
		}},
		{Title: "Recorder", Sections: []SettingsSection{
			{Title: "Recorder", Fields: []Setting{
				{Path: "recorder.radio_device", Label: "Radio audio", Kind: SettingAudioIn, Placeholder: "none"},
				{Path: "recorder.mic_device", Label: "Microphone", Kind: SettingAudioIn, Placeholder: "none"},
				folder("recorder.dir", "Folder", "A folder per log inside it. Empty: “recordings” beside the log."),
				choose("recorder.bitrate_kbps", "Bitrate (kbps)", intChoices(audio.Bitrates...)...),
				number("recorder.file_minutes", "New file every (min)"),
				check("recorder.auto_start", "Start recording when the log opens"),
			}},
		}},
		{Title: "Station accessories", Sections: []SettingsSection{
			{Title: "SO2R controller", Fields: switched(none,
				choose("so2r.type", "Controller", "none", "None", "otrsp", "OTRSP"),
				port("so2r.port"),
			)},
			{Title: "Rotator", Fields: switched(none,
				choose("rotator.type", "Rotator", "none", "None", "pstrotator", "PstRotator", "gs232", "Yaesu GS-232"),
				text("rotator.addr", "Address", "PstRotator: host:port. GS-232: a serial port, e.g. serial:/dev/cu.usbserial:9600."),
			)},
			{Title: "Antenna switching", Fields: []Setting{
				{Path: "antenna.addr", Label: "Antenna server", Kind: SettingText, Placeholder: "host:port", Hint: "Empty: no antenna switching."},
			}},
		}},
		{Title: "Cluster", Sections: []SettingsSection{
			{Title: "Cluster", Fields: []Setting{
				{Path: "cluster.node", Label: "Node", Kind: SettingCombo, Choices: nodes, Placeholder: "a node from the list or host:port"},
				check("cluster.auto_connect", "Connect when a log opens"),
				{Path: "cluster.spot_age_min", Label: "Spot age (min)", Kind: SettingNumber, Hint: "Older spots leave the band map."},
			}},
		}},
		{Title: "Network and services", Sections: []SettingsSection{
			{Title: "Multi-op network", Fields: []Setting{
				text("network.station_id", "Station ID", "This computer's name on the server: letters, digits and _."),
			}},
			{Title: "UDP broadcast", Hint: "N1MM-compatible packets, each to a host:port such as 127.0.0.1:12060. Empty: not sent.", Fields: []Setting{
				broadcast("broadcast.radio", "Radio info"),
				broadcast("broadcast.qsos", "Contacts"),
				broadcast("broadcast.spots", "Spots"),
				broadcast("broadcast.direction", "Rotor heading"),
			}},
			{Title: "Callsign lookup", Fields: switched(none,
				choose("lookup.service", "Service", "none", "None", "qrz", "QRZ.com", "hamqth", "HamQTH"),
				text("lookup.user", "User", ""),
				Setting{Path: "lookup.password", Label: "Password", Kind: SettingPassword},
			)},
			{Title: "Live score", Fields: switched(off,
				check("livescore.enabled", "Send the score while operating"),
				text("livescore.url", "Server URL", ""),
				number("livescore.interval_min", "Every (min)"),
			)},
		}},
	}
}

// intChoices are whole-number choices shown as they are.
func intChoices(ns ...int) []string {
	var out []string
	for _, n := range ns {
		s := strconv.Itoa(n)
		out = append(out, s, s)
	}
	return out
}

// SettingField finds the setting at a JSON path ("radios.0.model") in v,
// a struct value: struct fields by their JSON name (else Go name), array
// elements by index.
func SettingField(v reflect.Value, path string) (reflect.Value, bool) {
	for _, part := range strings.Split(path, ".") {
		switch v.Kind() {
		case reflect.Struct:
			found := false
			for i := 0; i < v.NumField(); i++ {
				if FieldJSONName(v.Type().Field(i)) == part {
					v, found = v.Field(i), true
					break
				}
			}
			if !found {
				return reflect.Value{}, false
			}
		case reflect.Array, reflect.Slice:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= v.Len() {
				return reflect.Value{}, false
			}
			v = v.Index(i)
		default:
			return reflect.Value{}, false
		}
	}
	return v, true
}

// FieldJSONName is a struct field's name in JSON: its tag, else its Go name.
func FieldJSONName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		return f.Name
	}
	return name
}

// maxCIVAddr is the highest address an Icom radio can have; E0 is the
// computer's.
const maxCIVAddr = 0xDF

// ParseCIVAddr reads a CI-V address in hex, as Icom writes it: 7A, 7Ah or
// 0x7A. Empty or 0 is the model's own.
func ParseCIVAddr(s string) (int, error) {
	h := strings.ToLower(strings.TrimSpace(s))
	h = strings.TrimSuffix(strings.TrimPrefix(h, "0x"), "h")
	if h == "" && strings.TrimSpace(s) == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(h, 16, 8)
	if err != nil || n > maxCIVAddr {
		return 0, fmt.Errorf("%q is not an address from 01 to DF (hex), such as 7A", s)
	}
	return int(n), nil
}

// FormatCIVAddr writes a CI-V address for editing: "7A", "" for 0.
func FormatCIVAddr(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%02X", n)
}

// SettingValue writes a setting's value as conditions and choices name it:
// "true"/"false", whole numbers in decimal, strings as they are.
func SettingValue(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	case reflect.String:
		return v.String()
	}
	return ""
}

// StationField is one field of the contest and station dialog.
type StationField struct {
	Name  string `json:"name"` // scoring.Station field; Address.0 … Address.2 for the address lines
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
}

// StationSection is a titled group of the contest and station dialog.
type StationSection struct {
	Title  string         `json:"title"`
	Fields []StationField `json:"fields"`
}

// StationLayout is the contest and station dialog (the log's own station,
// stored in its header), in the order shown.
var StationLayout = []StationSection{
	{Title: "Station", Fields: []StationField{
		{Name: "Call", Label: "Callsign"},
		{Name: "Operators", Label: "Operators", Hint: "All operators' calls, separated by spaces"},
		{Name: "OpName", Label: "Operator name", Hint: "Sent in contests that exchange names"},
		{Name: "Exchange", Label: "Sent exchange"},
	}},
	{Title: "Location", Fields: []StationField{
		{Name: "Grid", Label: "Locator"},
		{Name: "CQZone", Label: "CQ zone"},
		{Name: "ITUZone", Label: "ITU zone"},
		{Name: "State", Label: "State or province"},
		{Name: "DXCC", Label: "DXCC entity", Hint: "A prefix; empty: from the callsign"},
		{Name: "Location", Label: "Cabrillo location"},
	}},
	{Title: "Category", Fields: []StationField{
		{Name: "Category", Label: "Operator"},
		{Name: "Assisted", Label: "Assisted"},
		{Name: "Band", Label: "Band"},
		{Name: "Mode", Label: "Mode"},
		{Name: "Power", Label: "Power"},
		{Name: "StationCat", Label: "Station"},
		{Name: "Transmitter", Label: "Transmitter"},
		{Name: "TimeCat", Label: "Time"},
		{Name: "Overlay", Label: "Overlay"},
		{Name: "Class", Label: "Class"},
	}},
	{Title: "Contact (Cabrillo header)", Fields: []StationField{
		{Name: "Name", Label: "Name"},
		{Name: "Email", Label: "Email"},
		{Name: "Club", Label: "Club"},
		{Name: "Address.0", Label: "Address"},
		{Name: "Address.1", Label: ""},
		{Name: "Address.2", Label: ""},
		{Name: "City", Label: "City"},
		{Name: "Zip", Label: "Postcode"},
		{Name: "AddrState", Label: "State or province"},
		{Name: "Country", Label: "Country"},
	}},
}
