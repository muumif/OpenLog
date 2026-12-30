// Package network is the multi-op link between OpenLog stations and an
// OpenLog server (cmd/openlog-server): its messages, the connection
// they travel on (JSON lines over TCP), the password handshake and LAN
// discovery. It also sends the N1MM Logger+ compatible UDP broadcasts
// (broadcast.go), which are unrelated to the server.
//
// The protocol is described in docs/NETWORK.md.
package network

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// Proto is the protocol version; a server rejects any other.
const Proto = 2

// Network defaults.
const (
	DefaultPort = 9888 // TCP port of the server, and UDP port of discovery
	// DiscoveryPort is where servers answer discovery probes (UDP).
	DiscoveryPort = 9888
	// PingInterval is how often both ends send a ping.
	PingInterval = 5 * time.Second
	// DeadAfter is how long a connection may stay silent before it is
	// taken as lost.
	DeadAfter = 15 * time.Second
	// HandshakeTimeout bounds the handshake.
	HandshakeTimeout = 10 * time.Second
)

var stationIDRe = regexp.MustCompile(`^[A-Z0-9_]{1,20}$`)

// ValidStationID checks a station ID: 1–20 of A-Z, 0-9 and _.
func ValidStationID(id string) bool { return stationIDRe.MatchString(id) }

// Kind identifies a message type.
type Kind string

// Message kinds. "C→S" is client to server, "S→C" server to client.
const (
	KindChallenge Kind = "challenge" // S→C: Proto, Nonce, Auth, Server
	KindHello     Kind = "hello"     // C→S: Proto, Station, Client, Operator, MAC
	KindWelcome   Kind = "welcome"   // S→C: Server, Header, Chat, Stations
	KindReject    Kind = "reject"    // S→C: Reason; the server then closes
	KindHeader    Kind = "header"    // S→C: Header (station data changed)

	KindResume   Kind = "resume"   // C→S: Epoch, Seq (last seen): send changes after Seq
	KindDigest   Kind = "digest"   // C→S: Revs (every local QSO): full repair
	KindCatchUp  Kind = "catchup"  // S→C: Changes, Want, Seq (server's seq now); the first also Spots. More: only Changes, the rest follows
	KindPut      Kind = "qso_put"  // C→S: QSO, BaseRev
	KindDel      Kind = "qso_del"  // C→S: GUID, BaseRev
	KindAck      Kind = "ack"      // S→C: GUID, Rev, Seq (0: nothing new)
	KindChange   Kind = "change"   // S→C: Change (another station's change)
	KindConflict Kind = "conflict" // S→C: GUID, Change (the server's version)
	KindRefused  Kind = "refused"  // S→C: GUID, Reason (not saved: send it again later)

	KindInfo        Kind = "info"         // C→S: Info (band, mode, freq …)
	KindStations    Kind = "stations"     // S→C: Stations
	KindChat        Kind = "chat"         // both: Chat
	KindSpot        Kind = "spot"         // both: Spot
	KindClusterLine Kind = "cluster_line" // S→C: Node, Text
	KindClusterCmd  Kind = "cluster_cmd"  // C→S: Node, Text
	KindClusters    Kind = "clusters"     // S→C: Clusters, the state of the server's cluster connections when it changes
	KindNumberReq   Kind = "nr_req"       // C→S: Band, Mode, ReqID
	KindNumber      Kind = "nr"           // S→C: ReqID, Nr
	KindTyping      Kind = "typing"       // C→S: Text (the call being typed); S→C to its partners: Station, Text
	KindPing        Kind = "ping"
	KindPong        Kind = "pong"
)

// Message is the envelope of all traffic: one JSON object per line.
// Which fields are set depends on Kind (see the Kind constants).
type Message struct {
	Kind Kind `json:"k"`

	Proto    int    `json:"proto,omitempty"`
	Nonce    string `json:"nonce,omitempty"`
	Auth     bool   `json:"auth,omitempty"`
	MAC      string `json:"mac,omitempty"`
	Station  string `json:"stn,omitempty"`
	Client   string `json:"client,omitempty"` // a station's copy of the log, kept across station ID changes
	Operator string `json:"op,omitempty"`
	Reason   string `json:"reason,omitempty"`

	Server   *ServerInfo       `json:"server,omitempty"`
	Header   map[string]string `json:"header,omitempty"`
	Chat     []ChatMsg         `json:"chat,omitempty"`
	Stations []StationInfo     `json:"stations,omitempty"`
	Info     *StationInfo      `json:"info,omitempty"`
	Spot     *Spot             `json:"spot,omitempty"`
	Spots    []Spot            `json:"spots,omitempty"`

	Epoch   string   `json:"epoch,omitempty"`
	Seq     int64    `json:"seq,omitempty"`
	Rev     int64    `json:"rev,omitempty"`
	BaseRev int64    `json:"base,omitempty"`
	GUID    string   `json:"guid,omitempty"`
	QSO     *WireQSO `json:"qso,omitempty"`
	Change  *Change  `json:"change,omitempty"`
	Changes []Change `json:"changes,omitempty"`
	Revs    []RevOf  `json:"revs,omitempty"`
	Want    []string `json:"want,omitempty"`
	More    bool     `json:"more,omitempty"`

	// Clusters is the state of the server's cluster connections, in the
	// welcome and in KindClusters; empty (not nil) when it has none.
	Clusters []ClusterState `json:"clusters,omitzero"`

	Node  string `json:"node,omitempty"`
	Text  string `json:"text,omitempty"`
	Band  string `json:"band,omitempty"`
	Mode  string `json:"mode,omitempty"`
	ReqID int64  `json:"req,omitempty"`
	Nr    int    `json:"nr,omitempty"`
}

