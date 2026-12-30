package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/qso"
)

// SyncExt is the suffix of the file beside a networked log that keeps
// its sync state (syncState): which server it mirrors and how far it
// has caught up.
const SyncExt = ".sync.json"

// SyncPath is the sync state file of a log.
func SyncPath(logPath string) string { return logPath + SyncExt }

// IsNetworkLog reports whether a log is a copy of a network server's log.
func IsNetworkLog(logPath string) bool {
	_, err := os.Stat(SyncPath(logPath))
	return err == nil
}

// Network link states (NetStatus.State).
const (
	NetConnecting = "connecting"
	NetSyncing    = "syncing"
	NetOnline     = "online"
	NetOffline    = "offline" // OFFLINE, or not reachable (Err says why)
)

// NetStatus is the link's state for the UI.
type NetStatus struct {
	State   string `json:"state"`
	Server  string `json:"server"` // name
	Addr    string `json:"addr"`
	Err     string `json:"error,omitempty"`
	Pending int    `json:"pending"` // local changes not yet acknowledged
}

// Conflict is a local change the server refused because the QSO had
// been changed by another station first. The server's version is in
// the log; Mine is what this station had (nil for a delete).
type Conflict struct {
	GUID string    `json:"guid"`
	Call string    `json:"call"`
	By   string    `json:"by"` // station whose change won
	Time time.Time `json:"time"`
	Mine *qso.QSO  `json:"-"`
}

// NetLink connects a station's log to a network server: it sends local
// changes, applies the server's, reconnects when the link drops and
// keeps the chat and station list.
type NetLink struct {
	st       *Station
	s        *Session
	syncPath string
	hello    network.Hello

	mu        sync.Mutex
	ss        *syncState
	conn      *network.Conn
	caughtUp  bool            // the catch-up after connecting has been applied
	inflight  map[string]bool // GUIDs sent, waiting for the ack
	again     map[string]bool // changed again while in flight
	status    NetStatus
	stations  []network.StationInfo
	chat      []network.ChatMsg
	conflicts []Conflict
	online    bool               // false after OFFLINE
	stopDial  context.CancelFunc // ends the connection attempt under way, or nil
	digest    bool               // send a full digest on the next connect (SYNCALL)
	saveTimer *time.Timer
	retry     *time.Timer // sends refused changes again; nil when none are
	syncRetry *time.Timer // asks for the server's changes again (syncFailedLocked)
	closed    bool        // Close was called
	unstored  bool        // part of the running catch-up could not be stored
	lastInfo  network.StationInfo
	typed     string                 // the call being typed here, for the partners (Typing)
	typedSent string                 // what the server has of it
	partnered map[string]string      // the call being typed at each partner station
	clusters  []network.ClusterState // the server's cluster connections; nil from a server that does not tell
	reserved  map[serialSlot]int     // serial number reserved per Session.SerialKey and entry line
	asked     map[serialSlot]int64   // request id waiting for the server
	reqID     int64
	wake      chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}
}

// maxChat bounds the chat kept in memory.
const maxChat = 500

// startNetLink starts the link of a networked log.
func startNetLink(st *Station, ss *syncState, h network.Hello) *NetLink {
	ctx, cancel := context.WithCancel(st.ctx)
	nl := &NetLink{st: st, s: st.Session, syncPath: SyncPath(st.Session.Store.Path()), hello: h, ss: ss,
		inflight: map[string]bool{}, again: map[string]bool{}, online: true,
		reserved: map[serialSlot]int{}, asked: map[serialSlot]int64{},
		wake: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}),
		status: NetStatus{State: NetConnecting, Server: ss.Name, Addr: ss.Addr}}
	st.Session.SetChangeHook(nl.localChange)
	st.Session.SetSerialSource(nl.serial)
	go nl.run(ctx)
	return nl
}

// Close stops the link and saves the sync state.
func (nl *NetLink) Close() {
	nl.s.SetChangeHook(nil)
	nl.s.SetSerialSource(nil)
	nl.cancel()
	<-nl.done
	nl.mu.Lock()
	if nl.saveTimer != nil {
		nl.saveTimer.Stop()
	}
	if nl.retry != nil {
		nl.retry.Stop()
	}
	if nl.syncRetry != nil {
		nl.syncRetry.Stop()
	}
	nl.closed = true
	nl.saveLocked()
	nl.mu.Unlock()
}

