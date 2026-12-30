// Package config persists application settings (hardware, services,
// window preferences) as JSON in the user's configuration directory.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/muumif/openlog/internal/fsutil"
)

// Radio configures one CAT connection. The serial settings apply when Port
// is a serial port; each has a default that leaves the choice to the
// radio model (its factory rate, the control lines it needs).
type Radio struct {
	Model                string  `json:"model"`     // radio.Model name, "" = none
	Port                 string  `json:"port"`      // transport spec, e.g. serial:/dev/ttyUSB0:38400, tcp:host:port, ws://host:40001
	Baud                 int     `json:"baud"`      // 0: the rate in Port, else the model's factory rate
	DataBits             int     `json:"data_bits"` // 7 or 8; 0 = 8
	StopBits             int     `json:"stop_bits"` // 1 or 2; 0 = 1
	Parity               string  `json:"parity"`    // ParityNone, ParityEven, ParityOdd
	RTS                  string  `json:"rts"`       // LineDefault, LineOn, LineOff
	DTR                  string  `json:"dtr"`       // LineDefault, LineOn, LineOff
	PollMs               int     `json:"poll_ms"`
	CIVAddr              int     `json:"civ_addr,omitempty"` // override Icom address
	TransverterOffsetKHz float64 `json:"transverter_offset_khz,omitempty"`
}

// Radio serial parity choices.
const (
	ParityNone = "none"
	ParityEven = "even"
	ParityOdd  = "odd"
)

// Radio control line (RTS, DTR) choices. LineDefault is what the radio
// model needs: RTS on for Yaesu radios ("CAT RTS"), otherwise off.
const (
	LineDefault = "default"
	LineOn      = "on"
	LineOff     = "off"
)

// Keyer configures CW output.
type Keyer struct {
	Type      string `json:"type"` // none, winkeyer, serial, cat
	Port      string `json:"port"`
	WPM       int    `json:"wpm"`
	KeyRTS    bool   `json:"key_rts"` // serial keyer: key on RTS instead of DTR
	PTT       bool   `json:"ptt"`     // serial keyer: PTT on the other line
	Paddle    string `json:"paddle"`  // WinKeyer paddle mode
	Swap      bool   `json:"swap"`
	PTTLeadMs int    `json:"ptt_lead_ms"`
	PTTTailMs int    `json:"ptt_tail_ms"`
	// ShowSent shows the CW being sent under the entry line, colouring
	// each character as it is keyed (serial and WinKeyer keyers only).
	ShowSent bool `json:"show_sent"`
}

// WorldMap holds the world map window's options (its context menu).
type WorldMap struct {
	GrayLine       bool    `json:"gray_line"`       // Day and night → Shade the night side
	TerminatorOnly bool    `json:"terminator_only"` // Day and night → Day/night line only
	Twilight       string  `json:"twilight"`        // civil (-6°) or nautical (-12°)
	DFLayer        bool    `json:"df_layer"`        // Ionospheric gray line (D to F layer)
	Spotters       string  `json:"spotters"`        // SpottersNone, SpottersBand, SpottersAll
	Projection     string  `json:"projection"`      // mercator or azimuthal
	Zoom           float64 `json:"zoom"`            // 1…3
	FitStation     bool    `json:"fit_station"`     // zoom to show home and the located station together
	Prefixes       bool    `json:"prefixes"`        // country prefixes on the map
}

// Display spotters choices of the world map.
const (
	SpottersNone = "none"
	SpottersBand = "band" // on the station's band(s)
	SpottersAll  = "all"
)

// Station setups: the radios the operator works, one entry line each.
const (
	SetupSO1R = "so1r" // one radio, one entry line
	SetupSO2V = "so2v" // radio 1's VFOs A and B, an entry line each
	SetupSO2R = "so2r" // radios 1 and 2, an entry line each
)

// Layouts of the two entry lines (SO2V, SO2R).
const (
	LayoutStacked = "stacked" // line 2 below line 1
	LayoutSide    = "side"    // line 2 beside line 1
)

