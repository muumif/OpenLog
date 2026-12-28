package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/livescore"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// Event types published on Server.Events for the front ends.
const (
	EventStatus      = "status"       // serving started or stopped, log opened (Data: Status)
	EventStations    = "stations"     // a station joined, left or reported (Data: []network.StationInfo)
	EventChat        = "chat"         // a chat line (Data: network.ChatMsg)
	EventLog         = "log"          // the log changed (Data: network.Change)
	EventClusterLine = "cluster_line" // a line from a cluster node (Data: ClusterLine)
	EventClusters    = "clusters"     // a cluster connection changed (Data: []ClusterStatus)
	EventWarning     = "warning"      // a problem worth showing (Data: string)
)

// ServerStation is the name the server's own chat lines carry.
const ServerStation = "SERVER"

// Status is the server's state for the front ends.
type Status struct {
	Running  bool    `json:"running"`
	Listen   string  `json:"listen"`
	Log      string  `json:"log"`
	Contest  string  `json:"contest"`
	Call     string  `json:"call"`
	Epoch    string  `json:"epoch"`
	QSOs     int     `json:"qsos"`
	Score    float64 `json:"score"`
	Stations int     `json:"stations"` // connected
	Seq      int64   `json:"seq"`
	Auth     bool    `json:"auth"`
	Err      string  `json:"error,omitempty"`
}

// Server is the network server. Its methods are safe for concurrent use.
type Server struct {
	// Events tells front ends what changed (Event* types).
	Events app.Bus

	cfgPath string
	data    *app.Data
	opening sync.Mutex // one log is opened at a time

	// saving orders the writes of the configuration. It is taken before
	// mu, never while holding it: the credential store can be slow.
	saving   sync.Mutex
	pwInFile bool // the credential store does not take the password

	// mu guards everything below. Each accepted change gets its seq,
	// is stored and is queued to every station while mu is held, so
	// every station sees changes in seq order.
	mu       sync.Mutex
	cfg      Config
	ses      *app.Session
	jr       *journal
	unlock   func() // frees the log's lock file (LockExt)
	chat     *chatLog
	clients  map[*client]bool
	known    map[string]network.StationInfo // every station seen, by ID
	clientOf map[string]string              // station ID → its Hello.Client
	ln       net.Listener
	udp      net.PacketConn
	running  bool
	lastErr  string
	// storeErr is why the last change could not be saved; until
	// storeRetry others are refused at once, without waiting for the
	// log file while mu is held.
	storeErr   error
	storeRetry time.Time
	ctx        context.Context // while a log is open
	cancel     context.CancelFunc
	clusters   *clusterSet
	// clusterStates is what the stations were last told of the cluster
	// connections (clusterSet.changed), under mu.
	clusterStates []network.ClusterState
	numbers       map[string]int // serial numbers handed out, by Session.SerialKey
	digests       int            // full digests answered (repairs; tests check resume avoids them)

	part int // changes per catch-up message (catchUpPart; tests change it)

	// updates is the update check (its own lock).
	updates updates

	// discoveryAddr is where discovery probes are answered (tests
	// change it from the standard UDP port).
	discoveryAddr string
}

// client is one connected station.
type client struct {
	c    *network.Conn
	id   string
	inst string // Hello.Client: the station's copy, kept across ID changes
	addr string
	live bool // caught up: receives every change
	info network.StationInfo
	// typed is the call being typed at the station, which its partners
	// see (network.Partners).
	typed string
}

// New makes a server with the configuration in cfgPath and the
// reference data (contest definitions, country files).
func New(cfgPath string, data *app.Data) (*Server, error) {
	cfg, inFile, err := loadConfig(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cfgPath, err)
	}
	s := &Server{cfgPath: cfgPath, data: data, cfg: cfg, pwInFile: inFile, part: catchUpPart, clients: map[*client]bool{}, known: map[string]network.StationInfo{},
		clientOf: map[string]string{}, discoveryAddr: fmt.Sprintf(":%d", network.DiscoveryPort)}
	s.clusters = newClusterSet(s)
	s.clusters.loadSpots(s.spotsPath())
	return s, nil
}

// spotsPath is the file that keeps the recent spots over a restart.
func (s *Server) spotsPath() string { return filepath.Join(filepath.Dir(s.cfgPath), SpotsFile) }

// Data is the reference data the server was made with.
func (s *Server) Data() *app.Data { return s.data }

