package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	Net       *NetLink // the link to a network server; nil for a log of its own
	Broadcast *network.Broadcaster
	Lookup    *lookup.Cache
	DVK       *audio.DVK
	Recorder  *audio.Recorder // the contest recorder; set up even with no devices chosen

	mu       sync.Mutex
	cluster  *cluster.Client // the DX cluster connection, if any
	running  [2]bool         // run (CQ) mode vs S&P, by radio
	ownSpots []OwnSpot       // spots of our call, for the world map
	// skimmerNoted is when a skimmer spot of our call was last told, by
	// band (spotted).
	skimmerNoted map[string]time.Time
	grids        map[string]gridAnswer // QRZ.com / HamQTH grids by call
	worldMap     *worldmap.Map         // keeps the drawn earth between redraws
	radioNow     [2]*RadioStatus       // each entry line's radio's last status, for views opened later
	vfoModes     [2]radio.Mode         // SO2V: the mode of radio 1's VFO A and B when last received on
	cw           []CWSent              // the messages on the CW line, keyed or still to go; nil unless tracked
	cwAt         int                   // index in cw of the message being keyed; len(cw) when all are
	trackCW      bool                  // the keyer reports its progress and ShowSent is on
	// held is the serial number each entry line has sent and not logged
	// yet, which the other line does not give again (SerialFor).
	held [2]*SentSerial
	// listening is set while the operator hears the other radio during a
	// message (listenOther); listenStereo is the stereo to go back to,
	// listenGen counts the messages, so only the last one gives the audio
	// back.
	listening    bool
	listenStereo bool
	listenGen    int
	// voiceRadio is the index in Radios of the radio the voice keyer
	// keyed last, voiceKeyed whether it is still keyed; voiceSideband the
	// sideband it was on before the voice keyer switched it to data mode
	// for a message, "" when it did not.
	voiceRadio    int
	voiceKeyed    bool
	voiceSideband radio.Mode
	voiceMu       sync.Mutex // one voice PTT change at a time
	ctx           context.Context
	cancel        context.CancelFunc
}

