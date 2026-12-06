package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/audio"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/keyer"
	"github.com/muumif/openlog/internal/livescore"
	"github.com/muumif/openlog/internal/lookup"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/rotator"
	"github.com/muumif/openlog/internal/so2r"
	"github.com/muumif/openlog/internal/transport"
	"github.com/muumif/openlog/internal/worldmap"
)

// Station owns the hardware and online services for a session.
type Station struct {
	Session  *Session
	Settings config.Settings

	Radios    [2]*radio.Radio
	Keyer     keyer.Keyer
	SO2R      *so2r.State
	Rotator   rotator.Rotator
	BandMap   *cluster.BandMap
	Net       *network.Peer
	Broadcast *network.Broadcaster
	Lookup    *lookup.Cache
	DVK       *audio.DVK

	mu       sync.Mutex
	cluster  *cluster.Client       // the DX cluster connection, if any
	running  bool                  // run (CQ) mode vs S&P
	ownSpots []OwnSpot             // spots of our call, for the world map
	grids    map[string]gridAnswer // QRZ.com / HamQTH grids by call
	worldMap *worldmap.Map         // keeps the drawn earth between redraws
	ctx      context.Context
	cancel   context.CancelFunc
}

// RadioStatus is published as a "radio" event.
type RadioStatus struct {
	Radio int         `json:"radio"`
	State radio.State `json:"state"`
	Band  string      `json:"band"`
	Mode  string      `json:"mode"`
}

// StartStation brings up everything configured in settings. Failures of
// individual devices are reported as "warning" events, not fatal errors.
// Lookup answers are kept for this station only; Manager passes its
// shared store through startStation.
func StartStation(s *Session, cfg config.Settings) *Station { return startStation(s, cfg, nil) }

// startStation is StartStation with the store lookup answers are kept in
// (nil: in memory for this station).
func startStation(s *Session, cfg config.Settings, answers *lookup.Store) *Station {
	ctx, cancel := context.WithCancel(context.Background())
	st := &Station{Session: s, Settings: cfg, ctx: ctx, cancel: cancel, running: true, worldMap: worldmap.New()}
	st.SO2R = so2r.NewState(nil)
	age := time.Duration(cfg.Cluster.SpotAgeMin) * time.Minute
	st.BandMap = cluster.NewBandMap(age, st.spotStatus)
	warn := func(format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		log.Print(msg)
		s.Events.Publish(EventWarning, msg)
	}
	for i, rc := range cfg.Radios {
		if rc.Model == "" {
			continue
		}
		if err := st.startRadio(i, rc); err != nil {
			warn("radio %d: %v", i+1, err)
		}
	}
	if err := st.startKeyer(cfg.Keyer); err != nil {
		warn("keyer: %v", err)
	}
	if cfg.SO2R.Type == "otrsp" {
		if p, err := openPort(cfg.SO2R.Port); err != nil {
			warn("SO2R: %v", err)
		} else if o, err := so2r.OpenOTRSP(p); err != nil {
			warn("SO2R: %v", err)
		} else {
			st.SO2R = so2r.NewState(o)
		}
	}
	switch cfg.Rotator.Type {
	case "pstrotator":
		if r, err := rotator.DialPST(cfg.Rotator.Addr); err == nil {
			st.Rotator = r
		} else {
			warn("rotator: %v", err)
		}
	case "gs232":
		if p, err := openPort(cfg.Rotator.Addr); err == nil {
			st.Rotator = rotator.NewGS232(p)
		} else {
			warn("rotator: %v", err)
		}
	}
	st.Broadcast = &network.Broadcaster{App: "OpenLog", Station: s.StationID}
	st.Broadcast.Radio, _ = network.DialBroadcast(cfg.Broadcast.Radio)
	st.Broadcast.Spots, _ = network.DialBroadcast(cfg.Broadcast.Spots)
	st.Broadcast.QSOs, _ = network.DialBroadcast(cfg.Broadcast.QSOs)
	st.Broadcast.Direction, _ = network.DialBroadcast(cfg.Broadcast.Direction)
	switch cfg.Lookup.Service {
	case "qrz":
		st.Lookup = &lookup.Cache{Service: &lookup.QRZ{User: cfg.Lookup.User, Password: cfg.Lookup.Password}, Store: answers}
	case "hamqth":
		st.Lookup = &lookup.Cache{Service: &lookup.HamQTH{User: cfg.Lookup.User, Password: cfg.Lookup.Password}, Store: answers}
	}
	if cfg.DVK.Dir != "" {
		st.DVK = &audio.DVK{Dir: cfg.DVK.Dir, Player: cfg.DVK.Player, PTT: func(on bool) error {
			if r := st.Radios[0]; r != nil {
				return r.SetPTT(on)
			}
			return nil
		}}
	}
	if err := st.startNetwork(cfg); err != nil {
		warn("network: %v", err)
	}
	if cfg.Cluster.AutoConnect && cfg.Cluster.Node != "" {
		if err := st.ConnectCluster(cfg.Cluster.Node); err != nil {
			warn("cluster: %v", err)
		}
	}
	go st.housekeeping(cfg)
	go st.followQSOs()
	return st
}