// Config returns the configuration.
func (s *Server) Config() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetConfig saves a new configuration. A running server is restarted
// when its address or password changed; clusters are reconnected to
// match.
func (s *Server) SetConfig(c Config) error {
	c.HideSpotModes = cluster.CleanModes(c.HideSpotModes)
	pairs, err := cleanPairs(c.RadioFrom)
	if err != nil {
		return err
	}
	c.RadioFrom = pairs
	s.saving.Lock()
	s.mu.Lock()
	old := s.cfg
	c.Log = old.Log // OpenLog / CreateLog change it
	s.cfg = c
	running := s.running
	s.mu.Unlock()
	if c.Password != old.Password {
		s.pwInFile = storePassword(s.cfgPath, c.Password)
	}
	err = writeConfig(s.cfgPath, c, s.pwInFile)
	s.saving.Unlock()
	if err != nil {
		return err
	}
	if !maps.Equal(old.RadioFrom, c.RadioFrom) {
		s.stationsChanged()
	}
	if running && (old.Listen != c.Listen || old.Password != c.Password || old.Discovery != c.Discovery) {
		s.Stop()
		if err := s.Start(); err != nil {
			return err
		}
	}
	s.clusters.sync()
	return nil
}

// LogDir is where new logs go by default.
func (s *Server) LogDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.LogDir != "" {
		return s.cfg.LogDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Documents", "OpenLog Server")
}

// ownCopy is the master log to open for path: a .dxn or .dxl log is
// served from a copy (app.OwnCopy). Earlier versions served, and wrote,
// the .dxn itself. Its journal and chat then go with the copy, so the
// stations' copies still follow it, and an .opl of the same name that
// was there before is another log: the copy gets a name of its own.
func ownCopy(path string) (string, error) {
	if _, err := os.Stat(path + JournalExt); err != nil || !app.IsForeignLog(path) {
		return app.OwnCopy(path)
	}
	opl := app.LogPath(path)
	if _, err := os.Stat(opl); err == nil {
		if _, err := os.Stat(opl + JournalExt); err != nil {
			opl = strings.TrimSuffix(opl, app.LogExt) + "-server" + app.LogExt
		}
	}
	// The log comes last: once it exists nothing is copied again.
	if _, err := os.Stat(opl); errors.Is(err, os.ErrNotExist) {
		for _, ext := range []string{JournalExt, ChatExt} {
			if err := fsutil.CopyFile(path+ext, opl+ext, 0o644); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
	return opl, app.CopyLog(path, opl)
}

// OpenLog makes path the master log; a .dxn or .dxl log is copied first
// (ownCopy). Stations connected to the previous log are disconnected.
func (s *Server) OpenLog(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	path, err := ownCopy(path)
	if err != nil {
		return err
	}
	return s.attach(path, func() (*app.Session, error) { return app.OpenLog(s.data, path) })
}

// CreateLog makes a new master log for a contest and opens it.
func (s *Server) CreateLog(path, contestID string, st scoring.Station) error {
	path = app.LogPath(path)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; open it instead", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return s.attach(path, func() (*app.Session, error) { return app.NewLog(s.data, path, contestID, st) })
}

// LockExt is the suffix of the file that a server locks while it has the
// master log open. A second server on the same log would number the
// changes on its own, and the stations' copies would drift apart.
const LockExt = ".lock"

func (s *Server) attach(path string, open func() (*app.Session, error)) error {
	if s.data == nil {
		return errors.New("reference data not loaded")
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	wasRunning := s.isRunning()
	// The new log is opened before the one being served is closed: when
	// it cannot be, the stations carry on with the old one. Only the same
	// file again has to be closed first.
	reopen := s.serves(path)
	if reopen {
		s.Stop()
		s.closeLog()
	}
	unlock, err := fsutil.Lock(path + LockExt)
	if errors.Is(err, fsutil.ErrLocked) {
		return fmt.Errorf("%s is open in another OpenLog server", path)
	}
	if err != nil {
		return fmt.Errorf("locking the log: %w", err)
	}
	defer func() {
		if unlock != nil {
			unlock() // not opened
		}
	}()
	ses, err := open()
	if err != nil {
		return err
	}
	if err := ses.AssignGUIDs(); err != nil {
		ses.Close()
		return err
	}
	jr, toDelete, err := openJournal(path+JournalExt, ses.GUIDs())
	if err != nil {
		ses.Close()
		return err
	}
	if len(toDelete) > 0 {
		if err := ses.ApplyRemote(nil, toDelete); err != nil {
			log.Printf("finishing journalled deletes: %v", err)
		}
	}
	chat, err := openChat(path + ChatExt)
	if err != nil {
		jr.close()
		ses.Close()
		return err
	}
	ses.SetOperator(ses.Station().Call)
	ctx, cancel := context.WithCancel(context.Background())
	if !reopen {
		s.Stop()
		s.closeLog()
	}
	s.mu.Lock()
	s.ses, s.jr, s.chat, s.ctx, s.cancel = ses, jr, chat, ctx, cancel
	s.unlock, unlock = unlock, nil
	s.numbers = nil
	s.cfg.Log = path
	s.mu.Unlock()
	s.saving.Lock()
	err = writeConfig(s.cfgPath, s.Config(), s.pwInFile)
	s.saving.Unlock()
	if err != nil {
		log.Printf("saving %s: %v", s.cfgPath, err)
	}
	go s.housekeeping(ctx)
	s.clusters.sync()
	s.publishStatus()
	if wasRunning {
		return s.Start()
	}
	return nil
}

// serves reports whether path is the open master log.
func (s *Server) serves(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ses == nil {
		return false
	}
	a, err := os.Stat(path)
	if err != nil {
		return false
	}
	b, err := os.Stat(s.ses.Store.Path())
	return err == nil && os.SameFile(a, b)
}

// closeLog closes the master log, if one is open.
func (s *Server) closeLog() {
	s.clusters.closeAll()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ses == nil {
		return
	}
	s.cancel()
	s.jr.close()
	s.chat.close()
	s.ses.Close()
	s.unlock()
	s.ses, s.jr, s.chat, s.unlock = nil, nil, nil, nil
}

// Session is the master log, or nil.
func (s *Server) Session() *app.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ses
}

func (s *Server) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Start begins serving the open log on the configured address.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	if s.ses == nil {
		return errors.New("open or create a log first")
	}
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		s.lastErr = err.Error()
		go s.publishStatus()
		return err
	}
	s.ln, s.running, s.lastErr = ln, true, ""
	if s.cfg.Discovery {
		if pc, err := net.ListenPacket("udp4", s.discoveryAddr); err != nil {
			msg := fmt.Sprintf("LAN discovery is off (%v): stations connect by address", err)
			log.Print(msg)
			go s.Events.Publish(EventWarning, msg)
		} else {
			s.udp = pc
			go network.ServeDiscovery(pc, s.discoveryInfo)
		}
	}
	go s.accept(ln)
	go s.publishStatus()
	return nil
}

