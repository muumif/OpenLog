package network

import (
	"encoding/xml"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/qso"
)

// Broadcaster sends N1MM Logger+ compatible UDP XML packets (RadioInfo,
// contactinfo, spot) so third-party tools (rotator, band decoders, score
// displays) can follow the log. Radio, spot, QSO and direction packets
// can each go to their own address.
type Broadcaster struct {
	Radio, Spots, QSOs, Direction *net.UDPConn
	App, Station                  string
}

// DialBroadcast opens a UDP socket to addr (empty = disabled).
func DialBroadcast(addr string) (*net.UDPConn, error) {
	if addr == "" {
		return nil, nil
	}
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	return net.DialUDP("udp", nil, ua)
}

// Close closes the sockets; packets sent later are dropped.
func (b *Broadcaster) Close() {
	for _, c := range []*net.UDPConn{b.Radio, b.Spots, b.QSOs, b.Direction} {
		if c != nil {
			c.Close()
		}
	}
}

func send(c *net.UDPConn, v any) error {
	if c == nil {
		return nil
	}
	b, err := xml.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.Write(append([]byte(xml.Header), b...))
	return err
}

// RadioInfo is the N1MM <RadioInfo> packet.
type RadioInfo struct {
	XMLName        xml.Name `xml:"RadioInfo"`
	App            string   `xml:"app"`
	StationName    string   `xml:"StationName"`
	RadioNr        int      `xml:"RadioNr"`
	Freq           int64    `xml:"Freq"`   // tens of Hz
	TXFreq         int64    `xml:"TXFreq"` // tens of Hz
	Mode           string   `xml:"Mode"`
	OpCall         string   `xml:"OpCall"`
	IsRunning      bool     `xml:"IsRunning"`
	FocusEntry     int      `xml:"FocusEntry"`
	Antenna        int      `xml:"Antenna"`
	Rotors         string   `xml:"Rotors"`
	FocusRadioNr   int      `xml:"FocusRadioNr"`
	IsStereo       bool     `xml:"IsStereo"`
	IsSplit        bool     `xml:"IsSplit"`
	ActiveRadioNr  int      `xml:"ActiveRadioNr"`
	IsTransmitting bool     `xml:"IsTransmitting"`
	RadioName      string   `xml:"RadioName"`
}

// SendRadio broadcasts radio state.
func (b *Broadcaster) SendRadio(nr int, rxHz, txHz float64, mode, op string, running, tx, split bool) error {
	return send(b.Radio, RadioInfo{App: b.App, StationName: b.Station, RadioNr: nr, Freq: int64(rxHz / 10), TXFreq: int64(txHz / 10),
		Mode: mode, OpCall: op, IsRunning: running, FocusRadioNr: nr, ActiveRadioNr: nr, IsTransmitting: tx, IsSplit: split})
}

// ContactInfo is the N1MM <contactinfo> packet.
type ContactInfo struct {
	XMLName     xml.Name `xml:"contactinfo"`
	App         string   `xml:"app"`
	ContestName string   `xml:"contestname"`
	ContestNr   int      `xml:"contestnr"`
	Timestamp   string   `xml:"timestamp"`
	MyCall      string   `xml:"mycall"`
	Band        string   `xml:"band"`
	RXFreq      int64    `xml:"rxfreq"`
	TXFreq      int64    `xml:"txfreq"`
	Operator    string   `xml:"operator"`
	Mode        string   `xml:"mode"`
	Call        string   `xml:"call"`
	CountryPfx  string   `xml:"countryprefix"`
	WPXPrefix   string   `xml:"wpxprefix"`
	StationPfx  string   `xml:"stationprefix"`
	Continent   string   `xml:"continent"`
	SNT         string   `xml:"snt"`
	SNTNr       int      `xml:"sntnr"`
	RCV         string   `xml:"rcv"`
	RCVNr       int      `xml:"rcvnr"`
	GridSquare  string   `xml:"gridsquare"`
	Exchange1   string   `xml:"exchange1"`
	Section     string   `xml:"section"`
	Comment     string   `xml:"comment"`
	Zone        string   `xml:"zone"`
	Points      int      `xml:"points"`
	IsMult1     bool     `xml:"IsMultiplier1"`
	IsMult2     bool     `xml:"IsMultiplier2"`
	IsMult3     bool     `xml:"IsMultiplier3"`
	Radionr     int      `xml:"radionr"`
	ID          string   `xml:"ID"`
	StationName string   `xml:"StationName"`
}