// Settings is the complete configuration.
type Settings struct {
	DataDir string `json:"data_dir"` // downloaded country files and call database; "" is data/ beside the settings
	LastLog string `json:"last_log"`
	// RecentLogs lists recently opened logs, most recent first.
	RecentLogs []string `json:"recent_logs"`
	// LastCall is the station callsign of the last log opened or made,
	// proposed for the next new log.
	LastCall string   `json:"last_call"`
	LogDir   string   `json:"log_dir"`
	Radios   [2]Radio `json:"radios"`
	Keyer    Keyer    `json:"keyer"`
	SO2R     struct {
		Type string `json:"type"` // none, otrsp
		Port string `json:"port"`
		// Setup is how many radios the operator works: SetupSO1R (also
		// ""), SetupSO2V or SetupSO2R.
		Setup string `json:"setup,omitempty"`
		// ListenOther routes the receive audio to the other radio while a
		// message goes out (SO2R, through the controller).
		ListenOther bool `json:"listen_other,omitempty"`
		// Layout places the two entry lines: LayoutStacked (also "") or
		// LayoutSide.
		Layout string `json:"layout,omitempty"`
	} `json:"so2r"`
	Rotator struct {
		Type string `json:"type"` // none, pstrotator, gs232
		Addr string `json:"addr"`
	} `json:"rotator"`
	Antenna struct {
		Addr string `json:"addr"` // antenna server host:port
	} `json:"antenna"`
	Cluster struct {
		Node        string `json:"node"` // a cluster.Nodes name or host:port
		AutoConnect bool   `json:"auto_connect"`
		SpotAgeMin  int    `json:"spot_age_min"`
		// HideModes are the mode groups (cluster.Modes) the band map
		// leaves out when the log is not on a network server.
		HideModes []string `json:"hide_modes,omitempty"`
		// Sort is the band map's order (cluster.SortBy names: freq,
		// time, mult, call, mode, spots); "" is by frequency.
		Sort string `json:"sort,omitempty"`
	} `json:"cluster"`
	// Network is this computer's part in a multi-op network: the server
	// itself is a separate program (cmd/openlog-server).
	Network struct {
		StationID  string `json:"station_id"`  // A-Z, 0-9, _: this computer's name on the network
		LastServer string `json:"last_server"` // host:port of the server joined last
	} `json:"network"`
	Broadcast struct {
		Radio     string `json:"radio"`
		Spots     string `json:"spots"`
		QSOs      string `json:"qsos"`
		Direction string `json:"direction"`
	} `json:"broadcast"`
	Lookup struct {
		Service  string `json:"service"` // none, qrz, hamqth
		User     string `json:"user"`
		Password string `json:"password,omitempty"` // kept in the system keychain (secrets.go), never written here
	} `json:"lookup"`
	LiveScore  LiveScore  `json:"livescore"`
	AutoBackup AutoBackup `json:"auto_backup"`
	DVK        struct {
		Dir    string `json:"dir"`    // folder with F1.wav ... F12.wav
		Player string `json:"player"` // external player command, e.g. "afplay" or "aplay"
		// DataMode switches radio 1 to data mode (USB-D) while a message
		// plays, for radios that take the computer's audio only there.
		DataMode bool `json:"data_mode"`
	} `json:"dvk"`
	// Recorder records the radio's audio and the microphone (Recorder
	// window); each QSO is tagged with its place in the recording.
	Recorder struct {
		Dir         string `json:"dir"`          // folder; a folder per log inside it. Empty: "recordings" beside the log
		RadioDevice string `json:"radio_device"` // capture device carrying the radio's audio
		MicDevice   string `json:"mic_device"`   // capture device of the microphone
		BitrateKbps int    `json:"bitrate_kbps"` // MP3 bitrate
		FileMinutes int    `json:"file_minutes"` // start a new file after this long
		AutoStart   bool   `json:"auto_start"`   // start recording when the log opens
	} `json:"recorder"`
	// LogFields switches the optional log and entry line columns
	// ("Log and entry fields"); the others follow the contest.
	LogFields struct {
		QSO    bool `json:"qso"`
		Freq   bool `json:"freq"`
		Mode   bool `json:"mode"`
		Period bool `json:"period"`
		Az     bool `json:"az"`
		Lines  int  `json:"lines"` // recent QSOs shown above the entry line
	} `json:"log_fields"`
	ESM      bool `json:"esm"` // Enter Sends Message
	ReadOnly bool `json:"read_only"`
	// RepeatSeconds is the CQ repeat loop interval (Keyer → Auto-repeat CQ, REPEAT).
	RepeatSeconds int      `json:"repeat_seconds"`
	WorldMap      WorldMap `json:"world_map"`
	// CheckUpdates asks GitHub at start whether a newer OpenLog is out.
	CheckUpdates bool `json:"check_updates"`
	// UpdateReferenceData checks in the background for newer country
	// files and call database once they are a week old (conditional
	// requests, see refdata). Missing files are downloaded either way.
	UpdateReferenceData bool `json:"update_reference_data"`
	// ContestCalendar lists the coming contests from the WA7BNM Contest
	// Calendar on the log chooser.
	ContestCalendar bool `json:"contest_calendar"`
	// Keys are the keyboard shortcuts changed from the defaults (Settings
	// → Keyboard), by action name, each "Ctrl+Alt+F10" style; an empty
	// list takes an action's keys away. An action not here has its
	// default keys.
	Keys map[string][]string `json:"keys,omitempty"`
}