// Stop stops serving and disconnects every station. The log stays open.
func (s *Server) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	s.ln.Close()
	if s.udp != nil {
		s.udp.Close()
		s.udp = nil
	}
	// Forgotten here, not when their connections end: messages of theirs
	// that are still being read belong to this log, not to the one that is
	// opened next (or to none).
	for c := range s.clients {
		c.c.Close()
		s.forgetLocked(c)
	}
	list := s.stationsLocked()
	s.mu.Unlock()
	s.Events.Publish(EventStations, list)
	s.publishStatus()
}

// Close stops serving and closes the log.
func (s *Server) Close() {
	s.Stop()
	s.closeLog()
	s.clusters.saveSpots(s.spotsPath())
}

// Addr is the address the server listens on, or nil.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil
	}
	return s.ln.Addr()
}

// Status is the server's state.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Running: s.running, Listen: s.cfg.Listen, Log: s.cfg.Log, Auth: s.cfg.Password != "", Err: s.lastErr}
	if s.ses != nil {
		st.Contest, st.Call = s.ses.Def.Name(), s.ses.Station().Call
		st.Epoch, st.Seq = s.jr.epoch, s.jr.seq
		sum := s.ses.Summary()
		st.QSOs, st.Score = sum.Total.QSOs, sum.Score
	}
	st.Stations = len(s.clients)
	if s.running {
		st.Listen = s.ln.Addr().String()
	}
	return st
}

func (s *Server) publishStatus() { s.Events.Publish(EventStatus, s.Status()) }

// discoveryInfo answers a discovery probe.
func (s *Server) discoveryInfo() network.ServerInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.infoLocked()
}

