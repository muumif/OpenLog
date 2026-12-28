package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/network"
)

// Cluster connection states (ClusterStatus.State).
const (
	ClusterConnecting = "connecting"
	ClusterConnected  = "connected"
	ClusterWaiting    = "reconnecting"
	ClusterOff        = "off"
)

// ClusterStatus is one configured cluster node's connection.
type ClusterStatus struct {
	Node  string `json:"node"`
	State string `json:"state"`
	Err   string `json:"error,omitempty"`
	Spots int    `json:"spots"` // spots received since connecting
}

// ClusterLine is a line from a cluster node (EventClusterLine).
type ClusterLine struct {
	Node string    `json:"node"`
	Text string    `json:"text"`
	Time time.Time `json:"time"`
}

// clusterLines is how many lines per node the server keeps for its UI.
const clusterLines = 300

// respot is how long a spot of the same call on the same band and
// frequency is not passed on again: the stations' band maps keep it.
const respot = 2 * time.Minute

// SpotReplay is how far back the spots go that a station gets when it
// connects (no further than the configured spot age), so its band map
// starts full instead of empty.
const SpotReplay = 30 * time.Minute

// SpotsFile is where the server keeps the spots of the last SpotReplay
// over a restart, beside its configuration.
const SpotsFile = "spots.json"

// clusterSet keeps the server's cluster connections, one per enabled
// node of the configuration, all at once. Their spots are merged: a call
// spotted on several nodes reaches the stations once.
type clusterSet struct {
	s *Server

	publish sync.Mutex // held by changed
	mu      sync.Mutex
	conns   map[string]*clusterConn // by ClusterConfig.Node
	sent    map[string]sentSpot     // band|call → last spot passed on
	dirty   bool                    // sent changed since it was saved
	lines   []ClusterLine
}

// sentSpot is a spot passed on to the stations, and when.
type sentSpot struct {
	Spot network.Spot `json:"spot"`
	Sent time.Time    `json:"sent"`
}

type clusterConn struct {
	cfg    ClusterConfig
	cancel context.CancelFunc
	mu     sync.Mutex
	client *cluster.Client
	status ClusterStatus
}

func newClusterSet(s *Server) *clusterSet {
	return &clusterSet{s: s, conns: map[string]*clusterConn{}, sent: map[string]sentSpot{}}
}

// sync connects the enabled nodes that are not connected and closes the
// ones no longer wanted. Without an open log nothing is connected.
func (cs *clusterSet) sync() {
	s := cs.s
	s.mu.Lock()
	want := map[string]ClusterConfig{}
	var ctx context.Context
	call := ""
	if s.ses != nil {
		ctx, call = s.ctx, s.ses.Station().Call
		for _, c := range s.cfg.Clusters {
			if c.Enabled && strings.TrimSpace(c.Node) != "" {
				want[c.Node] = c
			}
		}
	}
	s.mu.Unlock()
	cs.mu.Lock()
	for node, cc := range cs.conns {
		if w, ok := want[node]; !ok || w != cc.cfg {
			cc.cancel()
			delete(cs.conns, node)
		}
	}
	for node, c := range want {
		if _, ok := cs.conns[node]; ok {
			continue
		}
		cctx, cancel := context.WithCancel(ctx)
		cc := &clusterConn{cfg: c, cancel: cancel, status: ClusterStatus{Node: node, State: ClusterConnecting}}
		cs.conns[node] = cc
		login := c.LoginCall
		if login == "" {
			login = call
		}
		go cs.run(cctx, cc, login)
	}
	cs.mu.Unlock()
	cs.changed()
}

// closeAll disconnects every node.
func (cs *clusterSet) closeAll() {
	cs.mu.Lock()
	for node, cc := range cs.conns {
		cc.cancel()
		delete(cs.conns, node)
	}
	cs.mu.Unlock()
	cs.changed()
}

// Clusters is the state of every configured node.
func (s *Server) Clusters() []ClusterStatus { return s.clusters.statuses() }

// ClusterLines is the recent output of all nodes, oldest first.
func (s *Server) ClusterLines() []ClusterLine {
	cs := s.clusters
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return slices.Clone(cs.lines)
}