// ServerInfo describes a server: in the welcome, and as the answer to a
// discovery probe.
type ServerInfo struct {
	Proto    int    `json:"proto"`
	Name     string `json:"name"`
	Epoch    string `json:"epoch"`          // identifies the server's log
	LogName  string `json:"log"`            // the log's file name without extension
	Contest  string `json:"contest"`        // CONTESTNAME
	Port     int    `json:"port"`           // TCP port
	Auth     bool   `json:"auth"`           // a password is needed
	Stations int    `json:"stations"`       // stations connected
	QSOs     int    `json:"qsos"`           // QSOs in the log
	Addr     string `json:"addr,omitempty"` // host:port, filled in by Discover
}

// Change is one accepted change of the server's log.
type Change struct {
	Seq  int64    `json:"seq"`
	By   string   `json:"by,omitempty"` // station that made it
	Del  bool     `json:"del,omitempty"`
	GUID string   `json:"guid"`
	QSO  *WireQSO `json:"qso,omitempty"` // nil for a delete
}

// RevOf is a QSO's GUID and the revision a station holds of it.
type RevOf struct {
	GUID string `json:"g"`
	Rev  int64  `json:"r"`
}

// ChatMsg is one network chat line.
type ChatMsg struct {
	Time time.Time `json:"time"`
	From string    `json:"from"`
	To   string    `json:"to,omitempty"` // "" is everyone
	Text string    `json:"text"`
}

// ChatText is the chat as the station's Network window and the server
// window show it, a line a message: "15:04 SM5A→K1ZZ: text".
func ChatText(msgs []ChatMsg) string {
	var b strings.Builder
	for i, m := range msgs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(m.Time.UTC().Format("15:04") + " " + m.From)
		if m.To != "" {
			b.WriteString("→" + m.To)
		}
		b.WriteString(": " + m.Text)
	}
	return b.String()
}

// StationInfo is what a station reports about itself, shown in the
// Network window.
type StationInfo struct {
	ID       string    `json:"id"`
	Operator string    `json:"op"`
	Band     string    `json:"band"`
	Mode     string    `json:"mode"`
	FreqHz   int64     `json:"freq_hz"`
	Running  bool      `json:"run"`
	TX       bool      `json:"tx"`
	QSOs     int       `json:"qsos"` // QSOs this station logged
	Seen     time.Time `json:"seen"`
	Addr     string    `json:"addr,omitempty"` // filled in by the server
	Online   bool      `json:"online"`
	// RadioFrom is the station whose radio this one follows (frequency
	// and mode), "" for none. Set by the server.
	RadioFrom string `json:"radio_from,omitempty"`
	// The second radio of a station working two (SO2R, or radio 1's
	// VFO B in SO2V): its band, mode, frequency, run or S&P and whether
	// it transmits. Empty for a station with one; Band, Mode, FreqHz,
	// Running and TX are the first radio's.
	Band2    string `json:"band2,omitempty"`
	Mode2    string `json:"mode2,omitempty"`
	FreqHz2  int64  `json:"freq_hz2,omitempty"`
	Running2 bool   `json:"run2,omitempty"`
	TX2      bool   `json:"tx2,omitempty"`
}

// HasRadio2 reports whether the station works a second radio.
func (in StationInfo) HasRadio2() bool { return in.Band2 != "" || in.FreqHz2 > 0 }

// RunRole is a radio's run or S&P mode as the station lists show it:
// "RUN" or "S&P".
func RunRole(running bool) string {
	if running {
		return "RUN"
	}
	return "S&P"
}

// MaxTyped bounds the call being typed that is passed to partners.
const MaxTyped = 20

// Partners are the stations paired with self, either way: the one whose
// radio it follows and those that follow its radio. They see each other's
// call as it is typed. The list is sorted.
func Partners(self string, list []StationInfo) []string {
	var out []string
	for _, in := range list {
		if in.ID == self {
			if in.RadioFrom != "" && !slices.Contains(out, in.RadioFrom) {
				out = append(out, in.RadioFrom)
			}
		} else if in.RadioFrom == self && !slices.Contains(out, in.ID) {
			out = append(out, in.ID)
		}
	}
	slices.Sort(out)
	return out
}