func (s *Server) infoLocked() network.ServerInfo {
	si := network.ServerInfo{Proto: network.Proto, Name: s.cfg.Name, Auth: s.cfg.Password != "", Port: ListenPort(s.cfg.Listen)}
	if s.ln != nil {
		if a, ok := s.ln.Addr().(*net.TCPAddr); ok {
			si.Port = a.Port
		}
	}
	if s.ses != nil {
		si.Epoch, si.Contest = s.jr.epoch, s.ses.Def.Name()
		si.LogName = strings.TrimSuffix(filepath.Base(s.cfg.Log), filepath.Ext(s.cfg.Log))
		si.QSOs = len(s.jr.revs)
		for _, r := range s.jr.revs {
			if r.Del {
				si.QSOs--
			}
		}
	}
	si.Stations = len(s.clients)
	return si
}

func (s *Server) accept(ln net.Listener) {
	const first, longest = 5 * time.Millisecond, time.Second
	wait := first
	for {
		nc, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return // Stop
		}
		if err != nil { // e.g. too many open files: it may pass
			if wait == first {
				msg := "stations cannot connect just now, trying again: " + err.Error()
				log.Print(msg)
				s.Events.Publish(EventWarning, msg)
			}
			time.Sleep(wait)
			wait = min(2*wait, longest)
			continue
		}
		wait = first
		go s.serveConn(network.NewConn(nc))
	}
}

// serveConn runs one station's connection.
func (s *Server) serveConn(c *network.Conn) {
	defer c.Close()
	cl, err := s.handshake(c)
	if err != nil {
		log.Printf("network: %s: %v", c.RemoteAddr(), err)
		return
	}
	defer s.drop(cl)
	in := make(chan network.Message, maxBatch)
	go func() {
		defer close(in)
		for {
			m, err := c.Read(network.DeadAfter)
			if err != nil {
				return
			}
			in <- m // read below until in is closed
		}
	}()
	for m := range in {
		// What has arrived meanwhile is taken along: changes that wait
		// (an upload) are stored together.
		batch := []network.Message{m}
		for len(batch) < maxBatch && len(in) > 0 {
			batch = append(batch, <-in)
		}
		s.handleAll(cl, batch)
	}
}

// maxBatch is how many changes of a station are stored together: enough
// to upload a log quickly, while the others' changes do not wait long.
const maxBatch = 100

// handleAll processes messages from a station in order. Changes that
// follow each other are stored together, unless they are of the same QSO:
// the later one is checked against the result of the earlier.
func (s *Server) handleAll(cl *client, ms []network.Message) {
	var changes []network.Message
	guids := map[string]bool{}
	flush := func() {
		if len(changes) > 0 {
			s.change(cl, changes)
			changes = nil
			clear(guids)
		}
	}
	for _, m := range ms {
		if m.Kind != network.KindPut && m.Kind != network.KindDel {
			flush()
			s.handle(cl, m)
			continue
		}
		if m.Kind == network.KindPut {
			if m.QSO == nil || (m.GUID != "" && m.GUID != m.QSO.GUID) {
				continue
			}
			m.GUID = m.QSO.GUID
		}
		if m.GUID == "" {
			continue
		}
		if guids[m.GUID] {
			flush()
		}
		guids[m.GUID] = true
		changes = append(changes, m)
	}
	flush()
}