// ClusterCommand sends a command line to a node ("" is the first
// connected one).
func (s *Server) ClusterCommand(node, line string) error { return s.clusters.command(node, line) }

func (cs *clusterSet) statuses() []ClusterStatus {
	cs.s.mu.Lock()
	cfgs := slices.Clone(cs.s.cfg.Clusters)
	cs.s.mu.Unlock()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	out := make([]ClusterStatus, 0, len(cfgs))
	for _, c := range cfgs {
		st := ClusterStatus{Node: c.Node, State: ClusterOff}
		if cc, ok := cs.conns[c.Node]; ok {
			cc.mu.Lock()
			st = cc.status
			cc.mu.Unlock()
		}
		out = append(out, st)
	}
	return out
}

// changed tells the server's UIs and the stations that a connection
// changed. publish keeps two changes from passing each other.
func (cs *clusterSet) changed() {
	cs.publish.Lock()
	defer cs.publish.Unlock()
	sts := cs.statuses()
	wire := make([]network.ClusterState, 0, len(sts))
	for _, st := range sts {
		wire = append(wire, network.ClusterState{Node: st.Node, State: st.State})
	}
	s := cs.s
	s.mu.Lock()
	s.clusterStates = wire
	for c := range s.clients {
		c.c.Send(network.Message{Kind: network.KindClusters, Clusters: wire})
	}
	s.mu.Unlock()
	s.Events.Publish(EventClusters, sts)
}

func (cc *clusterConn) set(state, errText string) {
	cc.mu.Lock()
	cc.status.State, cc.status.Err = state, errText
	if state == ClusterConnecting {
		cc.status.Spots = 0
	}
	cc.mu.Unlock()
}

// The pause before a node is connected again doubles from firstWait to
// maxWait. A connection that lasted steadyAfter starts it over; a node
// that takes the connection and drops it at once (a login used elsewhere,
// a full node) is not steady, and would block a station that keeps
// knocking.
const (
	firstWait   = 5 * time.Second
	maxWait     = time.Minute
	steadyAfter = time.Minute
)

// nextWait is the pause after a connection that lasted for up (0: none),
// where the one before was last (0: none).
func nextWait(last, up time.Duration) time.Duration {
	if last == 0 || up >= steadyAfter {
		return firstWait
	}
	return min(last*2, maxWait)
}

