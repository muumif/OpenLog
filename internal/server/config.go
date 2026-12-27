// Package server is the OpenLog network server: it owns the master log
// of a multi-op station, keeps every station's copy in step, connects
// to DX clusters and passes their spots on, and keeps the network chat.
// Its front ends (cmd/openlog-server with a web admin page,
// cmd/openlog-server-desktop) only present it.
package server

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/secret"
)

// ClusterConfig is one DX cluster node the server connects to.
type ClusterConfig struct {
	Node      string `json:"node"`       // a cluster.Nodes name or host:port
	LoginCall string `json:"login_call"` // "" is the log's callsign
	Enabled   bool   `json:"enabled"`
}

// Config is the server's configuration, server.json beside the
// stations' settings.json. The password is kept in the system
// credential store, or in the file only where there is none.
type Config struct {
	Name      string `json:"name"`       // shown to the stations
	Log       string `json:"log"`        // the master log (.opl)
	Listen    string `json:"listen"`     // TCP address, e.g. ":9888"
	Discovery bool   `json:"discovery"`  // answer LAN discovery probes
	AutoStart bool   `json:"auto_start"` // serve as soon as the program starts
	// Password, when set, is needed to join. Kept out of the file when
	// the credential store takes it.
	Password   string          `json:"password,omitempty"`
	Clusters   []ClusterConfig `json:"clusters"`
	SpotAgeMin int             `json:"spot_age_min"`
	// HideSpotModes are the mode groups (cluster.Modes) whose spots the
	// server does not pass on; empty passes every spot.
	HideSpotModes []string `json:"hide_spot_modes,omitempty"`
	// RadioFrom pairs stations: each key is a station with no radio of its
	// own that follows the frequency and mode of the station it maps to.
	RadioFrom map[string]string `json:"radio_from,omitempty"`
	LiveScore struct {
		Enabled     bool   `json:"enabled"`
		URL         string `json:"url"`
		IntervalMin int    `json:"interval_min"`
	} `json:"livescore"`
	AutoBackup struct {
		Enabled     bool   `json:"enabled"`
		IntervalMin int    `json:"interval_min"`
		Dir         string `json:"dir"`
	} `json:"auto_backup"`
	AdminAddr string `json:"admin_addr"` // web admin page (headless server)
	DataDir   string `json:"data_dir"`   // reference data; "" is data/ beside the config
	LogDir    string `json:"log_dir"`    // where new logs go; "" is Documents/OpenLog Server
	// CheckUpdates asks GitHub at start whether a newer OpenLog is out.
	CheckUpdates bool `json:"check_updates"`
}

// DefaultConfig is the configuration of a new server.
func DefaultConfig() Config {
	c := Config{Listen: ":9888", Discovery: true, SpotAgeMin: 60, AdminAddr: "127.0.0.1:8074", CheckUpdates: true}
	if h, err := os.Hostname(); err == nil {
		c.Name = h
	}
	c.LiveScore.IntervalMin = 5
	c.AutoBackup.IntervalMin = 10
	c.Clusters = []ClusterConfig{}
	return c
}

// DefaultConfigPath is server.json in OpenLog's settings folder.
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "openlog", "server.json"), nil
}

// Secrets is where the server password is kept (in memory in tests).
var Secrets = secret.System()

const passwordAccount = "server-password"

// LoadConfig reads the configuration, returning the defaults when the
// file is missing.
func LoadConfig(path string) (Config, error) {
	c, _, err := loadConfig(path)
	return c, err
}

// loadConfig is LoadConfig; inFile reports that the password stays in the
// file, because the credential store does not take it.
func loadConfig(path string) (c Config, inFile bool, err error) {
	c = DefaultConfig()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, false, err
	}
	if c.Password != "" {
		// Written where no credential store was available, or by hand:
		// move it there when there is one now.
		if Secrets.Set(passwordAccount, c.Password) != nil {
			return c, true, nil
		}
		writeConfig(path, c, false)
		return c, false, nil
	}
	pw, err := Secrets.Get(passwordAccount)
	if err != nil && !errors.Is(err, secret.ErrNotFound) {
		log.Printf("server password: %v", err)
	}
	c.Password = pw
	return c, false, nil
}

// storePassword puts the password in the credential store; inFile reports
// that the store refused it, so it goes in the configuration file. The
// store may wait for the operator to unlock it: never call this with the
// server's lock held.
func storePassword(path, password string) (inFile bool) {
	if password == "" {
		Secrets.Delete(passwordAccount)
	} else if err := Secrets.Set(passwordAccount, password); err != nil {
		log.Printf("server password kept in %s: the credential store is not available: %v", path, err)
		return true
	}
	return false
}

func writeConfig(path string, c Config, withPassword bool) error {
	if !withPassword {
		c.Password = ""
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(path, b, 0o600)
}

// ListenPort is the TCP port of a listen address (DefaultPort if none).
func ListenPort(addr string) int {
	_, p, err := splitHostPort(addr)
	if err != nil || p == 0 {
		return network.DefaultPort
	}
	return p
}