func (s *Server) handshake(c *network.Conn) (*client, error) {
	nonce := network.NewNonce()
	s.mu.Lock()
	auth, pw := s.cfg.Password != "", s.cfg.Password
	info := s.infoLocked()
	s.mu.Unlock()
	c.Send(network.Message{Kind: network.KindChallenge, Proto: network.Proto, Nonce: nonce, Auth: auth, Server: &info})
	m, err := c.Read(network.HandshakeTimeout)
	if err != nil {
		return nil, err
	}
	reject := func(reason string) (*client, error) {
		c.Send(network.Message{Kind: network.KindReject, Reason: reason})
		time.Sleep(50 * time.Millisecond) // let the reason go out before closing
		return nil, errors.New(reason)
	}
	id := strings.ToUpper(m.Station)
	switch {
	case m.Kind != network.KindHello:
		return nil, fmt.Errorf("expected hello, got %q", m.Kind)
	case m.Proto != network.Proto:
		return reject(network.ReasonProto)
	case !network.ValidStationID(id):
		return reject(network.ReasonBadID)
	case auth && !network.CheckMAC(pw, nonce, m.Station, m.MAC):
		return reject(network.ReasonPassword)
	}
	host := hostOf(c.RemoteAddr())
	s.mu.Lock()
	if !s.running {
		// Closed without a reject: a station that is refused stops
		// trying, and the server may only be restarting.
		s.mu.Unlock()
		return nil, errors.New("the server was stopped")
	}
	if s.cfg.Password != pw {
		s.mu.Unlock()
		return nil, errors.New("the password was changed while the station connected")
	}
	if s.ses == nil {
		s.mu.Unlock()
		return reject(network.ReasonNoLog)
	}
	inst := m.Client
	// sameStation: o is this station's earlier link (it reconnects
	// before the old one timed out). Without client IDs, the address
	// decides.
	sameStation := func(o *client) bool {
		if inst != "" && o.inst != "" {
			return o.inst == inst
		}
		return o.addr == host
	}
	for o := range s.clients {
		switch {
		case o.id == id && !sameStation(o):
			s.mu.Unlock()
			return reject(network.ReasonStationID)
		case o.id == id, inst != "" && o.inst == inst:
			o.c.Close() // replaced by this link; drop() then leaves it alone
			delete(s.clients, o)
		}
	}
	// A station whose ID changed is listed under its new ID only.
	if inst != "" {
		for oid, oinst := range s.clientOf {
			if oinst == inst && oid != id {
				delete(s.known, oid)
				delete(s.clientOf, oid)
			}
		}
		s.clientOf[id] = inst
	}
	cl := &client{c: c, id: id, inst: inst, addr: host}
	cl.info = s.known[id]
	cl.info.ID, cl.info.Addr, cl.info.Online, cl.info.Seen = id, host, true, time.Now().UTC()
	if m.Operator != "" {
		cl.info.Operator = m.Operator
	}
	s.known[id] = cl.info
	s.clients[cl] = true
	info = s.infoLocked()
	w := network.Message{Kind: network.KindWelcome, Server: &info, Header: s.ses.Header(), Chat: s.chat.recentFor(id),
		Stations: s.stationsLocked(), Clusters: s.clusterStates}
	if w.Clusters == nil { // none told yet: none connected
		w.Clusters = []network.ClusterState{}
	}
	c.Send(w)
	partners := s.partnersLocked(id)
	for o := range s.clients { // what its partners are typing now
		if partners[o.id] && o.typed != "" {
			c.Send(network.Message{Kind: network.KindTyping, Station: o.id, Text: o.typed})
		}
	}
	s.mu.Unlock()
	s.stationsChanged()
	return cl, nil
}

func hostOf(a net.Addr) string {
	if ta, ok := a.(*net.TCPAddr); ok {
		return ta.IP.String()
	}
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return h
}

// drop forgets a disconnected station.
func (s *Server) drop(cl *client) {
	s.mu.Lock()
	if !s.clients[cl] {
		s.mu.Unlock()
		return // replaced by a newer connection of the same station
	}
	s.forgetLocked(cl)
	s.mu.Unlock()
	s.stationsChanged()
}

// forgetLocked takes a station off the connected ones. What it sent that
// is not handled yet is dropped (s.clients[cl] is checked under mu before
// any message is acted on); the station sends it again when it is back.
func (s *Server) forgetLocked(cl *client) {
	delete(s.clients, cl)
	in := s.known[cl.id]
	in.Online, in.TX = false, false
	s.known[cl.id] = in
}

// Stations lists every station seen, connected ones first.
func (s *Server) Stations() []network.StationInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stationsLocked()
}

