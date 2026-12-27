package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/secret"
)

// networkAccount is the credential store account of a server's password,
// per server log.
func networkAccount(epoch string) string { return "network:" + epoch }

// netPasswords keeps the passwords given to Join for this run, in case
// the credential store would not take them.
var (
	netPasswordsMu sync.Mutex
	netPasswords   = map[string]string{}
)

// NetworkPassword is the password of the server whose log is epoch, or "".
func NetworkPassword(epoch string) string {
	netPasswordsMu.Lock()
	pw, ok := netPasswords[epoch]
	netPasswordsMu.Unlock()
	if ok {
		return pw
	}
	pw, err := config.Secrets.Get(networkAccount(epoch))
	if err != nil && !errors.Is(err, secret.ErrNotFound) {
		log.Printf("network password: %v", err)
	}
	return pw
}

var notIDChars = regexp.MustCompile(`[^A-Z0-9_]+`)

// DefaultStationID makes a station ID from the computer's name.
func DefaultStationID() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	id := strings.Trim(notIDChars.ReplaceAllString(strings.ToUpper(h), "_"), "_")
	if len(id) > 20 {
		id = id[:20]
	}
	if !network.ValidStationID(id) {
		id = "STN1"
	}
	return id
}

// StationID is this computer's network station ID: the setting, or one
// made from the computer's name (saved on the first Join).
func (m *Manager) StationID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stationIDLocked()
}

func (m *Manager) stationIDLocked() string {
	if id := strings.ToUpper(strings.TrimSpace(m.cfg.Network.StationID)); id != "" {
		return id
	}
	return DefaultStationID()
}

// MirrorPath is where a station keeps its copy of a server's log: in the
// network folder of the log folder, named after the server's log and
// its epoch, so joining the same server log again reuses the copy.
func MirrorPath(logDir string, si network.ServerInfo) string {
	name := strings.Trim(notIDChars.ReplaceAllString(strings.ToUpper(si.LogName), "_"), "_")
	if name == "" {
		name = "NETWORK"
	}
	epoch := si.Epoch
	if len(epoch) > 8 {
		epoch = epoch[:8]
	}
	return filepath.Join(logDir, "network", name+"-"+epoch+LogExt)
}

// Join connects to a network server, opens this station's copy of the
// server's log (created on the first join) and starts the link, which
// then keeps the copy in step. network.ErrPasswordNeeded and
// *network.RejectError tell the UI to ask for a password.
func (m *Manager) Join(ctx context.Context, addr, password string) error {
	addr = network.WithPort(strings.TrimSpace(addr))
	m.mu.Lock()
	id := m.stationIDLocked()
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, w, err := network.Dial(ctx, addr, network.Hello{Station: id, Password: password})
	if err != nil {
		return err
	}
	c.Close() // the station's link connects again and stays connected
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return fmt.Errorf("%w: %v", ErrNoData, m.dataErr)
	}
	path := MirrorPath(m.logDirLocked(), *w.Server)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	ss, err := loadSyncState(SyncPath(path))
	if err != nil {
		ss = syncState{Revs: map[string]int64{}, Pending: map[string]string{}, Client: newClientID()}
	}
	ss.Addr, ss.Name, ss.Epoch = addr, w.Server.Name, w.Server.Epoch
	if m.station != nil && m.station.Net != nil && m.station.Net.syncPath == SyncPath(path) {
		// This copy is open now: its link writes the sync state once more
		// when it is closed below, so it has to know the address.
		m.station.Net.setAddr(addr)
	} else if err := saveSyncState(SyncPath(path), ss); err != nil {
		return err
	}
	netPasswordsMu.Lock()
	netPasswords[ss.Epoch] = password
	netPasswordsMu.Unlock()
	if password != "" {
		if err := config.Secrets.Set(networkAccount(ss.Epoch), password); err != nil {
			log.Printf("network password not saved: %v", err)
		}
	}
	s, err := NewMirrorLog(m.data, path, w.Header)
	if err != nil {
		return err
	}
	m.cfg.Network.StationID = id
	m.cfg.Network.LastServer = addr
	return m.attachLocked(s)
}
