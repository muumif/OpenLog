package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/calendar"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/solar"
	"github.com/muumif/openlog/internal/update"
)

// ErrNoData is wrapped by Manager operations that need reference data
// when the data directory could not be loaded.
var ErrNoData = errors.New("reference data not loaded")

// Manager owns the open log and its station for interactive front ends
// (the desktop window) that open, create and switch
// logs while running. At most one log is open at a time.
type Manager struct {
	SettingsPath string

	mu      sync.Mutex
	cfg     config.Settings
	data    *Data
	dataErr error
	session *Session
	station *Station
	answers *lookup.Store  // QRZ.com / HamQTH answers shared by all logs (lookupStoreLocked)
	solar   *solar.Feed    // solar-terrestrial data shared by all logs (Solar)
	cal     *calendar.Feed // the contest calendar (UpcomingContests)

	update    *update.Result // last update check answer (CheckUpdate)
	updateURL string         // releases API address; "" is update.LatestURL (tests)
}

// NewManager loads settings and reference data (LoadData): the
// downloaded files in the data folder, which may still be missing
// (FetchReferenceData gets them), and the contest definitions. dataDir,
// when set, overrides the data folder from the settings.
func NewManager(settingsPath, dataDir string) (*Manager, error) {
	cfg, err := config.Load(settingsPath)
	if err != nil {
		return nil, fmt.Errorf("settings %s: %w", settingsPath, err)
	}
	if dataDir != "" {
		cfg.DataDir = dataDir
	}
	m := &Manager{SettingsPath: settingsPath, cfg: cfg}
	m.loadData()
	return m, nil
}

// NewManagerData is NewManager with reference data already loaded, for
// tools and tests that run several managers on one set of data.
func NewManagerData(settingsPath string, data *Data) (*Manager, error) {
	cfg, err := config.Load(settingsPath)
	if err != nil {
		return nil, fmt.Errorf("settings %s: %w", settingsPath, err)
	}
	return &Manager{SettingsPath: settingsPath, cfg: cfg, data: data}, nil
}

func (m *Manager) loadData() {
	m.data, m.dataErr = LoadData(ResolveDataDir(m.cfg.DataDir, m.SettingsPath), ContestDir(m.SettingsPath))
}

// ResolveDataDir is the folder of the downloaded reference files: dir
// when set, else data/ beside the settings file.
func ResolveDataDir(dir, settingsPath string) string {
	if dir == "" {
		dir = filepath.Join(filepath.Dir(settingsPath), "data")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// ContestDir is the folder of the operator's own contest definitions
// (*.yaml): contests/ beside the settings file.
func ContestDir(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "contests")
}

// FetchReferenceData downloads the reference files that are missing or,
// with olderThan > 0, older than that, and reloads the reference data
// when any was downloaded. An open log keeps the data it was opened
// with; the next log opened (or RELOAD) uses the new files.
func (m *Manager) FetchReferenceData(ctx context.Context, olderThan time.Duration) ([]string, error) {
	m.mu.Lock()
	dir := ResolveDataDir(m.cfg.DataDir, m.SettingsPath)
	m.mu.Unlock()
	done, err := FetchReferenceData(ctx, dir, olderThan)
	if len(done) > 0 {
		m.mu.Lock()
		if ResolveDataDir(m.cfg.DataDir, m.SettingsPath) == dir {
			m.loadData()
		}
		m.mu.Unlock()
	}
	return done, err
}

// Settings returns a copy of the current settings.
func (m *Manager) Settings() config.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Data returns the reference data, or why it could not be loaded.
func (m *Manager) Data() (*Data, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data, m.noDataLocked()
}

// noDataLocked is ErrNoData with the reason, while the reference data
// is not loaded; nil once it is.
func (m *Manager) noDataLocked() error {
	if m.data != nil {
		return nil
	}
	return fmt.Errorf("%w: %v", ErrNoData, m.dataErr)
}

// Current returns the open session and station, or nils.
func (m *Manager) Current() (*Session, *Station) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.session, m.station
}

// LogExt is the extension of OpenLog's logs. The file format is the same
// as .dxn logs, which OpenLog also reads (see ForeignExts).
const LogExt = ".opl"

// ForeignExts are the extensions of logs in the same format written by
// other programs: .dxn, and .dxl for the same format.
var ForeignExts = []string{".dxn", ".dxl"}

// IsForeignLog reports whether path names a .dxn or .dxl log.
func IsForeignLog(path string) bool {
	ext := filepath.Ext(path)
	for _, e := range ForeignExts {
		if strings.EqualFold(ext, e) {
			return true
		}
	}
	return false
}