func openPort(spec string) (transport.Port, error) {
	c, err := transport.ParseConfig(spec)
	if err != nil {
		return nil, err
	}
	return transport.Open(c)
}

func (st *Station) startRadio(i int, rc config.Radio) error {
	m, ok := radio.Lookup(rc.Model)
	if !ok {
		return fmt.Errorf("unknown radio model %q", rc.Model)
	}
	codec := m.New()
	if ic, ok := codec.(*radio.Icom); ok && rc.CIVAddr != 0 {
		ic.Address = byte(rc.CIVAddr)
	}
	var port transport.Port
	var err error
	if strings.HasPrefix(rc.Port, "ws://") || strings.HasPrefix(rc.Port, "wss://") {
		port, err = radio.DialTCI(st.ctx, rc.Port)
	} else {
		port, err = openPort(rc.Port)
	}
	if err != nil {
		return err
	}
	r := radio.New(codec, port, time.Duration(rc.PollMs)*time.Millisecond)
	st.Radios[i] = r
	go func() {
		if err := r.Run(st.ctx); err != nil && st.ctx.Err() == nil {
			st.Session.Events.Publish(EventWarning, fmt.Sprintf("radio %d stopped: %v", i+1, err))
		}
	}()
	go func() {
		for s := range r.Subscribe() {
			s.FreqA += rc.TransverterOffsetKHz * 1000
			b, _ := band.FromKHz(s.FreqA / 1000)
			st.Session.Events.Publish(EventRadio, RadioStatus{Radio: i + 1, State: s, Band: b.Name, Mode: s.Mode.LogMode()})
			st.Broadcast.SendRadio(i+1, s.FreqA, s.TXFreq(), s.Mode.LogMode(), st.Session.Operator(), st.Running(), s.TX, s.Split)
		}
	}()
	return nil
}

func (st *Station) startKeyer(k config.Keyer) error {
	switch k.Type {
	case "", "none":
		return nil
	case "cat":
		if st.Radios[0] == nil {
			return fmt.Errorf("CAT CW needs radio 1")
		}
		st.Keyer = keyer.NewCATKeyer(st.Radios[0], k.WPM)
		return nil
	}
	c, err := transport.ParseConfig(k.Port)
	if err != nil {
		return err
	}
	if k.Type == "winkeyer" {
		c.Baud, c.StopBits = 1200, 2
	}
	p, err := transport.Open(c)
	if err != nil {
		return err
	}
	switch k.Type {
	case "winkeyer":
		w, err := keyer.OpenWinKeyer(p, k.WPM, keyer.WinKeyerMode{Paddle: k.Paddle, PaddleSwap: k.Swap},
			time.Duration(k.PTTLeadMs)*time.Millisecond, time.Duration(k.PTTTailMs)*time.Millisecond)
		if err != nil {
			p.Close()
			return err
		}
		st.Keyer = w
	case "serial":
		st.Keyer = keyer.NewLineKeyer(p, k.KeyRTS, k.PTT, k.WPM)
	default:
		p.Close()
		return fmt.Errorf("unknown keyer type %q", k.Type)
	}
	return nil
}