func (s *Server) stationsLocked() []network.StationInfo {
	out := make([]network.StationInfo, 0, len(s.known))
	for _, in := range s.known {
		in.RadioFrom = s.cfg.RadioFrom[in.ID]
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// stationsChanged sends the station list to every station and the UI.
func (s *Server) stationsChanged() {
	s.mu.Lock()
	list := s.stationsLocked()
	m := network.Message{Kind: network.KindStations, Stations: list}
	for c := range s.clients {
		c.c.Send(m)
	}
	s.mu.Unlock()
	s.Events.Publish(EventStations, list)
	s.publishStatus()
}

// Chat is the recent network chat, oldest first.
func (s *Server) Chat() []network.ChatMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chat == nil {
		return nil
	}
	return s.chat.recent()
}

// SendChat sends a chat line from the server to all stations, or to one.
func (s *Server) SendChat(to, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return s.chatFrom(nil, network.ChatMsg{From: ServerStation, To: strings.ToUpper(strings.TrimSpace(to)), Text: text})
}

// chatFrom keeps a chat line of the station cl (nil: the server) and
// passes it on.
func (s *Server) chatFrom(cl *client, m network.ChatMsg) error {
	m.Time = time.Now().UTC()
	if r := []rune(m.Text); len(r) > maxChatText {
		m.Text = string(r[:maxChatText]) + "…"
	}
	s.mu.Lock()
	if s.chat == nil || (cl != nil && !s.clients[cl]) {
		s.mu.Unlock()
		return errors.New("no log is open")
	}
	err := s.chat.add(m)
	out := network.Message{Kind: network.KindChat, Chat: []network.ChatMsg{m}}
	for c := range s.clients {
		if m.To == "" || c.id == m.To || c.id == m.From {
			c.c.Send(out)
		}
	}
	s.mu.Unlock()
	s.Events.Publish(EventChat, m)
	return err
}

// handle processes one message from a station.
func (s *Server) handle(cl *client, m network.Message) {
	switch m.Kind {
	case network.KindPing:
		cl.c.Send(network.Message{Kind: network.KindPong})
	case network.KindResume:
		s.catchUp(cl, m, nil)
	case network.KindDigest:
		s.catchUp(cl, m, m.Revs)
	case network.KindPut, network.KindDel:
		s.handleAll(cl, []network.Message{m})
	case network.KindInfo:
		if m.Info != nil {
			s.mu.Lock()
			if !s.clients[cl] {
				s.mu.Unlock()
				return
			}
			in := *m.Info
			in.ID, in.Addr, in.Online, in.Seen = cl.id, cl.addr, true, time.Now().UTC()
			cl.info = in
			s.known[cl.id] = in
			s.mu.Unlock()
			s.stationsChanged()
		}
	case network.KindTyping:
		s.mu.Lock()
		if s.clients[cl] {
			cl.typed = cleanTyped(m.Text)
			out := network.Message{Kind: network.KindTyping, Station: cl.id, Text: cl.typed}
			partners := s.partnersLocked(cl.id)
			for o := range s.clients {
				if partners[o.id] {
					o.c.Send(out)
				}
			}
		}
		s.mu.Unlock()
	case network.KindChat:
		for _, c := range m.Chat {
			c.From = cl.id
			s.chatFrom(cl, c)
		}
	case network.KindSpot:
		if m.Spot != nil {
			s.clusters.stationSpot(cl.id, *m.Spot)
		}
	case network.KindClusterCmd:
		if err := s.clusters.command(m.Node, m.Text); err != nil {
			cl.c.Send(network.Message{Kind: network.KindClusterLine, Node: ServerStation, Text: err.Error()})
		}
	case network.KindNumberReq:
		s.number(cl, m)
	}
}

// wireLocked is the master log's version of a QSO.
func (s *Server) wireLocked(guid string) *network.WireQSO {
	q, ok := s.ses.QSOByGUID(guid)
	if !ok {
		return nil
	}
	return network.ToWire(&q)
}

// changeLocked is the change record of a QSO's current state.
func (s *Server) changeLocked(guid string) network.Change {
	r := s.jr.revs[guid]
	c := network.Change{Seq: r.Seq, By: r.By, GUID: guid, Del: r.Del}
	if !r.Del {
		c.QSO = s.wireLocked(guid)
		if c.QSO == nil {
			c.Del = true
		}
	}
	return c
}

// catchUpPart is how many changes go in one catch-up message. A longer
// catch-up takes several, as a message has a size limit (network.Conn).
const catchUpPart = 20000

// catchUp answers a resume (revs nil: changes after m.Seq) or a digest
// (revs: what the station holds) and makes the station live.
func (s *Server) catchUp(cl *client, m network.Message, revs []network.RevOf) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.clients[cl] {
		return
	}
	out := network.Message{Kind: network.KindCatchUp, Seq: s.jr.seq}
	if m.Kind == network.KindResume && m.Epoch == s.jr.epoch {
		for _, g := range s.jr.sorted(m.Seq) {
			out.Changes = append(out.Changes, s.changeLocked(g))
		}
	} else {
		s.digests++
		has := map[string]int64{}
		for _, r := range revs {
			has[r.GUID] = r.Rev
			if _, ok := s.jr.revs[r.GUID]; !ok {
				out.Want = append(out.Want, r.GUID)
			}
		}
		for _, g := range s.jr.sorted(0) {
			r := s.jr.revs[g]
			held, ok := has[g]
			if (r.Del && ok) || (!r.Del && (!ok || held < r.Seq)) {
				out.Changes = append(out.Changes, s.changeLocked(g))
			}
		}
	}
	if !cl.live {
		// The band map of a station that just connected starts with
		// the recent spots. Spots arriving from now on reach it live.
		out.Spots = s.clusters.recent(s.cfg)
	}
	// All parts are queued under mu, so no other change comes in between.
	for len(out.Changes) > s.part {
		cl.c.Send(network.Message{Kind: network.KindCatchUp, Changes: out.Changes[:s.part], More: true})
		out.Changes = out.Changes[s.part:]
	}
	cl.c.Send(out)
	if !cl.live {
		cl.live = true
		go s.publishStatus()
	}
}