// RadioStatus is published as a "radio" event.
type RadioStatus struct {
	Radio int         `json:"radio"`
	State radio.State `json:"state"`
	Band  string      `json:"band"`
	Mode  string      `json:"mode"`
	// From is the station whose radio this is, when the network server
	// paired this one with it; "" for a radio of our own.
	From string `json:"from,omitempty"`
	// Lost tells that the radio of From is no longer followed; the rest
	// is what it was last.
	Lost bool `json:"lost,omitempty"`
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
	st := &Station{Session: s, Settings: cfg, ctx: ctx, cancel: cancel, running: [2]bool{true, false}, worldMap: worldmap.New()}
	st.SO2R = so2r.NewState(nil)
	age := time.Duration(cfg.Cluster.SpotAgeMin) * time.Minute
	st.BandMap = cluster.NewBandMap(age, st.spotStatus)
	warn := func(format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		log.Print(msg)
		s.Events.Publish(EventWarning, msg)
	}
	// Before the radios: a radio's first answer, which can come within
	// milliseconds, is broadcast at once.
	ss, netErr := loadSyncState(SyncPath(s.Store.Path()))
	if netErr == nil {
		s.StationID = cfg.Network.StationID
	}
	st.Broadcast = &network.Broadcaster{App: "OpenLog", Station: s.StationID}
	st.Broadcast.Radio, _ = network.DialBroadcast(cfg.Broadcast.Radio)
	st.Broadcast.Spots, _ = network.DialBroadcast(cfg.Broadcast.Spots)
	st.Broadcast.QSOs, _ = network.DialBroadcast(cfg.Broadcast.QSOs)
	st.Broadcast.Direction, _ = network.DialBroadcast(cfg.Broadcast.Direction)
	for i, rc := range cfg.Radios {
		if rc.Model == "" || i == 1 && st.SO2V() {
			continue // in SO2V the second entry line is radio 1's VFO B
		}
		if err := st.startRadio(i, rc); err != nil {
			warn("radio %d: %v", i+1, err)
		}
	}
	if err := st.startKeyer(cfg.Keyer); err != nil {
		warn("keyer: %v", err)
	}
	// The radios already use st.SO2R: the controller goes into it.
	switch {
	case st.SO2V() && st.Radios[0] != nil:
		st.SO2R.SetController(&vfoSwitch{r: st.Radios[0]})
	case cfg.SO2R.Type == "otrsp":
		if p, err := openPort(cfg.SO2R.Port); err != nil {
			warn("SO2R: %v", err)
		} else if o, err := so2r.OpenOTRSP(p); err != nil {
			p.Close()
			warn("SO2R: %v", err)
		} else {
			st.SO2R.SetController(o)
		}
	}
	for _, rs := range st.RadioStatuses() { // bands said before the controller was there
		st.SO2R.SetBand(rs.Radio, rs.Band)
	}
	if err := st.SO2R.Sync(); err != nil { // transmit on radio 1, hear it
		warn("SO2R: %v", err)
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
	switch cfg.Lookup.Service {
	case "qrz":
		st.Lookup = &lookup.Cache{Service: &lookup.QRZ{User: cfg.Lookup.User, Password: cfg.Lookup.Password}, Store: answers}
	case "hamqth":
		st.Lookup = &lookup.Cache{Service: &lookup.HamQTH{User: cfg.Lookup.User, Password: cfg.Lookup.Password}, Store: answers}
	}
	if cfg.DVK.Dir != "" {
		dataMode := cfg.DVK.DataMode
		st.DVK = &audio.DVK{Dir: cfg.DVK.Dir, Player: cfg.DVK.Player, PTT: func(on bool) error { return st.voicePTT(on, dataMode) }}
	}
	st.Recorder = newRecorder(s, cfg)
	if cfg.Recorder.AutoStart {
		if err := st.Recorder.Start(); err != nil {
			warn("recorder: %v", err)
		}
	}
	switch {
	case netErr == nil && !network.ValidStationID(s.StationID):
		warn("network: set a station ID (Settings → Network) to connect to the server")
	case netErr == nil:
		st.Net = startNetLink(st, ss, network.Hello{Station: s.StationID, Client: ss.Client, Operator: s.Operator(),
			Password: NetworkPassword(ss.Epoch)})
	case !errors.Is(netErr, os.ErrNotExist):
		warn("network: %v", netErr)
	}
	// A networked station gets its spots from the server's clusters,
	// filtered there.
	if st.Net == nil {
		st.BandMap.SetFilter(cfg.Cluster.HideModes)
	}
	if st.Net == nil && cfg.Cluster.AutoConnect && cfg.Cluster.Node != "" {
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

// radioPortConfig is the transport for a radio: its port, with the serial
// settings applied. A setting left at its default takes the model's: the
// rate named in the port, else the radio's factory rate, and RTS raised for
// radios that need it.
func radioPortConfig(m radio.Model, rc config.Radio) (transport.Config, error) {
	c, err := transport.ParseConfig(rc.Port)
	if err != nil || c.Kind != "serial" {
		return c, err
	}
	switch {
	case rc.Baud > 0:
		c.Baud = rc.Baud
	case c.Baud == 0:
		c.Baud = m.Baud
	}
	if rc.DataBits > 0 {
		c.DataBits = rc.DataBits
	}
	if rc.StopBits > 0 {
		c.StopBits = rc.StopBits
	}
	switch rc.Parity {
	case config.ParityEven:
		c.Parity = "E"
	case config.ParityOdd:
		c.Parity = "O"
	}
	c.RTS = lineOn(rc.RTS, m.RTS)
	c.DTR = lineOn(rc.DTR, false)
	return c, nil
}

// lineOn resolves a control line setting; def is the model's default.
func lineOn(setting string, def bool) bool {
	switch setting {
	case config.LineOn:
		return true
	case config.LineOff:
		return false
	}
	return def
}

// radioAnswerWait is how long a radio has to answer its first poll before
// the operator is warned.
var radioAnswerWait = 5 * time.Second

// watchRadioAnswer warns once when radio i has not answered a poll within
// radioAnswerWait: the port opened, but the rate or the radio's CAT
// settings do not match.
func (st *Station) watchRadioAnswer(i int, r *radio.Radio, spec string) {
	select {
	case <-st.ctx.Done():
		return
	case <-time.After(radioAnswerWait):
	}
	if r.State().Updated.IsZero() {
		st.Session.Events.Publish(EventWarning, fmt.Sprintf(
			"radio %d (%s) does not answer on %s: the baud rate in Settings → Radio %d must match the radio's CAT rate menu",
			i+1, r.Codec().Name(), spec, i+1))
	}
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
		var c transport.Config
		if c, err = radioPortConfig(m, rc); err == nil {
			port, err = transport.Open(c)
		}
	}
	if err != nil {
		return err
	}
	r := radio.New(codec, port, time.Duration(rc.PollMs)*time.Millisecond)
	st.Radios[i] = r
	// Before the radio runs: its first answer may be its only change.
	states := r.Subscribe()
	go func() {
		if err := r.Run(st.ctx); err != nil && st.ctx.Err() == nil {
			st.Session.Events.Publish(EventWarning, fmt.Sprintf("radio %d stopped: %v", i+1, err))
		}
	}()
	go st.watchRadioAnswer(i, r, rc.Port)
	go func() {
		for s := range states {
			for _, rs := range st.lineStatuses(i, st.shownState(i, s), rc.TransverterOffsetKHz) {
				st.mu.Lock()
				st.radioNow[rs.Radio-1] = &rs
				st.mu.Unlock()
				st.Session.Events.Publish(EventRadio, rs)
				if err := st.SO2R.SetBand(rs.Radio, rs.Band); err != nil {
					st.Session.Events.Publish(EventWarning, "SO2R: "+err.Error())
				}
				s, f := rs.State, st.Focus()
				st.Broadcast.SendRadio(network.RadioInfo{RadioNr: rs.Radio, Freq: int64(s.FreqA / 10), TXFreq: int64(s.TXFreq() / 10),
					Mode: rs.Mode, OpCall: st.Session.Operator(), IsRunning: st.Running(rs.Radio),
					FocusRadioNr: f.Line, ActiveRadioNr: f.TX, IsStereo: f.Stereo, IsTransmitting: s.TX, IsSplit: s.Split})
			}
		}
	}()
	return nil
}

func (st *Station) startKeyer(k config.Keyer) error {
	switch k.Type {
	case "", "none":
		return nil
	case "cat":
		if st.Radios[0] == nil && st.Radios[1] == nil {
			return fmt.Errorf("CAT CW needs a radio")
		}
		ck := keyer.NewCATKeyer(catTX{st}, k.WPM)
		ck.SetSpeed(k.WPM) // the radio's keyer starts at our speed; a radio that cannot keeps its own
		st.Keyer = ck
		return nil // the radio does not say what it has sent: no CW line
	}
	defer st.trackKeyer(k)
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

// followQSOs broadcasts new QSOs (N1MM UDP) and updates the band map.
func (st *Station) followQSOs() {
	s := st.Session
	ch := s.Events.Subscribe()
	defer s.Events.Unsubscribe(ch)
	for {
		var ev Event
		select {
		case <-st.ctx.Done():
			return
		case ev = <-ch:
		}
		if st.ctx.Err() != nil {
			return // both were ready
		}
		switch ev.Type {
		case EventQSO:
			q := ev.Data.(*qso.QSO)
			st.Broadcast.SendContact(s.Def.Name(), s.Station().Call, q)
			st.BandMap.Refresh(time.Now().UTC())
		case EventRescore:
			st.BandMap.Refresh(time.Now().UTC())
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
			if cfg.AutoBackup.Due(now, lastBackup) {
				dir := cfg.AutoBackup.Dir
				if dir == "" {
					dir = filepath.Dir(st.Session.Store.Path())
				}
				if _, err := st.Session.AutoBackup(dir, ""); err != nil {
					st.Session.Events.Publish(EventWarning, "backup: "+err.Error())
				}
				lastBackup = now
			}
			if st.Net == nil && cfg.LiveScore.Due(now, lastScore) {
				rep := st.Session.LiveScore(now)
				if err := livescore.Post(st.ctx, cfg.LiveScore.URL, rep); err != nil {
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

// ErrClusterOnServer is ConnectCluster's answer on a network server,
// which connects to the clusters for every station.
var ErrClusterOnServer = errors.New("on a network server the server connects to the clusters (its Clusters tab)")

// ConnectCluster connects to a node of cluster.Nodes by name, or to
// "host:port". A station on a network server does not: its spots come
// from the server (ErrClusterOnServer).
func (st *Station) ConnectCluster(name string) error {
	if st.Net != nil {
		return ErrClusterOnServer
	}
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
			st.ownSpot(sp, time.Now())
			if e := st.BandMap.Add(sp); e != nil {
				st.Session.Events.Publish(EventSpot, e)
				st.Broadcast.SendSpot(sp.Call, sp.FreqKHz, sp.Spotter, sp.Comment, "", sp.Time)
			}
		}
	}()
	return nil
}

// ClearBandMap removes every spot from the band map.
func (st *Station) ClearBandMap() {
	for _, e := range st.BandMap.All() {
		st.BandMap.Remove(e.Band, e.Call)
	}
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

// ClusterVia is the Cluster window's text on a network server (where the
// spots come from, NetLink.ClusterText), "" on none.
func (st *Station) ClusterVia() string {
	if st.Net == nil {
		return ""
	}
	return st.Net.ClusterText()
}

// ClusterConnected reports whether a cluster connection is open.
func (st *Station) ClusterConnected() bool { return st.clusterClient() != nil }

// SendCluster sends a command line to the cluster node; on a network
// server, to the server's first cluster.
func (st *Station) SendCluster(line string) error {
	if st.Net != nil {
		return st.Net.ClusterCmd("", line)
	}
	c := st.clusterClient()
	if c == nil {
		return fmt.Errorf("cluster not connected")
	}
	return c.Send(line)
}

// Resync compares the whole log with the network server's (SYNCALL).
func (st *Station) Resync() error {
	if st.Net == nil {
		return errors.New("this log is not on a network server: join one from the log chooser")
	}
	return st.Net.Resync()
}

// SelfSpotAllowed reports whether the contest allows spotting oneself.
func (st *Station) SelfSpotAllowed() bool { return st.Session.Def.Bool("SELF_SPOT_ALLOWED", false) }

// Spot sends a spot to the cluster and the network.
func (st *Station) Spot(call string, khz float64, comment string) error {
	if strings.EqualFold(call, st.Session.Station().Call) && !st.SelfSpotAllowed() {
		return fmt.Errorf("self spotting is not allowed in this contest")
	}
	if st.Net != nil {
		return st.Net.Spot(call, khz, comment)
	}
	c := st.clusterClient()
	if c == nil {
		return fmt.Errorf("not connected to a cluster")
	}
	return c.SpotDX(khz, call, comment)
}

// Running reports whether radio n (1 or 2) is in run (CQ) mode; false is
// search & pounce. Radio 1 starts in run mode, radio 2 in S&P.
func (st *Station) Running(n int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.running[radioIndex(n)]
}

// SetRunning switches radio n (1 or 2) between run and S&P mode.
func (st *Station) SetRunning(n int, on bool) {
	st.mu.Lock()
	st.running[radioIndex(n)] = on
	st.mu.Unlock()
}

// SendMessage sends function key message key via CW keyer or DVK, depending on mode,
// on the entry's radio.
// The returned text has control markers ({log}, {f1}…) for the UI to act
// on (macro.SplitControls, macro.Display).
func (st *Station) SendMessage(key string, e Entry) (string, error) {
	n := so2r.Num(e.Radio)
	text := st.Session.MessageWith(key, !st.Running(n), e, st.otherRadio(n))
	if err := st.transmitOn(n); err != nil {
		return text, fmt.Errorf("SO2R: %w", err)
	}
	st.HoldSerial(e)
	sent, err := st.send(key, text, e)
	if sent && err == nil {
		st.listenOther(n)
	}
	return text, err
}

// otherRadio resolves {otherfreq}: the frequency of the other entry
// line's radio than n, in kHz, "" with one line or before it answers.
func (st *Station) otherRadio(n int) macro.Resolver {
	return func(name string) (string, bool) {
		if name != "otherfreq" {
			return "", false
		}
		if st.Lines() < 2 {
			return "", true
		}
		khz, _, ok := st.rigNow(so2r.Other(n))
		if !ok {
			return "", true
		}
		return strconv.FormatFloat(khz, 'f', 1, 64), true
	}
}

// send sends message text (function key key) for entry e on the voice
// keyer or the CW keyer, and reports whether anything went out.
func (st *Station) send(key, text string, e Entry) (bool, error) {
	if band.ModeFamily(e.Mode) == "PH" { // phone modes go to the voice keyer
		if st.DVK == nil {
			return false, fmt.Errorf("no voice keyer configured")
		}
		f := key
		if _, err := fmt.Sscan(key, new(int)); err == nil {
			f = "F" + key
		}
		return true, st.DVK.Play(f)
	}
	if st.Keyer == nil {
		return false, ErrNoKeyer
	}
	var plain strings.Builder
	for _, part := range macro.SplitControls(text) {
		if !strings.HasPrefix(part, "\x00") {
			plain.WriteString(part)
		}
	}
	cw := strings.TrimSpace(plain.String())
	if cw == "" {
		return false, nil // only markers ({log}): nothing to key
	}
	st.cwQueued(cw)
	return true, st.Keyer.Send(cw)
}

// CWSent is the CW line: the messages the keyer is sending, one after
// another, and how many of its characters (runes) are keyed; an empty
// Text means nothing is being sent. It is published as a "cw" event.
type CWSent struct {
	Text string `json:"text"`
	Sent int    `json:"sent"`
}

// trackKeyer shows the CW line for a keyer that reports its progress,
// unless the settings turn it off.
func (st *Station) trackKeyer(k config.Keyer) {
	if t, ok := st.Keyer.(keyer.Tracker); ok && k.ShowSent {
		st.trackCW = true
		t.OnSent(st.cwKeyed)
	}
}

// ShowsCW reports whether the CW line is shown: a keyer that reports
// what it has sent, with Keyer → Show the CW being sent on.
func (st *Station) ShowsCW() bool { st.mu.Lock(); defer st.mu.Unlock(); return st.trackCW }

// cwQueued adds a message about to be keyed to the CW line: after the
// ones still being sent (F4 twice shows the call twice), or as a new
// line when all of them are keyed.
func (st *Station) cwQueued(cw string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.trackCW {
		return
	}
	if st.cwAt >= len(st.cw) {
		st.cw, st.cwAt = nil, 0
	}
	st.cw = append(st.cw, CWSent{Text: keyer.Plain(cw)})
	st.Session.Events.Publish(EventCW, st.cwLineLocked())
}

// cwKeyed takes n keyed characters off the messages being sent
// (keyer.Tracker), from one message into the next, and publishes the
// line.
func (st *Station) cwKeyed(n int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if n <= 0 || st.cwAt >= len(st.cw) {
		return
	}
	for n > 0 && st.cwAt < len(st.cw) {
		head := &st.cw[st.cwAt]
		take := min(n, len([]rune(head.Text))-head.Sent)
		head.Sent += take
		n -= take
		if head.Sent == len([]rune(head.Text)) {
			st.cwAt++
		}
	}
	st.Session.Events.Publish(EventCW, st.cwLineLocked())
}

// cwLineLocked joins the messages on the CW line with a space between
// them; the space after a keyed message counts as keyed.
func (st *Station) cwLineLocked() CWSent {
	var line CWSent
	var text strings.Builder
	for i, m := range st.cw {
		if i > 0 {
			text.WriteByte(' ')
			if i <= st.cwAt {
				line.Sent++
			}
		}
		text.WriteString(m.Text)
		line.Sent += m.Sent
	}
	line.Text = text.String()
	return line
}

// cwStopped clears the CW line: Esc, or the keyer going away.
func (st *Station) cwStopped() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.cw != nil {
		st.cw, st.cwAt = nil, 0
		st.Session.Events.Publish(EventCW, CWSent{})
	}
}

// Errors of the station actions, for front ends to tell apart.
var (
	ErrNoKeyer = errors.New("no CW keyer configured")
	ErrNoRadio = errors.New("radio not connected")
)

// LogEntry logs an entry, taking the frequency (and the mode, when the
// entry has none) from the entry's radio when the entry has no frequency.
// While the recorder runs the QSO is tagged with its place in the
// recording.
func (st *Station) LogEntry(e Entry) (*qso.QSO, error) {
	if st.Recorder != nil {
		if idx, sec, ok := st.Recorder.Position(); ok {
			e.RecFile, e.RecPos = idx, sec
		}
	}
	q, err := st.Session.Log(st.entryFreq(e))
	if err == nil {
		st.ReleaseSerial(e.Radio)
	}
	return q, err
}

// voicePTT keys the transmitting radio for a voice message (on) and
// unkeys the radio it keyed after, also when the other radio transmits
// meanwhile. A message started on the other radio while one plays (the
// voice keyer gives no off between them) unkeys the first radio. With
// dataMode an LSB or USB radio is first switched to that sideband's data
// mode (USB-D), where radios such as the IC-7600 take the computer's
// audio, and back to the sideband after the message.
func (st *Station) voicePTT(on, dataMode bool) error {
	st.voiceMu.Lock()
	defer st.voiceMu.Unlock()
	to := st.rig(st.Focus().TX).i
	st.mu.Lock()
	keyed, from := st.voiceKeyed, st.voiceRadio
	st.mu.Unlock()
	if !on {
		return st.voiceOff()
	}
	if keyed && from != to {
		st.voiceOff()
	}
	r := st.Radios[to]
	if r == nil {
		return nil
	}
	st.mu.Lock()
	st.voiceRadio, st.voiceKeyed = to, true
	sb := st.voiceSideband
	st.mu.Unlock()
	if m := r.State().Mode; dataMode && sb == "" && (m == radio.LSB || m == radio.USB) {
		if err := r.SetDataMode(m, true); err != nil {
			st.Session.Events.Publish(EventWarning, "voice keyer: data mode: "+err.Error())
		} else {
			st.setVoiceSideband(m)
		}
	}
	return r.SetPTT(true)
}

// voiceOff unkeys the radio the voice keyer keyed and puts it back from
// data mode. The caller holds voiceMu.
func (st *Station) voiceOff() error {
	st.mu.Lock()
	i, sb := st.voiceRadio, st.voiceSideband
	st.voiceKeyed = false
	st.mu.Unlock()
	r := st.Radios[i]
	if r == nil {
		return nil
	}
	err := r.SetPTT(false)
	if sb != "" {
		if derr := r.SetDataMode(sb, false); derr != nil {
			st.Session.Events.Publish(EventWarning, "voice keyer: back to "+string(sb)+": "+derr.Error())
		}
		st.setVoiceSideband("")
	}
	return err
}

func (st *Station) setVoiceSideband(m radio.Mode) {
	st.mu.Lock()
	st.voiceSideband = m
	st.mu.Unlock()
}

// shownState is radio i's state as the log takes it: while the voice
// keyer has the radio in data mode for a message, still the sideband it
// was on, so a QSO logged meanwhile is SSB.
func (st *Station) shownState(i int, s radio.State) radio.State {
	st.mu.Lock()
	sb, vi := st.voiceSideband, st.voiceRadio
	st.mu.Unlock()
	if i == vi && sb != "" && (s.Mode == radio.Data || s.Mode == radio.DataR) {
		s.Mode = sb
	}
	return s
}

// SerialFor is Session.SerialFor with the frequency LogEntry would take.
// A number the other entry line has sent and not logged yet is not given
// again: this line counts on from it. On a network the server reserves a
// number for each line, so one it reserved is taken as it is.
func (st *Station) SerialFor(e Entry) *SentSerial {
	got := st.Session.SerialFor(st.entryFreq(e))
	if got == e.Sent || got.Reserved {
		return got
	}
	st.mu.Lock()
	other := st.held[radioIndex(so2r.Other(e.Radio))]
	st.mu.Unlock()
	if other != nil && other.Key == got.Key && other.Nr >= got.Nr {
		return &SentSerial{Nr: other.Nr + 1, Key: got.Key}
	}
	return got
}

// HoldSerial keeps e.Sent, the serial number entry line e.Radio sends,
// from the other line (SerialFor) until the line logs its QSO or lets the
// number go (ReleaseSerial). SendMessage holds it; a front end holds it
// as soon as it picks it, so that the other line picking next, while the
// message is still on its way, already counts on from it.
func (st *Station) HoldSerial(e Entry) {
	if e.Sent == nil {
		return
	}
	st.mu.Lock()
	st.held[radioIndex(e.Radio)] = e.Sent
	st.mu.Unlock()
}

// ReleaseSerial lets entry line n's held serial number go: the line was
// wiped, or logged its QSO.
func (st *Station) ReleaseSerial(n int) {
	st.mu.Lock()
	st.held[radioIndex(n)] = nil
	st.mu.Unlock()
}

// lineStatuses are the statuses of the entry lines that radio i's state s
// gives, with the frequency on the air (offKHz is its transverter
// offset). A line's state has the frequency it receives on as FreqA (and
// ActiveVFO 0). In SO2V radio 1 gives two: VFO A as line 1's and VFO B
// as line 2's, each with its VFO's mode and transmitting only on its VFO.
func (st *Station) lineStatuses(i int, s radio.State, offKHz float64) []RadioStatus {
	status := func(n int, s radio.State) RadioStatus {
		b, _ := band.FromKHz(s.FreqA / 1000)
		return RadioStatus{Radio: n, State: s, Band: b.Name, Mode: s.Mode.LogMode()}
	}
	off := offKHz * 1000
	plus := func(hz float64) float64 {
		if hz == 0 {
			return 0
		}
		return hz + off
	}
	if i != 0 || !st.SO2V() {
		rx, other := s.FreqA, s.FreqB
		if s.ActiveVFO == 1 && s.FreqB > 0 {
			rx, other = s.FreqB, s.FreqA
		}
		s.FreqA, s.FreqB, s.ActiveVFO = plus(rx), plus(other), 0
		return []RadioStatus{status(i+1, s)}
	}
	vfo := func(n int) radio.State {
		v := s
		v.FreqA, v.FreqB, v.ActiveVFO, v.Split = plus(s.Freq(n)), 0, 0, false
		v.TX, v.Mode = s.TX && s.TXVFO() == n, st.vfoMode(0, n, s)
		return v
	}
	out := []RadioStatus{status(1, vfo(0))}
	if s.FreqB > 0 {
		out = append(out, status(2, vfo(1)))
	}
	return out
}

// vfoMode is the mode of radio i's VFO vfo in state s. A radio says the
// mode of the VFO it receives on only, so in SO2V the other VFO has the
// mode it had when it was last received on (the radio's until then).
func (st *Station) vfoMode(i, vfo int, s radio.State) radio.Mode {
	if i != 0 || !st.SO2V() {
		return s.Mode
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if vfo == s.ActiveVFO {
		st.vfoModes[vfo] = s.Mode
		return s.Mode
	}
	if m := st.vfoModes[vfo]; m != "" {
		return m
	}
	return s.Mode
}

// entryFreq fills in an entry's frequency, and its mode when it has none,
// from the entry's radio when the entry has no frequency.
func (st *Station) entryFreq(e Entry) Entry {
	if e.FreqKHz == 0 {
		if khz, mode, ok := st.rigNow(e.Radio); ok {
			e.FreqKHz = khz
			if e.Mode == "" {
				e.Mode = mode
			}
		} else if rs := st.followed(); rs != nil && radioIndex(e.Radio) == 0 {
			e.FreqKHz = rs.State.FreqA / 1000
			if e.Mode == "" {
				e.Mode = rs.Mode
			}
		}
	}
	return e
}

// Typing passes the call being typed in the entry line to the partner
// stations (multi-op; network.Partners); without a network it does nothing.
func (st *Station) Typing(call string) {
	if st.Net != nil {
		st.Net.Typing(call)
	}
}

// Partners lists the partner stations and what each is typing; none
// without a network or a pairing.
func (st *Station) Partners() []PartnerCall {
	if st.Net == nil {
		return nil
	}
	return st.Net.Partners()
}

// lineTX reports whether entry line n's own radio (or VFO) transmits.
func (st *Station) lineTX(n int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	rs := st.radioNow[radioIndex(n)]
	return rs != nil && rs.From == "" && rs.State.TX
}

// followed is the radio of the station this one is paired with, or nil.
func (st *Station) followed() *RadioStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	if rs := st.radioNow[0]; rs != nil && rs.From != "" {
		return rs
	}
	return nil
}

// followRadio takes the frequency and mode of the station that the server
// paired this one (self) with as radio 1's, from the server's station
// list. A radio of our own always comes first. The front ends hear of it
// only when it changed, so a frequency typed meanwhile stays until then.
func (st *Station) followRadio(self string, list []network.StationInfo) {
	if st.Radios[0] != nil {
		return
	}
	find := func(id string) (in network.StationInfo) {
		if i := slices.IndexFunc(list, func(s network.StationInfo) bool { return s.ID == id }); i >= 0 {
			in = list[i]
		}
		return in
	}
	var now *RadioStatus
	// A station without a radio reports no mode: its frequency is only a
	// guess, not worth following.
	if from := find(self).RadioFrom; from != "" {
		if in := find(from); in.Online && in.Mode != "" && in.FreqHz > 0 {
			now = &RadioStatus{Radio: 1, From: from, Band: in.Band, Mode: in.Mode,
				State: radio.State{FreqA: float64(in.FreqHz), Mode: radio.Mode(in.Mode), Updated: time.Now()}}
		}
	}
	st.mu.Lock()
	old := st.radioNow[0]
	st.radioNow[0] = now
	st.mu.Unlock()
	switch {
	case now != nil:
		if old == nil || old.From != now.From || old.State.FreqA != now.State.FreqA || old.Mode != now.Mode {
			st.Session.Events.Publish(EventRadio, *now)
		}
	case old != nil:
		lost := *old
		lost.Lost = true
		st.Session.Events.Publish(EventRadio, lost)
		st.Session.Events.Publish(EventWarning, "the radio of "+old.From+" is no longer followed: check the frequency and mode")
	}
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

// Abort stops CW and voice transmission (Esc).
func (st *Station) Abort() {
	if st.Keyer != nil {
		st.Keyer.Abort()
		st.cwStopped()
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
// RadioStatuses returns the last status of each radio that has answered.
// Radio events come only on a change, so a view opened after a radio
// settled shows these first.
func (st *Station) RadioStatuses() []RadioStatus {
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []RadioStatus
	for _, rs := range st.radioNow {
		if rs != nil {
			out = append(out, *rs)
		}
	}
	return out
}

func (st *Station) Close() {
	if st.Net != nil {
		st.Net.Close()
	}
	st.cancel()
	if st.Recorder != nil {
		st.Recorder.Stop() // finishes the file
	}
	for _, r := range st.Radios {
		if r != nil {
			r.Close() // frees the port for the station that replaces this one
		}
	}
	if st.Keyer != nil {
		st.Keyer.Close()
		st.cwStopped()
	}
	st.SO2R.Close()
	st.DisconnectCluster()
	if st.Rotator != nil {
		st.Rotator.Close()
	}
	st.Broadcast.Close()
}