// run keeps one node connected until ctx ends, reconnecting after a
// growing pause.
func (cs *clusterSet) run(ctx context.Context, cc *clusterConn, login string) {
	var wait time.Duration
	for ctx.Err() == nil {
		cc.set(ClusterConnecting, "")
		cs.changed()
		node, ok := cluster.FindNode(cc.cfg.Node)
		var c *cluster.Client
		err := fmt.Errorf("unknown cluster node %q: use a name from the list or host:port", cc.cfg.Node)
		if ok {
			c, err = cluster.Connect(ctx, node, login)
		}
		var up time.Duration
		if err == nil {
			opened := time.Now()
			cc.mu.Lock()
			cc.client = c
			cc.mu.Unlock()
			cc.set(ClusterConnected, "")
			cs.changed()
			cs.read(ctx, cc, c)
			up = time.Since(opened)
			cc.mu.Lock()
			cc.client = nil
			cc.mu.Unlock()
			c.Close()
			err = errors.New("connection closed")
		}
		if ctx.Err() != nil {
			return
		}
		cc.set(ClusterWaiting, err.Error())
		cs.changed()
		wait = nextWait(wait, up)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// read passes a connection's lines and spots on until it closes.
func (cs *clusterSet) read(ctx context.Context, cc *clusterConn, c *cluster.Client) {
	lines, spots := c.Lines, c.Spots
	for lines != nil || spots != nil {
		select {
		case <-ctx.Done():
			return
		case l, ok := <-lines:
			if !ok {
				lines = nil
				continue
			}
			cs.line(cc.cfg.Node, l)
		case sp, ok := <-spots:
			if !ok {
				spots = nil
				continue
			}
			cc.mu.Lock()
			cc.status.Spots++
			cc.mu.Unlock()
			sp.Source = cc.cfg.Node
			cs.spot(sp, nil)
		}
	}
}

// line keeps a node's line for the server UI and sends it to the
// stations' cluster windows.
func (cs *clusterSet) line(node, text string) {
	l := ClusterLine{Node: node, Text: text, Time: time.Now().UTC()}
	cs.mu.Lock()
	cs.lines = append(cs.lines, l)
	if len(cs.lines) > 2*clusterLines {
		cs.lines = slices.Clone(cs.lines[len(cs.lines)-clusterLines:])
	}
	cs.mu.Unlock()
	cs.s.Events.Publish(EventClusterLine, l)
	cs.s.broadcast(network.Message{Kind: network.KindClusterLine, Node: node, Text: text}, nil)
}

// spot passes a spot to the stations (except skip, the one that sent
// it) unless the same call was passed on just now on that frequency, or
// its mode is one the spot filter leaves out.
func (cs *clusterSet) spot(sp cluster.Spot, skip *client) {
	b, ok := band.FromKHz(sp.FreqKHz)
	if !ok || !cluster.ModeFilter(cs.s.Config().HideSpotModes).Pass(cluster.SpotMode(sp)) {
		return
	}
	hz := network.HzOf(sp.FreqKHz)
	key := b.Name + "|" + strings.ToUpper(sp.Call)
	now := time.Now()
	t := sp.Time
	if t.IsZero() {
		t = now.UTC()
	}
	ns := network.Spot{Call: strings.ToUpper(sp.Call), FreqHz: hz, Spotter: sp.Spotter, Comment: sp.Comment,
		Source: sp.Source, Time: t, Skimmer: sp.Skimmer, SNR: sp.SNR, WPM: sp.WPM}
	cs.mu.Lock()
	last, seen := cs.sent[key]
	if seen && math.Abs(float64(hz-last.Spot.FreqHz)) < 500 && now.Sub(last.Sent) < respot {
		cs.mu.Unlock()
		return
	}
	cs.sent[key] = sentSpot{Spot: ns, Sent: now}
	cs.dirty = true
	cs.mu.Unlock()
	cs.s.broadcast(network.Message{Kind: network.KindSpot, Spot: &ns}, skip)
}

// replayAge is how far back a connecting station's spots go: SpotReplay,
// or the spot age when that is shorter.
func replayAge(c Config) time.Duration {
	age := SpotReplay
	if a := time.Duration(c.SpotAgeMin) * time.Minute; a > 0 && a < age {
		age = a
	}
	return age
}

// recent is every spot passed on within the replay age of c, oldest
// first: the latest one of each call on each band, of the modes c's spot
// filter passes. (Callers may hold the server's lock: c is theirs.)
func (cs *clusterSet) recent(c Config) []network.Spot {
	cutoff := time.Now().Add(-replayAge(c))
	filter := cluster.ModeFilter(c.HideSpotModes)
	cs.mu.Lock()
	all := make([]sentSpot, 0, len(cs.sent))
	for _, v := range cs.sent {
		if v.Sent.After(cutoff) && filter.Pass(spotMode(v.Spot)) {
			all = append(all, v)
		}
	}
	cs.mu.Unlock()
	slices.SortFunc(all, func(a, b sentSpot) int { return a.Sent.Compare(b.Sent) })
	out := make([]network.Spot, len(all))
	for i, v := range all {
		out[i] = v.Spot
	}
	return out
}

// spotMode is the mode group of a spot passed on.
func spotMode(sp network.Spot) string {
	return cluster.SpotMode(cluster.Spot{FreqKHz: network.KHzOf(sp.FreqHz), Comment: sp.Comment})
}

// RecentSpots are the spots a station gets when it connects, oldest
// first.
func (s *Server) RecentSpots() []network.Spot { return s.clusters.recent(s.Config()) }

// loadSpots reads the spots kept over a restart; ones older than
// SpotReplay are left out.
func (cs *clusterSet) loadSpots(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved []sentSpot
	if err := json.Unmarshal(b, &saved); err != nil {
		log.Printf("%s: %v", path, err)
		return
	}
	cutoff := time.Now().Add(-SpotReplay)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, v := range saved {
		b, ok := band.FromKHz(network.KHzOf(v.Spot.FreqHz))
		if !ok || !v.Sent.After(cutoff) {
			continue
		}
		key := b.Name + "|" + strings.ToUpper(v.Spot.Call)
		if old, ok := cs.sent[key]; !ok || old.Sent.Before(v.Sent) {
			cs.sent[key] = v
		}
	}
}

// saveSpots writes the spots of the last SpotReplay, if any came in
// since the last save.
func (cs *clusterSet) saveSpots(path string) {
	cs.mu.Lock()
	dirty := cs.dirty
	cs.dirty = false
	cs.mu.Unlock()
	if !dirty {
		return
	}
	cutoff := time.Now().Add(-SpotReplay)
	cs.mu.Lock()
	var keep []sentSpot
	for _, v := range cs.sent {
		if v.Sent.After(cutoff) {
			keep = append(keep, v)
		}
	}
	cs.mu.Unlock()
	b, err := json.Marshal(keep)
	if err == nil {
		err = fsutil.WriteFile(path, b, 0o644)
	}
	if err != nil {
		log.Printf("saving spots: %v", err)
	}
}

// stationSpot is a spot made at a station: passed to the other stations
// and announced on the first connected node that takes it.
func (cs *clusterSet) stationSpot(from string, sp network.Spot) {
	cs.spot(cluster.Spot{Call: sp.Call, FreqKHz: network.KHzOf(sp.FreqHz), Spotter: from, Comment: sp.Comment,
		Source: from, Time: sp.Time}, cs.s.clientByID(from))
	line := fmt.Sprintf("DX %.1f %s %s", network.KHzOf(sp.FreqHz), sp.Call, sp.Comment)
	if err := cs.command("", strings.TrimSpace(line)); err != nil {
		cs.s.Events.Publish(EventWarning, "spot from "+from+": "+err.Error())
	}
}

// command sends a line to node, or with node "" to the first connected
// node that is not a skimmer feed (those take no commands).
func (cs *clusterSet) command(node, line string) error {
	cfgs := cs.s.Config().Clusters
	cs.mu.Lock()
	var targets []*clusterConn
	for _, c := range cfgs {
		cc, ok := cs.conns[c.Node]
		if !ok || (node != "" && !strings.EqualFold(c.Node, node)) {
			continue
		}
		if node == "" && strings.Contains(strings.ToUpper(c.Node), "RBN") {
			continue
		}
		targets = append(targets, cc)
	}
	cs.mu.Unlock()
	for _, cc := range targets {
		cc.mu.Lock()
		c := cc.client
		cc.mu.Unlock()
		if c != nil {
			cs.line(cc.cfg.Node, "> "+line)
			return c.Send(line)
		}
	}
	if node != "" {
		return fmt.Errorf("cluster %s is not connected", node)
	}
	return errors.New("no cluster connected on the server")
}

// refresh forgets spots older than both the spot age and SpotReplay,
// and saves the rest.
func (cs *clusterSet) refresh(now time.Time) {
	age := time.Duration(cs.s.Config().SpotAgeMin) * time.Minute
	if age <= 0 {
		age = time.Hour
	}
	age = max(age, SpotReplay)
	cs.mu.Lock()
	for k, v := range cs.sent {
		if now.Sub(v.Sent) > age {
			delete(cs.sent, k)
			cs.dirty = true
		}
	}
	cs.mu.Unlock()
	cs.saveSpots(cs.s.spotsPath())
}

// number answers a serial number request: the next number under the
// contest's QSO_NUMBER rule, above every number in the log and every
// number handed out before, so two stations never send the same one.
func (s *Server) number(cl *client, m network.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ses == nil || !s.clients[cl] {
		return
	}
	if s.numbers == nil {
		s.numbers = map[string]int{}
	}
	key := s.ses.SerialKey(m.Band, m.Mode)
	n := max(s.numbers[key]+1, s.ses.NextSerial(m.Band, m.Mode))
	s.numbers[key] = n
	cl.c.Send(network.Message{Kind: network.KindNumber, ReqID: m.ReqID, Nr: n, Band: m.Band, Mode: m.Mode})
}

// KnownNodes are the names of the built-in cluster nodes, offered when
// adding one (any other is host:port).
func KnownNodes() []string {
	out := make([]string, len(cluster.Nodes))
	for i, n := range cluster.Nodes {
		out[i] = n.Name
	}
	return out
}