// Defaults returns a usable starting configuration.
func Defaults() Settings {
	var s Settings
	s.Keyer = Keyer{Type: "none", WPM: 28, Paddle: "Iambic B", PTTLeadMs: 30, PTTTailMs: 30, ShowSent: true}
	for i := range s.Radios {
		s.Radios[i] = Radio{PollMs: 250, Parity: ParityNone, RTS: LineDefault, DTR: LineDefault}
	}
	s.Cluster.SpotAgeMin = 60
	s.LiveScore.IntervalMin = 5
	s.AutoBackup.IntervalMin = 10
	s.ESM = true
	s.RepeatSeconds = 6
	s.LogFields.Lines = 6
	s.Recorder.BitrateKbps = 64
	s.Recorder.FileMinutes = 60
	s.CheckUpdates = true
	s.UpdateReferenceData = true
	s.ContestCalendar = true
	// Defaults: gray line on, nautical twilight, spotters on the
	// station's bands, Mercator, no zoom, country prefixes shown.
	s.WorldMap = WorldMap{GrayLine: true, Twilight: "nautical", Spotters: SpottersBand, Projection: "mercator", Zoom: 1, FitStation: true, Prefixes: true}
	return s
}

// maxRecent bounds the recent-log list.
const maxRecent = 10

// AddRecent moves path to the front of the recent-log list.
func (s *Settings) AddRecent(path string) {
	list := []string{path}
	for _, p := range s.RecentLogs {
		if p != path && len(list) < maxRecent {
			list = append(list, p)
		}
	}
	s.RecentLogs = list
}

// Path returns the default settings file location.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "openlog", "settings.json"), nil
}

// Load reads settings from path, returning defaults if the file is
// missing. Passwords come from the system keychain; one still in the
// file is moved there and the file rewritten without it.
func Load(path string) (Settings, error) {
	s := Defaults()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	if s.DataDir == "data" {
		s.DataDir = "" // the old default, a data folder beside the program
	}
	migrateNetwork(b, &s)
	if loadSecrets(&s) {
		if err := write(path, s); err != nil {
			return s, err
		}
	}
	return s, nil
}

// Save writes settings atomically, passwords to the system keychain
// instead of the file. When the keychain refuses a password the rest is
// still saved and the error wraps ErrSecretNotStored.
func Save(path string, s Settings) error {
	secretErr := saveSecrets(s)
	if err := write(path, s); err != nil {
		return err
	}
	return secretErr
}

// write writes settings to path without their passwords.
func write(path string, s Settings) error {
	s.Lookup.Password = ""
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(path, b, 0o600)
}

// migrateNetwork takes the server address from settings written before
// the network server became its own program (network.mode client and
// network.addr). Their server mode has no counterpart: run
// openlog-server instead.
func migrateNetwork(b []byte, s *Settings) {
	var old struct {
		Network struct {
			Mode string `json:"mode"`
			Addr string `json:"addr"`
		} `json:"network"`
	}
	if json.Unmarshal(b, &old) != nil || s.Network.LastServer != "" {
		return
	}
	if old.Network.Mode == "client" && old.Network.Addr != "" {
		s.Network.LastServer = old.Network.Addr
	}
}

// LiveScore posts the score to a live score board every IntervalMin
// minutes; a station's settings and the server's config both have it.
type LiveScore struct {
	Enabled     bool   `json:"enabled"`
	URL         string `json:"url"` // "" is livescore.DefaultURL
	IntervalMin int    `json:"interval_min"`
}

// Due reports whether a post is due at now, the last one made at last.
func (l LiveScore) Due(now, last time.Time) bool { return l.Enabled && due(now, last, l.IntervalMin) }

// AutoBackup copies the log into Dir every IntervalMin minutes; a
// station's settings and the server's config both have it.
type AutoBackup struct {
	Enabled     bool   `json:"enabled"`
	IntervalMin int    `json:"interval_min"`
	Dir         string `json:"dir"` // "" is the log's folder
}

// Due reports whether a backup is due at now, the last one made at last.
func (b AutoBackup) Due(now, last time.Time) bool { return b.Enabled && due(now, last, b.IntervalMin) }

func due(now, last time.Time, intervalMin int) bool {
	return now.Sub(last) >= time.Duration(intervalMin)*time.Minute
}