func (st *Station) startNetwork(cfg config.Settings) error {
	n := cfg.Network
	var err error
	switch n.Mode {
	case "server":
		st.Net, err = network.Serve(st.ctx, n.StationID, n.Addr)
	case "client":
		st.Net, err = network.Join(st.ctx, n.StationID, n.Addr)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	st.Session.StationID = n.StationID
	if !st.Net.IsServer() {
		st.Net.Send(network.Message{Kind: network.KindSyncReq})
	}
	go st.networkLoop()
	return nil
}

func (st *Station) networkLoop() {
	s := st.Session
	for m := range st.Net.Incoming {
		switch m.Kind {
		case network.KindSync:
			if m.QSO != nil {
				s.Merge([]*qso.QSO{m.QSO})
			}
		case network.KindSyncReq:
			st.Net.Send(network.Message{Kind: network.KindSync + "_all", To: m.From, QSOs: s.QSOs()})
		case network.KindSync + "_all":
			s.Merge(m.QSOs)
		case network.KindDelete:
			s.DeleteGUID(m.GUID)
		case network.KindSpot:
			st.BandMap.Add(cluster.Spot{Call: m.Call, FreqKHz: m.FreqKHz, Spotter: m.From, Comment: m.Text, Time: m.Time, Source: "NET"})
		}
		s.Events.Publish(EventNetwork, m)
	}
}

// followQSOs shares and broadcasts new QSOs and updates the band map.
func (st *Station) followQSOs() {
	s := st.Session
	ch := s.Events.Subscribe()
	defer s.Events.Unsubscribe(ch)
	for ev := range ch {
		switch ev.Type {
		case EventQSO:
			q := ev.Data.(*qso.QSO)
			if st.Net != nil && q.OriginStnID == s.StationID {
				st.Net.Send(network.Message{Kind: network.KindSync, QSO: q})
			}
			st.Broadcast.SendContact(s.Def.Name(), s.Station().Call, q)
			st.BandMap.Refresh(time.Now().UTC())
		case EventRescore:
			st.BandMap.Refresh(time.Now().UTC())
		}
		if st.ctx.Err() != nil {
			return
		}
	}
}

func (st *Station) housekeeping(cfg config.Settings) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	lastBackup, lastScore := time.Now(), time.Time{}
	for {
		select {
		case <-st.ctx.Done():
			return
		case now := <-tick.C:
			st.BandMap.Refresh(now.UTC())
			if cfg.AutoBackup.Enabled && now.Sub(lastBackup) >= time.Duration(cfg.AutoBackup.IntervalMin)*time.Minute {
				dir := cfg.AutoBackup.Dir
				if dir == "" {
					dir = filepath.Dir(st.Session.Store.Path())
				}
				if _, err := st.Session.Backup(dir); err != nil {
					st.Session.Events.Publish(EventWarning, "backup: "+err.Error())
				}
				lastBackup = now
			}
			if cfg.LiveScore.Enabled && now.Sub(lastScore) >= time.Duration(cfg.LiveScore.IntervalMin)*time.Minute {
				url := cfg.LiveScore.URL
				if url == "" {
					url = livescore.DefaultURL
				}
				rep := livescore.Build(st.Session.Def, st.Session.Engine, now)
				if err := livescore.Post(st.ctx, url, rep); err != nil {
					st.Session.Events.Publish(EventWarning, "live score: "+err.Error())
				}
				lastScore = now
			}
		}
	}
}

// spotStatus classifies a spot for the band map.
func (st *Station) spotStatus(call string, khz float64) cluster.Status {
	return st.Session.SpotStatus(call, khz)
}

// ConnectCluster connects to a node of cluster.Nodes by name, or to
// "host:port".
func (st *Station) ConnectCluster(name string) error {
	n, ok := cluster.FindNode(name)
	if !ok {
		return fmt.Errorf("unknown cluster node %q: choose one from the list or type host:port", name)
	}
	node := &n
	c, err := cluster.Connect(st.ctx, *node, st.Session.Station().Call)
	if err != nil {
		return err
	}
	st.mu.Lock()
	old := st.cluster
	st.cluster = c
	st.mu.Unlock()
	if old != nil {
		old.Close()
	}
	go func() {
		for line := range c.Lines {
			st.Session.Events.Publish(EventClusterLine, line)
		}
	}()
	go func() {
		for sp := range c.Spots {
			if st.addOwnSpot(sp) {
				st.Session.Events.Publish(EventOwnSpot, sp)
			}
			if e := st.BandMap.Add(sp); e != nil {
				st.Session.Events.Publish(EventSpot, e)
				st.Broadcast.SendSpot(sp.Call, sp.FreqKHz, sp.Spotter, sp.Comment, "", sp.Time)
			}
		}
	}()
	return nil
}

