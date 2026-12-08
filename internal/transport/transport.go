// Package transport opens the byte streams used by radios, keyers, SO2R
// controllers and rotators: serial ports, TCP sockets and UDP.
package transport

import (
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"go.bug.st/serial"
)

// Port is a byte stream to a device. Control lines are only meaningful on
// serial ports; on other transports the setters are no-ops.
type Port interface {
	io.ReadWriteCloser
	SetDTR(on bool) error
	SetRTS(on bool) error
	SetReadTimeout(d time.Duration) error
}

// Config describes how to reach a device: serial, TCP or UDP.
type Config struct {
	Kind     string // "serial", "tcp", "udp", "none"
	Device   string // serial device, e.g. /dev/ttyUSB0 or COM3
	Baud     int    // 0: not given in the spec (Open uses DefaultBaud)
	DataBits int
	StopBits int    // 1 or 2
	Parity   string // N, E, O
	DTR      bool   // initial DTR state
	RTS      bool   // initial RTS state
	Address  string // host:port for tcp/udp
}

// DefaultBaud is the serial rate Open uses when the spec names none.
const DefaultBaud = 9600

// ParseConfig parses "serial:/dev/ttyUSB0:38400", "tcp:host:port" or
// "udp:host:port". A serial spec without a rate leaves Baud 0, so the caller
// can put in a device's own default before Open.
func ParseConfig(s string) (Config, error) {
	kind, rest, _ := strings.Cut(s, ":")
	switch strings.ToLower(kind) {
	case "serial":
		dev, baud := rest, 0
		if i := strings.LastIndexByte(rest, ':'); i > 0 {
			if b, err := strconv.Atoi(rest[i+1:]); err == nil {
				dev, baud = rest[:i], b
			}
		}
		return Config{Kind: "serial", Device: dev, Baud: baud, DataBits: 8, StopBits: 1, Parity: "N"}, nil
	case "tcp", "udp":
		return Config{Kind: strings.ToLower(kind), Address: rest}, nil
	case "none", "":
		return Config{Kind: "none"}, nil
	}
	return Config{}, fmt.Errorf("unknown port %q", s)
}

// Open opens the configured port.
func Open(c Config) (Port, error) {
	switch c.Kind {
	case "serial":
		return openSerial(c)
	case "tcp":
		conn, err := net.DialTimeout("tcp", c.Address, 5*time.Second)
		if err != nil {
			return nil, err
		}
		return &netPort{Conn: conn}, nil
	case "udp":
		conn, err := net.Dial("udp", c.Address)
		if err != nil {
			return nil, err
		}
		return &netPort{Conn: conn}, nil
	}
	return nil, fmt.Errorf("port type %q cannot be opened", c.Kind)
}

func openSerial(c Config) (Port, error) {
	if c.Baud <= 0 {
		c.Baud = DefaultBaud
	}
	mode := &serial.Mode{BaudRate: c.Baud, DataBits: c.DataBits, StopBits: serial.OneStopBit, Parity: serial.NoParity,
		InitialStatusBits: &serial.ModemOutputBits{DTR: c.DTR, RTS: c.RTS}}
	if mode.DataBits == 0 {
		mode.DataBits = 8
	}
	if c.StopBits == 2 {
		mode.StopBits = serial.TwoStopBits
	}
	switch strings.ToUpper(c.Parity) {
	case "E":
		mode.Parity = serial.EvenParity
	case "O":
		mode.Parity = serial.OddParity
	}
	p, err := serial.Open(c.Device, mode)
	if err != nil {
		return nil, err
	}
	return &serialPort{Port: p}, nil
}

// ListSerial returns available serial device names. On macOS each device
// is both /dev/tty.X (dial-in: may wait for a carrier) and /dev/cu.X
// (call-out); only the cu name, the one for radios and keyers, is listed.
func ListSerial() ([]string, error) {
	ports, err := serial.GetPortsList()
	if err != nil {
		return nil, err
	}
	return callOutOnly(ports), nil
}

// callOutOnly drops /dev/tty.X when /dev/cu.X is also listed.
func callOutOnly(ports []string) []string {
	have := make(map[string]bool, len(ports))
	for _, p := range ports {
		have[p] = true
	}
	out := ports[:0:0]
	for _, p := range ports {
		if rest, ok := strings.CutPrefix(p, "/dev/tty."); ok && have["/dev/cu."+rest] {
			continue
		}
		out = append(out, p)
	}
	return out
}

type serialPort struct{ serial.Port }

func (p *serialPort) SetReadTimeout(d time.Duration) error { return p.Port.SetReadTimeout(d) }

type netPort struct {
	net.Conn
	timeout time.Duration
}

func (p *netPort) SetDTR(bool) error { return nil }
func (p *netPort) SetRTS(bool) error { return nil }
func (p *netPort) SetReadTimeout(d time.Duration) error {
	p.timeout = d
	return nil
}

func (p *netPort) Read(b []byte) (int, error) {
	if p.timeout > 0 {
		p.Conn.SetReadDeadline(time.Now().Add(p.timeout))
	}
	n, err := p.Conn.Read(b)
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return n, nil // behave like a serial read timeout
	}
	return n, err
}

// Pipe returns a connected in-memory Port pair for tests and simulators.
func Pipe() (Port, Port) {
	a, b := net.Pipe()
	return &netPort{Conn: a}, &netPort{Conn: b}
}