// setAddr changes where the server is reached, from the next connect on.
func (nl *NetLink) setAddr(addr string) {
	nl.mu.Lock()
	nl.ss.Addr, nl.ss.all = addr, true
	nl.mu.Unlock()
}

// Status is the link's state.
func (nl *NetLink) Status() NetStatus {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	st := nl.status
	st.Pending = len(nl.ss.Pending)
	return st
}

// Connected reports whether the link is up and caught up.
func (nl *NetLink) Connected() bool {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	return nl.conn != nil && nl.caughtUp
}

// Stations is the server's list of stations.
func (nl *NetLink) Stations() []network.StationInfo {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	return slices.Clone(nl.stations)
}

// Chat is the network chat, oldest first.
func (nl *NetLink) Chat() []network.ChatMsg {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	return slices.Clone(nl.chat)
}

// Conflicts are the refused local changes, newest last.
func (nl *NetLink) Conflicts() []Conflict {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	return slices.Clone(nl.conflicts)
}

// SendChat sends a chat line to one station, or to all with to "".
func (nl *NetLink) SendChat(to, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return nl.send(network.Message{Kind: network.KindChat,
		Chat: []network.ChatMsg{{From: nl.hello.Station, To: strings.ToUpper(strings.TrimSpace(to)), Text: text}}})
}

// Spot announces a spot through the server, which passes it to its
// clusters and the other stations.
func (nl *NetLink) Spot(call string, khz float64, comment string) error {
	return nl.send(network.Message{Kind: network.KindSpot, Spot: &network.Spot{Call: strings.ToUpper(call),
		FreqHz: network.HzOf(khz), Spotter: nl.hello.Station, Comment: comment, Source: nl.hello.Station,
		Time: time.Now().UTC()}})
}

// ClusterCmd sends a command line to one of the server's cluster nodes
// ("" is the first).
func (nl *NetLink) ClusterCmd(node, line string) error {
	return nl.send(network.Message{Kind: network.KindClusterCmd, Node: node, Text: line})
}

func (nl *NetLink) send(m network.Message) error {
	nl.mu.Lock()
	c := nl.conn
	nl.mu.Unlock()
	if c == nil {
		return errors.New("not connected to the network server")
	}
	return c.Send(m)
}

// SetOnline connects (ONLINE) or disconnects (OFFLINE). Offline, QSOs
// are still logged here and sent at the next connect.
func (nl *NetLink) SetOnline(on bool) {
	nl.mu.Lock()
	nl.online = on
	c := nl.conn
	if !on && nl.stopDial != nil {
		nl.stopDial()
	}
	nl.mu.Unlock()
	if !on && c != nil {
		c.Close()
	}
	nl.poke()
}

// Resync compares the whole log with the server's (SYNCALL): QSOs either
// side lacks or holds an older version of are exchanged.
func (nl *NetLink) Resync() error {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	if nl.conn == nil {
		nl.digest = true // on the next connect
		return errors.New("not connected: the logs are compared when the link is back")
	}
	return nl.sendDigestLocked()
}

// Reapply sends a refused change again, based on the server's current
// version.
func (nl *NetLink) Reapply(guid string) error {
	nl.mu.Lock()
	i := slices.IndexFunc(nl.conflicts, func(c Conflict) bool { return c.GUID == guid })
	if i < 0 {
		nl.mu.Unlock()
		return fmt.Errorf("no refused change for %s", guid)
	}
	c := nl.conflicts[i]
	nl.conflicts = slices.Delete(nl.conflicts, i, i+1)
	nl.mu.Unlock()
	if c.Mine == nil {
		return nl.s.DeleteGUID(guid)
	}
	mine := *c.Mine
	if cur, ok := nl.s.QSOByGUID(guid); ok {
		mine.ID = cur.ID
		return nl.s.Update(&mine)
	}
	_, err := nl.s.Merge([]*qso.QSO{&mine})
	return err
}

func (nl *NetLink) poke() {
	select {
	case nl.wake <- struct{}{}:
	default:
	}
}

func (nl *NetLink) setStatus(state, errText string) {
	nl.mu.Lock()
	nl.status.State, nl.status.Err = state, errText
	nl.mu.Unlock()
	nl.publish(network.Message{Kind: "state", Text: state})
}

func (nl *NetLink) publish(m network.Message) { nl.s.Events.Publish(EventNetwork, m) }

func (nl *NetLink) warn(msg string) {
	log.Print("network: " + msg)
	nl.s.Events.Publish(EventWarning, msg)
}