// DisconnectCluster closes the cluster connection, if any.
func (st *Station) DisconnectCluster() {
	st.mu.Lock()
	c := st.cluster
	st.cluster = nil
	st.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

// clusterClient is the cluster connection, or nil.
func (st *Station) clusterClient() *cluster.Client {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.cluster
}

// ClusterConnected reports whether a cluster connection is open.
func (st *Station) ClusterConnected() bool { return st.clusterClient() != nil }

// SendCluster sends a command line to the cluster node.
func (st *Station) SendCluster(line string) error {
	c := st.clusterClient()
	if c == nil {
		return fmt.Errorf("cluster not connected")
	}
	return c.Send(line)
}

// BroadcastLog sends every QSO to the network stations (SYNCALL).
func (st *Station) BroadcastLog() (int, error) {
	if st.Net == nil {
		return 0, fmt.Errorf("network not enabled")
	}
	qsos := st.Session.QSOs()
	for _, q := range qsos {
		if err := st.Net.Send(network.Message{Kind: network.KindSync, QSO: q}); err != nil {
			return 0, err
		}
	}
	return len(qsos), nil
}

// SelfSpotAllowed reports whether the contest allows spotting oneself.
func (st *Station) SelfSpotAllowed() bool { return st.Session.Def.Bool("SELF_SPOT_ALLOWED", false) }

// Spot sends a spot to the cluster and the network.
func (st *Station) Spot(call string, khz float64, comment string) error {
	if strings.EqualFold(call, st.Session.Station().Call) && !st.SelfSpotAllowed() {
		return fmt.Errorf("self spotting is not allowed in this contest")
	}
	if st.Net != nil {
		st.Net.Send(network.Message{Kind: network.KindSpot, Call: call, FreqKHz: khz, Text: comment})
	}
	c := st.clusterClient()
	if c == nil {
		return fmt.Errorf("not connected to a cluster")
	}
	return c.SpotDX(khz, call, comment)
}

// Running reports run (CQ) mode; false is search & pounce.
func (st *Station) Running() bool { st.mu.Lock(); defer st.mu.Unlock(); return st.running }

// SetRunning switches between run and S&P mode.
func (st *Station) SetRunning(on bool) { st.mu.Lock(); st.running = on; st.mu.Unlock() }

// SendMessage sends function key message key via CW keyer or DVK, depending on mode.
// The returned text has control markers ({log}, {f1}…) for the UI to act
// on (macro.SplitControls, macro.Display).
func (st *Station) SendMessage(key string, e Entry) (string, error) {
	text := st.Session.Message(key, !st.Running(), e)
	if band.ModeFamily(e.Mode) == "PH" { // phone modes go to the voice keyer
		if st.DVK == nil {
			return text, fmt.Errorf("no voice keyer configured")
		}
		f := key
		if _, err := fmt.Sscan(key, new(int)); err == nil {
			f = "F" + key
		}
		return text, st.DVK.Play(f)
	}
	if st.Keyer == nil {
		return text, ErrNoKeyer
	}
	var plain strings.Builder
	for _, part := range macro.SplitControls(text) {
		if !strings.HasPrefix(part, "\x00") {
			plain.WriteString(part)
		}
	}
	return text, st.Keyer.Send(strings.TrimSpace(plain.String()))
}

// Errors of the station actions, for front ends to tell apart.
var (
	ErrNoKeyer = errors.New("no CW keyer configured")
	ErrNoRadio = errors.New("radio not connected")
)

// LogEntry logs an entry, taking the frequency (and the mode, when the
// entry has none) from radio 1 when the entry has no frequency.
func (st *Station) LogEntry(e Entry) (*qso.QSO, error) {
	if e.FreqKHz == 0 {
		if rd := st.Radios[0]; rd != nil {
			s := rd.State()
			e.FreqKHz = s.FreqA / 1000
			if e.Mode == "" {
				e.Mode = s.Mode.LogMode()
			}
		}
	}
	return st.Session.Log(e)
}

// SetSpeed sets the CW keyer speed and returns the speed now set.
func (st *Station) SetSpeed(wpm int) (int, error) {
	k := st.Keyer
	if k == nil {
		return 0, ErrNoKeyer
	}
	if err := k.SetSpeed(wpm); err != nil {
		return k.Speed(), err
	}
	return k.Speed(), nil
}

// AdjustSpeed changes the CW keyer speed by delta WPM.
func (st *Station) AdjustSpeed(delta int) (int, error) {
	if st.Keyer == nil {
		return 0, ErrNoKeyer
	}
	return st.SetSpeed(st.Keyer.Speed() + delta)
}

// QSY tunes radio n (1 or 2) to khz and, when mode is set, switches to
// that mode (a radio that cannot is left in its mode).
func (st *Station) QSY(n int, khz float64, mode string) error {
	i := max(0, n-1)
	if i >= len(st.Radios) || st.Radios[i] == nil {
		return fmt.Errorf("radio %d: %w", i+1, ErrNoRadio)
	}
	rd := st.Radios[i]
	if err := rd.SetFreq(0, khz*1000); err != nil {
		return err
	}
	if mode != "" {
		rd.SetMode(radio.Mode(mode))
	}
	return nil
}

// Abort stops CW and voice transmission (Esc).
func (st *Station) Abort() {
	if st.Keyer != nil {
		st.Keyer.Abort()
	}
	if st.DVK != nil {
		st.DVK.Stop()
	}
}

// Turn points the rotator toward the azimuth (or broadcasts it).
func (st *Station) Turn(deg float64) error {
	st.Broadcast.SendDirection("", deg)
	if st.Rotator == nil {
		return fmt.Errorf("no rotator configured")
	}
	return st.Rotator.SetAzimuth(deg)
}

// Close stops all devices.
func (st *Station) Close() {
	st.cancel()
	if st.Keyer != nil {
		st.Keyer.Close()
	}
	st.DisconnectCluster()
	if st.Net != nil {
		st.Net.Close()
	}
	if st.Rotator != nil {
		st.Rotator.Close()
	}
}