// LogPath gives a log file name the .opl extension: a .dxn or .dxl
// extension is replaced and a missing extension added.
func LogPath(path string) string {
	switch ext := filepath.Ext(path); {
	case strings.EqualFold(ext, LogExt):
		return path
	case IsForeignLog(path):
		return strings.TrimSuffix(path, ext) + LogExt
	}
	return path + LogExt
}

// OwnCopy is the file to open for a log: a .dxn or .dxl log is copied to
// an .opl file of the same name in the same folder, unless there is one
// already, and the original stays unchanged. Any other log is its own.
func OwnCopy(path string) (string, error) {
	if !IsForeignLog(path) {
		return path, nil
	}
	opl := LogPath(path)
	return opl, CopyLog(path, opl)
}

// CopyLog copies a log to dst unless that exists.
func CopyLog(path, dst string) error {
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := fsutil.CopyFile(path, dst, 0o644); err != nil {
		return fmt.Errorf("copy %s to %s: %w", filepath.Base(path), filepath.Base(dst), err)
	}
	return nil
}

// Open opens an existing log, closing the current one. A .dxn or .dxl log
// is first copied to an .opl file of the same name in the same folder,
// and that copy is opened, so the original stays unchanged; an .opl made
// from it earlier is opened rather than overwritten.
func (m *Manager) Open(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.noDataLocked(); err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	path, err := OwnCopy(path)
	if err != nil {
		return err
	}
	s, err := OpenLog(m.data, path)
	if err != nil {
		return err
	}
	return m.attachLocked(s)
}

// Create makes a new log for a contest and opens it. It refuses to
// overwrite an existing file.
func (m *Manager) Create(path, contestID string, st scoring.Station) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.noDataLocked(); err != nil {
		return err
	}
	if path == "" {
		path = m.defaultLogPathLocked(contestID)
	}
	path = LogPath(path)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; open it instead", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	s, err := NewLog(m.data, path, contestID, st)
	if err != nil {
		return err
	}
	return m.attachLocked(s)
}

// attachLocked makes s the open log and starts its station.
func (m *Manager) attachLocked(s *Session) error {
	m.closeLocked()
	s.SetOperator(s.Station().Call)
	s.ReadOnly = m.cfg.ReadOnly
	m.session, m.station = s, startStation(s, m.cfg, m.lookupStoreLocked())
	path := s.Store.Path()
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	m.cfg.LastLog = path
	m.cfg.AddRecent(path)
	if call := s.Station().Call; call != "" {
		m.cfg.LastCall = call
	}
	return config.Save(m.SettingsPath, m.cfg)
}

// LastCall is the station callsign of the last log opened or made, for
// a new log. Settings from before it was kept fall back to the header of
// the most recent log.
func (m *Manager) LastCall() string {
	m.mu.Lock()
	call, recent := m.cfg.LastCall, m.cfg.RecentLogs
	m.mu.Unlock()
	if call != "" || len(recent) == 0 {
		return call
	}
	path := recent[0]
	if IsForeignLog(path) {
		path = LogPath(path)
	}
	if _, err := os.Stat(path); err != nil {
		return "" // never create a file just to read it
	}
	st, err := logstore.Open(path)
	if err != nil {
		return ""
	}
	defer st.Close()
	h, err := st.Header()
	if err != nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(h[logstore.HdrCallsign]))
}

// Reload rereads the reference data (contest definitions, country files,
// databases) and reopens the current log (the RELOAD command).
func (m *Manager) Reload() error {
	m.mu.Lock()
	if m.session == nil {
		m.mu.Unlock()
		return errors.New("no log is open")
	}
	path := m.session.Store.Path()
	m.closeLocked()
	m.loadData()
	m.mu.Unlock()
	return m.Open(path)
}

// CloseLog closes the open log; the next start shows the log chooser.
func (m *Manager) CloseLog() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeLocked()
	m.cfg.LastLog = ""
	return config.Save(m.SettingsPath, m.cfg)
}

// Close shuts the station and log down, keeping LastLog for the next start.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeLocked()
	if m.answers != nil {
		m.answers.Close()
		m.answers = nil
	}
}

// LookupCacheName is the file, next to the settings, that keeps QRZ.com /
// HamQTH answers for all logs.
const LookupCacheName = "lookup-cache.db"

// SolarCacheName is the last solar-terrestrial data answer, beside the
// settings file.
const SolarCacheName = "solar.xml"