// ClusterState is one of the server's cluster connections, as the
// stations' Cluster windows show it.
type ClusterState struct {
	Node  string `json:"node"`
	State string `json:"state"` // connected, connecting, reconnecting or off
}

// Spot is a DX spot passed between server and stations.
type Spot struct {
	Call    string    `json:"call"`
	FreqHz  int64     `json:"freq_hz"`
	Spotter string    `json:"spotter"`
	Comment string    `json:"comment,omitempty"`
	Source  string    `json:"source,omitempty"` // cluster node name, or the station ID
	Time    time.Time `json:"time"`
	Skimmer bool      `json:"skimmer,omitempty"`
	SNR     int       `json:"snr,omitempty"`
	WPM     int       `json:"wpm,omitempty"`
}

// WireQSO is a QSO as it travels: the contact, not the local row id or
// the score (each end scores for itself). Frequencies are whole Hz so
// both ends hold exactly the same value.
type WireQSO struct {
	GUID      string    `json:"guid"`
	Time      time.Time `json:"time"`
	Call      string    `json:"call"`
	Band      string    `json:"band"`
	FreqHz    int64     `json:"freq_hz"`
	Mode      string    `json:"mode"`
	RST       string    `json:"rst,omitempty"`
	RSTRcvd   string    `json:"rst_rcvd,omitempty"`
	Nr        int       `json:"nr,omitempty"`
	Rcvd      string    `json:"rcvd,omitempty"`
	RecInfo   string    `json:"recinfo,omitempty"`
	RecInfo2  string    `json:"recinfo2,omitempty"`
	RecInfo3  string    `json:"recinfo3,omitempty"`
	Period    int       `json:"period,omitempty"`
	Stn       string    `json:"stn,omitempty"`
	Origin    string    `json:"origin,omitempty"` // station ID that logged it
	Operator  string    `json:"op,omitempty"`
	XQSO      bool      `json:"xqso,omitempty"`
	Note      string    `json:"note,omitempty"`     // the operator's note (2.5.0 and later)
	NoteBy    string    `json:"note_by,omitempty"`  // station that wrote it
	NoteTime  time.Time `json:"note_time,omitzero"` // when, UTC
	Timestamp time.Time `json:"ts"`                 // last change, for information only
}

// HzOf converts kHz to whole Hz.
func HzOf(khz float64) int64 { return int64(math.Round(khz * 1000)) }

// KHzOf converts Hz to kHz.
func KHzOf(hz int64) float64 { return float64(hz) / 1000 }

// ToWire converts a QSO for sending.
func ToWire(q *qso.QSO) *WireQSO {
	return &WireQSO{
		GUID: q.GUID, Time: q.Time.UTC(), Call: q.Call, Band: q.Band, FreqHz: HzOf(q.FreqKHz), Mode: q.Mode,
		RST: q.RST, RSTRcvd: q.RSTRcvd, Nr: q.Nr, Rcvd: q.Rcvd, RecInfo: q.RecInfo, RecInfo2: q.RecInfo2,
		RecInfo3: q.RecInfo3, Period: q.Period, Stn: q.Stn, Origin: q.OriginStnID, Operator: q.Operator,
		XQSO: q.XQSO, Note: q.Note, NoteBy: q.NoteBy, NoteTime: q.NoteTime.UTC(), Timestamp: q.Timestamp.UTC(),
	}
}

// QSO converts a received QSO; ID and Calc are left zero.
func (w *WireQSO) QSO() *qso.QSO {
	return &qso.QSO{
		GUID: w.GUID, Time: w.Time.UTC(), Call: w.Call, Band: w.Band, FreqKHz: KHzOf(w.FreqHz), Mode: w.Mode,
		RST: w.RST, RSTRcvd: w.RSTRcvd, Nr: w.Nr, Rcvd: w.Rcvd, RecInfo: w.RecInfo, RecInfo2: w.RecInfo2,
		RecInfo3: w.RecInfo3, Period: w.Period, Stn: w.Stn, OriginStnID: w.Origin, Operator: w.Operator,
		XQSO: w.XQSO, Note: w.Note, NoteBy: w.NoteBy, NoteTime: w.NoteTime.UTC(), Timestamp: w.Timestamp.UTC(),
	}
}

// SameContact reports whether two QSOs hold the same contact data
// (everything but the change timestamp), e.g. a change sent again after
// its acknowledgement was lost.
func (w *WireQSO) SameContact(o *WireQSO) bool {
	if w == nil || o == nil {
		return w == o
	}
	a, b := *w, *o
	if !a.Time.Equal(b.Time) || !a.NoteTime.Equal(b.NoteTime) {
		return false
	}
	a.Time, b.Time = time.Time{}, time.Time{}
	a.NoteTime, b.NoteTime = time.Time{}, time.Time{}
	a.Timestamp, b.Timestamp = time.Time{}, time.Time{}
	return a == b
}