// storePause is how long changes are refused at once after one could
// not be saved.
const storePause = time.Second

// acceptLocked applies changes of a station, each of another QSO: the log
// first, then the journal, then the acks to the station and the changes
// to everyone else, all under mu. When either cannot be written the
// station keeps the changes and sends them again (KindRefused). A change
// stored but not journalled is then stored once more, which changes
// nothing.
func (s *Server) acceptLocked(cl *client, ms []network.Message) error {
	refuse := func() error {
		for _, m := range ms {
			cl.c.Send(network.Message{Kind: network.KindRefused, GUID: m.GUID, Reason: s.storeErr.Error()})
		}
		return s.storeErr
	}
	if s.storeErr != nil && time.Now().Before(s.storeRetry) {
		return refuse()
	}
	var put []*qso.QSO
	var del []string
	entries := make([]journalLine, len(ms))
	for i, m := range ms {
		entries[i] = journalLine{GUID: m.GUID, rev: rev{By: cl.id, Del: m.Kind == network.KindDel}}
		if entries[i].Del {
			del = append(del, m.GUID)
		} else {
			put = append(put, m.QSO.QSO())
		}
	}
	err := s.ses.ApplyRemote(put, del)
	if err == nil {
		err = s.jr.add(entries)
	}
	if err != nil {
		s.storeErr = fmt.Errorf("a QSO from %s could not be saved, %s sends it again: %w", cl.id, cl.id, err)
		s.storeRetry = time.Now().Add(storePause)
		return refuse()
	}
	s.storeErr = nil
	changes := make([]network.Change, len(entries))
	for i, e := range entries {
		cl.c.Send(network.Message{Kind: network.KindAck, GUID: e.GUID, Rev: e.Seq, Seq: e.Seq})
		changes[i] = s.changeLocked(e.GUID)
		m := network.Message{Kind: network.KindChange, Change: &changes[i]}
		for c := range s.clients {
			if c != cl && c.live {
				c.c.Send(m)
			}
		}
	}
	go func() {
		for _, ch := range changes {
			s.Events.Publish(EventLog, ch)
		}
	}()
	return nil
}

func (s *Server) conflictLocked(cl *client, guid string) {
	ch := s.changeLocked(guid)
	cl.c.Send(network.Message{Kind: network.KindConflict, GUID: guid, Rev: ch.Seq, Change: &ch})
}

// change checks changes of a station (KindPut and KindDel, each of
// another QSO) against the revisions they are based on, and stores those
// that fit.
func (s *Server) change(cl *client, ms []network.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !cl.live || !s.clients[cl] {
		return
	}
	var accept []network.Message
	for _, m := range ms {
		g := m.GUID
		r, known := s.jr.revs[g]
		switch {
		case m.Kind == network.KindDel && (!known || r.Del):
			cl.c.Send(network.Message{Kind: network.KindAck, GUID: g, Rev: r.Seq}) // nothing to delete
		case m.Kind == network.KindPut && known && !r.Del && m.BaseRev != r.Seq && s.sameLocked(g, m.QSO):
			// Sent again, e.g. after the ack was lost: nothing new.
			// (Based on the current rev it is an edit that was stored but
			// not journalled, which the other stations have not seen.)
			cl.c.Send(network.Message{Kind: network.KindAck, GUID: g, Rev: r.Seq})
		case known && m.BaseRev != r.Seq:
			s.conflictLocked(cl, g) // changed (or deleted) since the station's copy
		default:
			accept = append(accept, m)
		}
	}
	if len(accept) == 0 {
		return
	}
	if err := s.acceptLocked(cl, accept); err != nil {
		s.warnLocked(err)
	}
}

// sameLocked reports whether the log holds a QSO just as w has it.
func (s *Server) sameLocked(guid string, w *network.WireQSO) bool {
	cur := s.wireLocked(guid)
	return cur != nil && cur.SameContact(w)
}

func (s *Server) warnLocked(err error) {
	msg := err.Error()
	log.Print(msg)
	s.lastErr = msg
	go s.Events.Publish(EventWarning, msg)
}

// broadcast sends a message to every live station except skip.
func (s *Server) broadcast(m network.Message, skip *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if c != skip && c.live {
			c.c.Send(m)
		}
	}
}