// bandMHz returns N1MM's band field: whole MHz of the band's lower end
// ("14", "28"), but "1.8" and "3.5".
func bandMHz(khz float64) string {
	if b, ok := band.FromKHz(khz); ok {
		switch b.Name {
		case "160":
			return "1.8"
		case "80":
			return "3.5"
		}
		khz = b.LowerKHz
	}
	return strconv.FormatFloat(float64(int(khz/1000)), 'f', -1, 64)
}

// SendContact broadcasts a logged QSO.
func (b *Broadcaster) SendContact(contestName, myCall string, q *qso.QSO) error {
	return send(b.QSOs, ContactInfo{App: b.App, ContestName: contestName, Timestamp: q.Time.UTC().Format("2006-01-02 15:04:05"),
		MyCall: myCall, Band: bandMHz(q.FreqKHz), RXFreq: int64(q.FreqKHz * 100), TXFreq: int64(q.FreqKHz * 100),
		Operator: q.Operator, Mode: strings.ToUpper(q.Mode), Call: q.Call, CountryPfx: q.Calc.DXCC, WPXPrefix: q.Calc.WPX,
		Continent: q.Calc.Cont, SNT: q.RST, SNTNr: q.Nr, RCV: q.RSTRcvd, Exchange1: q.Rcvd, Zone: q.Calc.CQZone,
		Points: int(q.Calc.Points), IsMult1: q.Calc.IsNewMult(1), IsMult2: q.Calc.IsNewMult(2), IsMult3: q.Calc.IsNewMult(3),
		ID: strings.ReplaceAll(q.GUID, "-", ""), StationName: b.Station})
}

// SpotInfo is the N1MM <spot> packet.
type SpotInfo struct {
	XMLName     xml.Name `xml:"spot"`
	App         string   `xml:"app"`
	StationName string   `xml:"StationName"`
	DXCall      string   `xml:"dxcall"`
	Frequency   float64  `xml:"frequency"`
	SpotterCall string   `xml:"spottercall"`
	Comment     string   `xml:"comment"`
	Action      string   `xml:"action"`
	Mode        string   `xml:"mode"`
	Timestamp   string   `xml:"timestamp"`
}

// SendSpot broadcasts a cluster spot.
func (b *Broadcaster) SendSpot(call string, khz float64, spotter, comment, mode string, t time.Time) error {
	return send(b.Spots, SpotInfo{App: b.App, StationName: b.Station, DXCall: call, Frequency: khz, SpotterCall: spotter,
		Comment: comment, Action: "add", Mode: mode, Timestamp: t.UTC().Format("2006/01/02 15:04:05")})
}

// SendDirection broadcasts an antenna direction request (N1MM rotor packet).
func (b *Broadcaster) SendDirection(rotor string, deg float64) error {
	type rotorPkt struct {
		XMLName       xml.Name `xml:"N1MMRotor"`
		Rotor         string   `xml:"rotor"`
		GoAzi         string   `xml:"goazi"`
		Offset        string   `xml:"offset"`
		Bidirectional int      `xml:"bidirectional"`
		FreqBand      string   `xml:"freqband"`
	}
	return send(b.Direction, rotorPkt{Rotor: rotor, GoAzi: strconv.FormatFloat(deg, 'f', 1, 64), Offset: "0.0"})
}