// run keeps the link up until ctx ends.
func (nl *NetLink) run(ctx context.Context) {
	defer close(nl.done)
	backoff := time.Second
	warned := "" // why the server refuses this station for now
	for ctx.Err() == nil {
		nl.mu.Lock()
		on, addr := nl.online, nl.ss.Addr
		nl.mu.Unlock()
		if !on {
			nl.setStatus(NetOffline, "")
			if !nl.waitOnline(ctx) {
				return
			}
			continue
		}
		nl.setStatus(NetConnecting, "")
		nl.mu.Lock()
		dctx, stop := context.WithCancel(ctx)
		if !nl.online {
			stop() // OFFLINE just now
		}
		nl.stopDial = stop
		nl.mu.Unlock()
		c, w, err := network.Dial(dctx, addr, nl.hello)
		nl.mu.Lock()
		nl.stopDial = nil
		nl.mu.Unlock()
		stop()
		if err == nil {
			backoff = time.Second
			err = nl.serve(ctx, c, w)
			c.Close()
			nl.mu.Lock()
			nl.conn, nl.caughtUp, nl.unstored = nil, false, false
			if nl.syncRetry != nil {
				nl.syncRetry.Stop()
				nl.syncRetry = nil
			}
			clear(nl.inflight)
			clear(nl.again)
			clear(nl.reserved) // numbers reserved but not logged are skipped
			clear(nl.asked)
			nl.partnered = nil // what the partners type is not heard while away
			nl.mu.Unlock()
			if ctx.Err() == nil {
				nl.st.followRadio(nl.hello.Station, nil)
				nl.publish(network.Message{Kind: network.KindTyping})
			}
		}
		if refusedForGood(err) {
			nl.mu.Lock()
			nl.online = false // retrying would not help: ONLINE tries again
			nl.mu.Unlock()
			nl.stopped(err)
			if !nl.waitOnline(ctx) {
				return
			}
			continue
		}
		var rej *network.RejectError
		if !errors.As(err, &rej) {
			warned = ""
		} else if warned != rej.Reason {
			warned = rej.Reason // once, not at every attempt
			nl.warn(err.Error() + "; trying again")
		}
		if ctx.Err() != nil {
			return
		}
		nl.mu.Lock()
		on = nl.online
		nl.mu.Unlock()
		if !on {
			continue
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		nl.setStatus(NetOffline, msg)
		select {
		case <-ctx.Done():
			return
		case <-nl.wake:
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

// waitOnline waits for ONLINE; false when ctx ended.
func (nl *NetLink) waitOnline(ctx context.Context) bool {
	for {
		nl.mu.Lock()
		on := nl.online
		nl.mu.Unlock()
		if on {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-nl.wake:
		}
	}
}

// stopped tells the operator that the link gave up and what to do.
func (nl *NetLink) stopped(err error) {
	nl.setStatus(NetOffline, err.Error())
	var rej *network.RejectError
	what := "ONLINE tries again"
	if errors.Is(err, network.ErrPasswordNeeded) || errors.As(err, &rej) && rej.Reason == network.ReasonPassword {
		what = "connect to the server again (NETWORK) with the new password"
	}
	nl.warn(err.Error() + ". Working offline: " + what)
}

// refusedForGood reports whether trying again cannot help until someone
// changes something: another password, version or log. A server that has
// no log open yet, or still holds this station's old link, is tried
// again.
func refusedForGood(err error) bool {
	var rej *network.RejectError
	if errors.As(err, &rej) {
		return rej.Reason != network.ReasonNoLog && rej.Reason != network.ReasonStationID
	}
	return errors.Is(err, errWrongLog) || errors.Is(err, network.ErrPasswordNeeded)
}

// errWrongLog: the server now serves another log than this copy.
var errWrongLog = errors.New("the server has another log open now; open or join that one instead")

// serve runs one connection until it fails.
func (nl *NetLink) serve(ctx context.Context, c *network.Conn, w network.Message) error {
	nl.mu.Lock()
	if !nl.online {
		nl.mu.Unlock()
		return nil // OFFLINE while connecting
	}
	if nl.ss.Epoch != "" && nl.ss.Epoch != w.Server.Epoch {
		nl.mu.Unlock()
		return errWrongLog
	}
	if nl.ss.Epoch != w.Server.Epoch || nl.ss.Name != w.Server.Name {
		nl.ss.Epoch, nl.ss.Name, nl.ss.all = w.Server.Epoch, w.Server.Name, true
	}
	nl.status.Server = w.Server.Name
	nl.conn, nl.caughtUp = c, false
	nl.chat = w.Chat
	nl.stations = w.Stations
	nl.lastInfo = network.StationInfo{}
	nl.typedSent = "" // a new link: the server knows nothing typed here yet
	nl.partnered = map[string]string{}
	nl.clusters = w.Clusters
	if nl.digest {
		nl.digest, nl.ss.LastSeq = false, 0
	}
	err := nl.resumeLocked()
	nl.mu.Unlock()
	if err != nil {
		return err
	}
	if w.Header != nil {
		nl.applyHeader(w.Header)
	}
	nl.st.followRadio(nl.hello.Station, w.Stations)
	nl.setStatus(NetSyncing, "")
	go nl.keepAlive(ctx, c)
	in := make(chan network.Message, maxBatch)
	var lost error
	go func() {
		defer close(in)
		for {
			m, err := c.Read(network.DeadAfter)
			if err != nil {
				lost = err
				return
			}
			in <- m // read below until in is closed
		}
	}()
	for m := range in {
		// Changes that wait (another station uploads its log) are stored
		// together, so that this station's own acks do not queue behind
		// them.
		var changes []network.Change
		for ; m.Kind == network.KindChange; m = <-in {
			if m.Change != nil {
				changes = append(changes, *m.Change)
			}
			if len(changes) >= maxBatch || len(in) == 0 {
				m = network.Message{}
				break
			}
		}
		nl.changes(changes)
		nl.handle(m)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("link lost: %w", lost)
}

// maxBatch is how many of the server's changes are stored together.
const maxBatch = 100

// keepAlive pings and reports station info while c is open.
func (nl *NetLink) keepAlive(ctx context.Context, c *network.Conn) {
	ping := time.NewTicker(network.PingInterval)
	info := time.NewTicker(500 * time.Millisecond)
	typing := time.NewTicker(typingEvery)
	defer ping.Stop()
	defer info.Stop()
	defer typing.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Close()
			return
		case <-c.Done():
			return
		case <-ping.C:
			c.Send(network.Message{Kind: network.KindPing})
		case <-info.C:
			nl.sendInfo(c)
		case <-typing.C:
			nl.sendTyping(c)
		}
	}
}

// typingEvery is how often the call being typed is passed on when it
// changed: often enough to look live at the partner, without a message
// per key.
const typingEvery = 150 * time.Millisecond

// Typing sets the call being typed here, which the partner stations see
// (network.Partners). It goes out within typingEvery, the latest only.
func (nl *NetLink) Typing(call string) {
	call = strings.ToUpper(strings.TrimSpace(call))
	if r := []rune(call); len(r) > network.MaxTyped {
		call = string(r[:network.MaxTyped])
	}
	nl.mu.Lock()
	nl.typed = call
	nl.mu.Unlock()
}

// sendTyping passes on the call being typed when it changed.
func (nl *NetLink) sendTyping(c *network.Conn) {
	nl.mu.Lock()
	typed, changed := nl.typed, nl.typed != nl.typedSent
	nl.typedSent = typed
	nl.mu.Unlock()
	if changed {
		c.Send(network.Message{Kind: network.KindTyping, Text: typed})
	}
}

// StationID is this station's ID on the server.
func (nl *NetLink) StationID() string { return nl.hello.Station }

// FromOthers reports whether a chat message has a line from another
// station, which the chat shows by flashing once.
func (nl *NetLink) FromOthers(m network.Message) bool {
	return m.Kind == network.KindChat && slices.ContainsFunc(m.Chat, func(c network.ChatMsg) bool { return c.From != nl.hello.Station })
}

// ClusterText says where the station's spots come from, for the Cluster
// window: the server's cluster connections and their state.
func (nl *NetLink) ClusterText() string {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	switch {
	case nl.conn == nil:
		return "Spots come from the network server, which is not connected"
	case nl.clusters == nil: // a server before 2.5
		return "Spots come from the network server's clusters"
	case len(nl.clusters) == 0:
		return "Spots come from the network server, which has no cluster set up"
	}
	parts := make([]string, len(nl.clusters))
	for i, c := range nl.clusters {
		parts[i] = c.Node + " " + c.State
	}
	return "Via the network server: " + strings.Join(parts, " · ")
}

// PartnerCall is a partner station and the call being typed there.
type PartnerCall struct {
	Station string `json:"station"`
	Call    string `json:"call"`
	Online  bool   `json:"online"`
}

// Partners lists the partner stations (network.Partners) with the call
// each is typing, sorted by station ID; none when the server paired this
// station with no other.
func (nl *NetLink) Partners() []PartnerCall {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	var out []PartnerCall
	for _, id := range network.Partners(nl.hello.Station, nl.stations) {
		p := PartnerCall{Station: id}
		if i := slices.IndexFunc(nl.stations, func(s network.StationInfo) bool { return s.ID == id }); i >= 0 {
			p.Online = nl.conn != nil && nl.stations[i].Online
		}
		if p.Online {
			p.Call = nl.partnered[id]
		}
		out = append(out, p)
	}
	return out
}

// sendInfo reports band, mode, frequency and operator when they changed.
func (nl *NetLink) sendInfo(c *network.Conn) {
	in := network.StationInfo{ID: nl.hello.Station, Operator: nl.s.Operator(), Running: nl.st.Running(1)}
	if r := nl.st.Radios[0]; r != nil {
		in.TX = nl.st.lineTX(1)
		if khz, mode, ok := nl.st.rigNow(1); ok { // not until the radio answers
			in.FreqHz, in.Mode = network.HzOf(khz), mode
		}
	} else if rs := nl.st.followed(); rs != nil {
		in.FreqHz, in.Mode = int64(rs.State.FreqA), rs.Mode
	} else {
		in.FreqHz = network.HzOf(nl.s.DefaultFreqKHz())
	}
	if b, ok := band.FromKHz(network.KHzOf(in.FreqHz)); ok {
		in.Band = b.Name
	}
	if nl.st.Lines() == 2 {
		if khz, mode, ok := nl.st.rigNow(2); ok {
			in.FreqHz2, in.Mode2 = network.HzOf(khz), mode
			if b, ok := band.FromKHz(network.KHzOf(in.FreqHz2)); ok {
				in.Band2 = b.Name
			}
			in.Running2, in.TX2 = nl.st.Running(2), nl.st.lineTX(2)
		}
	}
	in.QSOs = nl.s.CountBy(nl.hello.Station)
	nl.mu.Lock()
	same := in == nl.lastInfo
	nl.lastInfo = in
	nl.mu.Unlock()
	if !same {
		c.Send(network.Message{Kind: network.KindInfo, Info: &in})
	}
}

// sendDigestLocked asks for a full comparison. LastSeq is 0 until it is
// done, so that one cut short is done again on the next connect.
func (nl *NetLink) sendDigestLocked() error {
	nl.caughtUp, nl.ss.LastSeq = false, 0
	var revs []network.RevOf
	for _, g := range nl.s.GUIDs() {
		revs = append(revs, network.RevOf{GUID: g, Rev: nl.ss.Revs[g]})
	}
	return nl.conn.Send(network.Message{Kind: network.KindDigest, Epoch: nl.ss.Epoch, Revs: revs})
}

func (nl *NetLink) applyHeader(h map[string]string) {
	cur := nl.s.Header()
	for k, v := range h {
		if cur[k] != v {
			if err := nl.s.SetHeader(h); err != nil {
				nl.warn("station data from the server: " + err.Error())
			}
			return
		}
	}
}

// handle processes one message from the server.
func (nl *NetLink) handle(m network.Message) {
	switch m.Kind {
	case network.KindCatchUp:
		nl.catchUp(m)
	case network.KindAck:
		nl.ack(m)
	case network.KindConflict:
		nl.conflict(m)
	case network.KindRefused:
		nl.refused(m)
	case network.KindHeader:
		nl.applyHeader(m.Header)
	case network.KindTyping:
		nl.mu.Lock()
		if nl.partnered != nil {
			nl.partnered[m.Station] = m.Text
		}
		nl.mu.Unlock()
		nl.publish(m)
	case network.KindStations:
		nl.mu.Lock()
		nl.stations = m.Stations
		nl.mu.Unlock()
		nl.st.followRadio(nl.hello.Station, m.Stations)
		nl.publish(m)
	case network.KindChat:
		nl.mu.Lock()
		nl.chat = append(nl.chat, m.Chat...)
		if len(nl.chat) > maxChat {
			nl.chat = slices.Clone(nl.chat[len(nl.chat)-maxChat:])
		}
		nl.mu.Unlock()
		nl.publish(m)
	case network.KindSpot:
		if m.Spot != nil {
			nl.addSpots([]network.Spot{*m.Spot})
		}
	case network.KindNumber:
		nl.mu.Lock()
		for slot, id := range nl.asked {
			if id == m.ReqID {
				delete(nl.asked, slot)
				nl.reserved[slot] = m.Nr
			}
		}
		nl.mu.Unlock()
		nl.publish(m)
	case network.KindClusterLine:
		nl.s.Events.Publish(EventClusterLine, m.Node+": "+m.Text)
	case network.KindClusters:
		nl.mu.Lock()
		nl.clusters = m.Clusters
		nl.mu.Unlock()
		nl.publish(m)
	}
}

// catchUp applies the changes after a resume or digest, then sends this
// station's own pending changes.
func (nl *NetLink) catchUp(m network.Message) {
	nl.mu.Lock()
	if !nl.unstored && !nl.applyChangesLocked(m.Changes) {
		nl.unstored = true
	}
	if m.More { // a long catch-up: the rest comes in the next messages
		nl.mu.Unlock()
		return
	}
	if nl.unstored {
		nl.syncFailedLocked()
		nl.mu.Unlock()
		return
	}
	for _, g := range m.Want {
		if _, ok := nl.ss.Pending[g]; !ok {
			nl.ss.setPending(g, opPut)
		}
	}
	// A QSO the server has never confirmed (logged just before a
	// crash lost the sync state) is sent as new.
	for _, g := range nl.s.GUIDs() {
		if _, known := nl.ss.Revs[g]; !known {
			if _, ok := nl.ss.Pending[g]; !ok {
				nl.ss.setPending(g, opPut)
			}
		}
	}
	nl.ss.LastSeq = max(nl.ss.LastSeq, m.Seq)
	nl.caughtUp = true
	for g := range nl.ss.Pending {
		nl.sendPendingLocked(g)
	}
	nl.saveLocked()
	nl.mu.Unlock()
	nl.addSpots(m.Spots)
	nl.setStatus(NetOnline, "")
}

// addSpots puts spots from the server in the band map: the recent ones
// when the station connects, then each new one.
func (nl *NetLink) addSpots(spots []network.Spot) {
	var last *cluster.Entry
	for _, sp := range spots {
		cs := cluster.Spot{Call: sp.Call, FreqKHz: network.KHzOf(sp.FreqHz), Spotter: sp.Spotter,
			Comment: sp.Comment, Time: sp.Time, Source: sp.Source, Skimmer: sp.Skimmer, SNR: sp.SNR, WPM: sp.WPM}
		nl.st.ownSpot(cs, time.Now())
		if e := nl.st.BandMap.Add(cs); e != nil {
			last = e
		}
	}
	if last != nil {
		nl.s.Events.Publish(EventSpot, last) // one refresh for the lot
	}
}

// applyChangesLocked applies server changes, skipping QSOs with a local
// change still pending: the server answers that change with a conflict
// (carrying its version) or accepts it. When they cannot be stored it
// reports false, and nothing is noted as received.
func (nl *NetLink) applyChangesLocked(cs []network.Change) bool {
	var put []*qso.QSO
	var del []string
	revs := map[string]int64{}
	for _, c := range cs {
		if _, pending := nl.ss.Pending[c.GUID]; pending {
			continue
		}
		if c.Del {
			del = append(del, c.GUID)
			revs[c.GUID] = 0
			continue
		}
		if c.QSO != nil {
			put = append(put, c.QSO.QSO())
			revs[c.GUID] = c.Seq
		}
	}
	if len(put)+len(del) > 0 {
		if err := nl.s.ApplyRemote(put, del); err != nil {
			nl.warn("the server's changes could not be stored here, trying again: " + err.Error())
			return false
		}
	}
	for g, r := range revs {
		nl.ss.setRev(g, r)
	}
	return true
}

// syncFailedLocked has the server's changes sent again in a while, from
// the last one stored: this log could not take them (its file is locked,
// the disk full). Changes that arrive meanwhile are left for then.
func (nl *NetLink) syncFailedLocked() {
	nl.caughtUp = false
	if nl.syncRetry != nil {
		return
	}
	nl.syncRetry = time.AfterFunc(refusedRetry, func() {
		nl.mu.Lock()
		defer nl.mu.Unlock()
		nl.syncRetry, nl.unstored = nil, false
		if nl.conn != nil && !nl.caughtUp {
			nl.resumeLocked()
		}
	})
}

// resumeLocked asks for the changes after the last one stored, or for a
// full comparison when that is not known.
func (nl *NetLink) resumeLocked() error {
	if nl.ss.LastSeq == 0 {
		return nl.sendDigestLocked()
	}
	return nl.conn.Send(network.Message{Kind: network.KindResume, Epoch: nl.ss.Epoch, Seq: nl.ss.LastSeq})
}

// seqLocked reports whether seq is the next change; a gap (a change
// missed) asks for a resume.
func (nl *NetLink) seqLocked(seq int64) bool {
	switch {
	case seq <= nl.ss.LastSeq:
		return false // seen already
	case seq == nl.ss.LastSeq+1:
		return true
	}
	if nl.caughtUp && nl.conn != nil {
		nl.caughtUp = false // ignore changes until the catch-up
		nl.resumeLocked()
	}
	return false
}

func (nl *NetLink) ack(m network.Message) {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	g := m.GUID
	if m.Seq > 0 && nl.caughtUp && nl.seqLocked(m.Seq) {
		nl.ss.LastSeq = m.Seq
	}
	op := nl.ss.Pending[g]
	delete(nl.inflight, g)
	if op == opDel {
		nl.ss.setRev(g, 0)
	} else if m.Rev > 0 {
		nl.ss.setRev(g, m.Rev)
	}
	if nl.again[g] {
		delete(nl.again, g)
		nl.sendPendingLocked(g)
	} else {
		nl.ss.setPending(g, "")
	}
	nl.scheduleSaveLocked()
}

// refusedRetry is the pause before changes the server could not save are
// sent again.
const refusedRetry = 3 * time.Second

// refused keeps a change the server could not save (its log file is
// locked, its disk full) and sends it again in a while.
func (nl *NetLink) refused(m network.Message) {
	nl.mu.Lock()
	delete(nl.inflight, m.GUID)
	delete(nl.again, m.GUID)
	first := nl.retry == nil
	if first {
		nl.retry = time.AfterFunc(refusedRetry, func() {
			nl.mu.Lock()
			defer nl.mu.Unlock()
			nl.retry = nil
			for g := range nl.ss.Pending {
				if !nl.inflight[g] {
					nl.sendPendingLocked(g)
				}
			}
		})
	}
	nl.mu.Unlock()
	if first {
		nl.warn("NOT saved on the server, kept here and sent again: " + m.Reason)
	}
}

// changes stores changes the server passed on, in order. Those of one QSO
// are stored one after the other, all others together.
func (nl *NetLink) changes(cs []network.Change) {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	for len(cs) > 0 {
		var part []network.Change
		guids := map[string]bool{}
		next := nl.ss.LastSeq + 1
		for len(part) < len(cs) && cs[len(part)].Seq == next && !guids[cs[len(part)].GUID] {
			c := cs[len(part)]
			part, guids[c.GUID] = append(part, c), true
			next++
		}
		if len(part) == 0 { // seen already, or some are missing
			part = cs[:1]
		}
		cs = cs[len(part):]
		if !nl.caughtUp || !nl.seqLocked(part[0].Seq) {
			continue
		}
		if !nl.applyChangesLocked(part) {
			nl.syncFailedLocked()
			return
		}
		nl.ss.LastSeq = part[len(part)-1].Seq
		nl.scheduleSaveLocked()
	}
}

func (nl *NetLink) conflict(m network.Message) {
	nl.mu.Lock()
	g := m.GUID
	delete(nl.inflight, g)
	delete(nl.again, g)
	nl.ss.setPending(g, "")
	var mine *qso.QSO
	if q, ok := nl.s.QSOByGUID(g); ok {
		mine = &q
	}
	call, by := "", ""
	if m.Change != nil {
		by = m.Change.By
		if m.Change.QSO != nil {
			call = m.Change.QSO.Call
		}
		if !nl.applyChangesLocked([]network.Change{*m.Change}) {
			// It may be older than LastSeq: only a full comparison brings
			// it again.
			nl.ss.LastSeq = 0
			nl.syncFailedLocked()
		} else if m.Change.Del {
			nl.ss.setRev(g, m.Rev) // a re-applied edit brings it back
		}
	}
	if call == "" && mine != nil {
		call = mine.Call
	}
	nl.conflicts = append(nl.conflicts, Conflict{GUID: g, Call: call, By: by, Time: time.Now().UTC(), Mine: mine})
	nl.saveLocked()
	nl.mu.Unlock()
	what := "changed"
	if m.Change != nil && m.Change.Del {
		what = "deleted"
	}
	nl.warn(fmt.Sprintf("%s was %s at %s first; your change was not applied (Network window: Re-apply)", call, what, orElse(by, "another station")))
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// serialSlot is what a serial number is reserved for: a sequence
// (Session.SerialKey) and an entry line, 1 or 2. Each line of a station
// working two radios has its own, so the two never send the same number.
type serialSlot struct {
	key  string
	line int
}

// serial is the session's serial number source: the number the server
// reserved for this station's entry line, asked for when there is none
// (the log's own count is used until it arrives, and offline).
func (nl *NetLink) serial(bandName, mode string, line int) (int, bool) {
	slot := serialSlot{nl.s.SerialKey(bandName, mode), line}
	nl.mu.Lock()
	defer nl.mu.Unlock()
	if n, ok := nl.reserved[slot]; ok {
		return n, true
	}
	nl.askSerialLocked(slot, bandName, mode)
	return 0, false
}

// HasSerial reports whether a number is reserved for band and mode on
// entry line 1.
func (nl *NetLink) HasSerial(bandName, mode string) bool {
	nl.mu.Lock()
	defer nl.mu.Unlock()
	_, ok := nl.reserved[serialSlot{nl.s.SerialKey(bandName, mode), 1}]
	return ok
}

func (nl *NetLink) askSerialLocked(slot serialSlot, bandName, mode string) {
	if _, waiting := nl.asked[slot]; waiting || nl.conn == nil || !nl.caughtUp {
		return
	}
	nl.reqID++
	if nl.conn.Send(network.Message{Kind: network.KindNumberReq, Band: bandName, Mode: mode, ReqID: nl.reqID}) == nil {
		nl.asked[slot] = nl.reqID
	}
}

// localChange is the session's change hook.
func (nl *NetLink) localChange(c LocalChange) {
	for _, q := range c.Put {
		// A QSO logged with the reserved number uses it up: reserve
		// the next one now, so it is there before the next exchange.
		key := nl.s.SerialKey(q.Band, q.Mode)
		nl.mu.Lock()
		for line := 1; line <= 2; line++ {
			slot := serialSlot{key, line}
			if n, ok := nl.reserved[slot]; ok && n == q.Nr {
				delete(nl.reserved, slot)
				nl.askSerialLocked(slot, q.Band, q.Mode)
			}
		}
		nl.mu.Unlock()
	}
	nl.mu.Lock()
	defer nl.mu.Unlock()
	for _, q := range c.Put {
		nl.ss.setPending(q.GUID, opPut)
		nl.sendPendingLocked(q.GUID)
	}
	for _, g := range c.Del {
		nl.ss.setPending(g, opDel)
		nl.sendPendingLocked(g)
	}
	nl.saveLocked() // at once: a local change must survive a crash
}

// sendPendingLocked sends the pending change of a QSO, unless one is in
// flight already (then it is sent again after the ack, based on the new
// revision).
func (nl *NetLink) sendPendingLocked(g string) {
	if nl.conn == nil || !nl.caughtUp {
		return
	}
	if nl.inflight[g] {
		nl.again[g] = true
		return
	}
	m := network.Message{Kind: network.KindDel, GUID: g, BaseRev: nl.ss.Revs[g]}
	if nl.ss.Pending[g] == opPut {
		q, ok := nl.s.QSOByGUID(g)
		if !ok {
			nl.ss.setPending(g, opDel) // deleted since
		} else {
			m = network.Message{Kind: network.KindPut, GUID: g, QSO: network.ToWire(&q), BaseRev: nl.ss.Revs[g]}
		}
	}
	if nl.conn.Send(m) == nil {
		nl.inflight[g] = true
	}
}

// scheduleSaveLocked saves the sync state within a second: acknowledged
// changes need not be written one by one, since a lost update is only
// fetched again on resume.
func (nl *NetLink) scheduleSaveLocked() {
	if nl.saveTimer != nil {
		return
	}
	nl.saveTimer = time.AfterFunc(time.Second, func() {
		nl.mu.Lock()
		nl.saveTimer = nil
		nl.saveLocked()
		nl.mu.Unlock()
	})
}

func (nl *NetLink) saveLocked() {
	save := nl.ss.save
	if nl.closed { // also for a save that was already on its way
		save = nl.ss.finish
	}
	if err := save(nl.syncPath); err != nil {
		log.Printf("network: saving %s: %v", nl.syncPath, err)
	}
}