// clientByID finds a connected station.
func (s *Server) clientByID(id string) *client {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if c.id == id {
			return c
		}
	}
	return nil
}

// housekeeping posts the live score and makes backups while a log is open.
func (s *Server) housekeeping(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	lastBackup, lastScore := time.Now(), time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			s.mu.Lock()
			cfg, ses := s.cfg, s.ses
			s.mu.Unlock()
			if ses == nil {
				continue
			}
			s.clusters.refresh(now)
			if cfg.AutoBackup.Enabled && now.Sub(lastBackup) >= time.Duration(cfg.AutoBackup.IntervalMin)*time.Minute {
				dir := cfg.AutoBackup.Dir
				if dir == "" {
					dir = filepath.Dir(cfg.Log)
				}
				path, err := ses.AutoBackup(dir, backupTag)
				if err == nil && path != "" {
					err = pruneBackups(dir, ses.Store.Path())
				}
				if err != nil {
					s.Events.Publish(EventWarning, "backup: "+err.Error())
				}
				lastBackup = now
			}
			if cfg.LiveScore.Enabled && now.Sub(lastScore) >= time.Duration(cfg.LiveScore.IntervalMin)*time.Minute {
				url := cfg.LiveScore.URL
				if url == "" {
					url = livescore.DefaultURL
				}
				rep := ses.LiveScore(now)
				if err := livescore.Post(ctx, url, rep); err != nil {
					s.Events.Publish(EventWarning, "live score: "+err.Error())
				}
				lastScore = now
			}
		}
	}
}

// SetStation changes the log's station data and tells every station.
func (s *Server) SetStation(st scoring.Station) error {
	s.mu.Lock()
	ses := s.ses
	s.mu.Unlock()
	if ses == nil {
		return errors.New("no log is open")
	}
	if err := ses.SetStation(st); err != nil {
		return err
	}
	s.broadcast(network.Message{Kind: network.KindHeader, Header: ses.Header()}, nil)
	s.publishStatus()
	return nil
}

// QSOs returns a copy of the master log in id order.
func (s *Server) QSOs() []qso.QSO {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ses == nil {
		return nil
	}
	qs := s.ses.QSOs()
	out := make([]qso.QSO, len(qs))
	for i, q := range qs {
		out[i] = *q
	}
	return out
}

// NewLogForm is what the front ends ask for to create a master log.
type NewLogForm struct {
	Path      string `json:"path"` // "" proposes one (DefaultLogPath)
	Contest   string `json:"contest"`
	Call      string `json:"call"`
	Operators string `json:"operators"`
	Grid      string `json:"grid"`
	Exchange  string `json:"exchange"`
	Category  string `json:"category"`
	Power     string `json:"power"`
	Assisted  string `json:"assisted"`
	Band      string `json:"band"`
}

// Create makes a master log from the form and opens it.
func (s *Server) Create(f NewLogForm) error {
	up := func(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }
	if f.Contest == "" {
		return errors.New("choose a contest")
	}
	st := scoring.Station{Call: up(f.Call), Operators: up(f.Operators), Grid: up(f.Grid), Exchange: up(f.Exchange),
		Category: orDefault(f.Category, "MULTI-OP"), Power: orDefault(f.Power, "HIGH"),
		Assisted: orDefault(f.Assisted, "NON-ASSISTED"), Band: orDefault(f.Band, "ALL")}
	if st.Call == "" {
		return errors.New("enter the station's callsign")
	}
	path := strings.TrimSpace(f.Path)
	if path == "" {
		path = s.DefaultLogPath(f.Contest)
	}
	return s.CreateLog(path, f.Contest, st)
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

// DefaultLogPath proposes an unused file name for a contest's log in
// the log folder, e.g. CQWW-2026.opl.
func (s *Server) DefaultLogPath(contestID string) string {
	dir := s.LogDir()
	base := fmt.Sprintf("%s-%d", contestID, time.Now().UTC().Year())
	path := filepath.Join(dir, base+app.LogExt)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, app.LogExt))
	}
}

// Contest is a contest a log can be made for.
type Contest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	General bool   `json:"general,omitempty"` // a general log, not a contest
}

// Contests lists the contest definitions.
func (s *Server) Contests() []Contest {
	if s.data == nil {
		return nil
	}
	var out []Contest
	for _, d := range s.data.Contests.Definitions {
		out = append(out, Contest{ID: d.ID, Name: d.Name(), General: d.General()})
	}
	return out
}
