// Package cluster implements the DX cluster telnet client, spot parsing,
// the built-in list of cluster nodes and the band map model.
package cluster

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Spot is one DX spot.
type Spot struct {
	Spotter string
	FreqKHz float64
	Call    string
	Comment string
	Time    time.Time
	Source  string // node name or "LOCAL", "SKIMMER", "SPECTRUM"
	Skimmer bool
	SNR     int
	WPM     int
}

// "DX de SM7IUN:     14025.0  K1XM         CW 25 dB 29 WPM CQ        1234Z"
var dxDeRe = regexp.MustCompile(`^DX de ([A-Z0-9/#\-]+):?\s+([0-9.]+)\s+([A-Z0-9/]+)\s*(.*?)\s*(\d{4})Z?\s*(\w{2,6})?\s*$`)
var skimmerRe = regexp.MustCompile(`(\d+)\s*dB\s+(\d+)\s*WPM`)

// ParseSpot parses a "DX de" line. now supplies the date for the HHMMZ time.
func ParseSpot(line string, now time.Time) (Spot, bool) {
	line = strings.TrimRight(line, "\r\n\a")
	m := dxDeRe.FindStringSubmatch(line)
	if m == nil {
		return Spot{}, false
	}
	f, err := strconv.ParseFloat(m[2], 64)
	if err != nil {
		return Spot{}, false
	}
	s := Spot{Spotter: strings.TrimSuffix(m[1], ":"), FreqKHz: f, Call: m[3], Comment: m[4]}
	hh, _ := strconv.Atoi(m[5][:2])
	mm, _ := strconv.Atoi(m[5][2:])
	now = now.UTC()
	s.Time = time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, time.UTC)
	if s.Time.After(now.Add(5 * time.Minute)) {
		s.Time = s.Time.Add(-24 * time.Hour)
	}
	if strings.HasSuffix(s.Spotter, "-#") || skimmerRe.MatchString(s.Comment) {
		s.Skimmer = true
		if sm := skimmerRe.FindStringSubmatch(s.Comment); sm != nil {
			s.SNR, _ = strconv.Atoi(sm[1])
			s.WPM, _ = strconv.Atoi(sm[2])
		}
	}
	return s, true
}

// Node is a DX cluster node to connect to. UseDefaultLogin logs in with
// the station's call; otherwise User, and Password when the node asks.
type Node struct {
	Name            string
	Host            string
	Port            int
	UseDefaultLogin bool
	User            string
	Password        string
}

// Nodes are the cluster nodes offered by name: the Reverse Beacon
// Network's skimmer feeds and long-running public nodes. Any other node is
// reached by typing host:port.
var Nodes = []Node{
	{Name: "RBN CW and RTTY skimmers", Host: "telnet.reversebeacon.net", Port: 7000, UseDefaultLogin: true},
	{Name: "RBN FT8 and FT4 skimmers", Host: "telnet.reversebeacon.net", Port: 7001, UseDefaultLogin: true},
	{Name: "VE7CC", Host: "dxc.ve7cc.net", Port: 23, UseDefaultLogin: true},
	{Name: "W3LPL", Host: "w3lpl.net", Port: 7373, UseDefaultLogin: true},
	{Name: "NC7J", Host: "dxc.nc7j.com", Port: 7373, UseDefaultLogin: true},
	{Name: "K1TTT", Host: "k1ttt.net", Port: 7373, UseDefaultLogin: true},
}

// FindNode returns the node with the given name (case-insensitive), or
// one for "host:port"; ok is false for anything else.
func FindNode(name string) (Node, bool) {
	for _, n := range Nodes {
		if strings.EqualFold(n.Name, name) {
			return n, true
		}
	}
	host, port, found := strings.Cut(strings.TrimSpace(name), ":")
	p, err := strconv.Atoi(port)
	if !found || host == "" || err != nil || p <= 0 || p > 65535 {
		return Node{}, false
	}
	return Node{Name: name, Host: host, Port: p, UseDefaultLogin: true}, true
}