// Solar is the solar-terrestrial data feed (the Solar data window),
// shared by all logs. It asks the service only when a window asks for a
// reading, at most hourly, and keeps the last answer in SolarCacheName.
func (m *Manager) Solar() *solar.Feed {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.solar == nil {
		m.solar = &solar.Feed{
			UserAgent: export.UserAgent,
			CachePath: filepath.Join(filepath.Dir(m.SettingsPath), SolarCacheName),
		}
	}
	return m.solar
}

// lookupStoreLocked opens the lookup answer file on first use. Without
// it (unwritable folder) answers are kept in memory for this run.
func (m *Manager) lookupStoreLocked() *lookup.Store {
	if m.answers == nil {
		path := filepath.Join(filepath.Dir(m.SettingsPath), LookupCacheName)
		s, err := lookup.OpenStore(path)
		if err != nil {
			log.Printf("lookup cache %s: %v", path, err)
			s = lookup.NewMemoryStore()
		}
		m.answers = s
	}
	return m.answers
}

func (m *Manager) closeLocked() {
	if m.station != nil {
		m.station.Close()
	}
	if m.session != nil {
		m.session.Close()
	}
	m.session, m.station = nil, nil
}

// SetSettings saves new settings, reloads the reference data when its
// folder changed and restarts the station of the open log so hardware and
// service changes take effect. The log-tracking fields are kept.
func (m *Manager) SetSettings(cfg config.Settings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg.LastLog, cfg.RecentLogs, cfg.LastCall = m.cfg.LastLog, m.cfg.RecentLogs, m.cfg.LastCall
	dataChanged := cfg.DataDir != m.cfg.DataDir || m.data == nil
	m.cfg = cfg
	saveErr := config.Save(m.SettingsPath, cfg)
	if saveErr != nil && !errors.Is(saveErr, config.ErrSecretNotStored) {
		return saveErr
	}
	if dataChanged {
		m.loadData() // the open session keeps the data it was opened with
	}
	if m.session != nil {
		recording := m.station.Recorder != nil && m.station.RecorderState().Recording
		m.station.Close()
		m.session.ReadOnly = cfg.ReadOnly
		m.station = startStation(m.session, cfg, m.lookupStoreLocked())
		if recording { // a settings change does not end a recording; it goes on in a new file
			if err := m.station.Recorder.Start(); err != nil {
				m.session.Events.Publish(EventWarning, "recorder: "+err.Error())
			}
		}
	}
	return saveErr // nil, or a password the keychain did not take
}

// UpdateSettings changes and saves settings that take effect without
// restarting the station, such as Enter Sends Message.
func (m *Manager) UpdateSettings(change func(*config.Settings)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.cfg)
	return config.Save(m.SettingsPath, m.cfg)
}

// SetSpotFilter saves the mode groups (cluster.Modes) the band map
// leaves out and applies them to the open log's band map at once. A
// station on a network server is not filtered: the server's spot
// filter decides its spots.
func (m *Manager) SetSpotFilter(hide []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg.Cluster.HideModes = cluster.CleanModes(hide)
	if m.station != nil && m.station.Net == nil {
		m.station.BandMap.SetFilter(m.cfg.Cluster.HideModes)
	}
	return config.Save(m.SettingsPath, m.cfg)
}

// SetBandMapSort saves the band map's order.
func (m *Manager) SetBandMapSort(order cluster.SortBy) error {
	return m.UpdateSettings(func(s *config.Settings) { s.Cluster.Sort = order.String() })
}

// BandMapSort is the band map's order from the settings.
func (m *Manager) BandMapSort() cluster.SortBy {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cluster.ParseSort(m.cfg.Cluster.Sort)
}

// Recent returns the recent logs that still exist.
func (m *Manager) Recent() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, p := range m.cfg.RecentLogs {
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// LogDir is where new logs go by default: the log_dir setting, else
// Documents/OpenLog in the home directory.
func (m *Manager) LogDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.logDirLocked()
}

func (m *Manager) logDirLocked() string {
	if m.cfg.LogDir != "" {
		return m.cfg.LogDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Documents", "OpenLog")
}

// DefaultLogPath proposes an unused file name for a new contest log,
// e.g. CQWW-2026.opl, CQWW-2026-2.opl.
func (m *Manager) DefaultLogPath(contestID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.defaultLogPathLocked(contestID)
}

func (m *Manager) defaultLogPathLocked(contestID string) string {
	base := fmt.Sprintf("%s-%d", contestID, time.Now().UTC().Year())
	dir := m.logDirLocked()
	path := filepath.Join(dir, base+LogExt)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, LogExt))
	}
}
