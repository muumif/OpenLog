// Package rotator turns antennas: PSTRotator (UDP) and Yaesu GS-232
// compatible serial controllers.
package rotator

import (
	"bufio"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/transport"
)

// Rotator points an antenna.
type Rotator interface {
	SetAzimuth(deg float64) error
	Azimuth() (float64, error)
	Stop() error
	Close() error
}

// PSTRotator talks to PSTRotator's UDP interface (default port 12000).
type PSTRotator struct {
	conn net.Conn
}

// DialPST connects to PSTRotator at host:port.
func DialPST(addr string) (*PSTRotator, error) {
	c, err := net.Dial("udp", addr)
	if err != nil {
		return nil, err
	}
	return &PSTRotator{conn: c}, nil
}

func (p *PSTRotator) SetAzimuth(deg float64) error {
	_, err := fmt.Fprintf(p.conn, "<PST><AZIMUTH>%d</AZIMUTH></PST>", int(math.Round(normalize(deg))))
	return err
}

func (p *PSTRotator) Azimuth() (float64, error) {
	if _, err := p.conn.Write([]byte("<PST>AZ?</PST>")); err != nil {
		return 0, err
	}
	p.conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 64)
	n, err := p.conn.Read(buf)
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(strings.TrimPrefix(string(buf[:n]), "AZ:"))
	return strconv.ParseFloat(s, 64)
}

func (p *PSTRotator) Stop() error {
	_, err := p.conn.Write([]byte("<PST><STOP>1</STOP></PST>"))
	return err
}

func (p *PSTRotator) Close() error { return p.conn.Close() }

// GS232 drives a Yaesu GS-232A/B compatible controller.
type GS232 struct {
	port transport.Port
	rd   *bufio.Reader
	mu   sync.Mutex
}

// NewGS232 wraps an open serial port.
func NewGS232(p transport.Port) *GS232 {
	p.SetReadTimeout(time.Second)
	return &GS232{port: p, rd: bufio.NewReader(p)}
}

func (g *GS232) SetAzimuth(deg float64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := fmt.Fprintf(g.port, "M%03d\r", int(math.Round(normalize(deg))))
	return err
}

func (g *GS232) Azimuth() (float64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, err := g.port.Write([]byte("C\r")); err != nil {
		return 0, err
	}
	line, err := g.rd.ReadString('\n')
	if err != nil && line == "" {
		return 0, err
	}
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(strings.TrimPrefix(line, "AZ="), "+0")
	return strconv.ParseFloat(strings.TrimLeft(line, "+"), 64)
}

func (g *GS232) Stop() error {
	_, err := g.port.Write([]byte("S\r"))
	return err
}

func (g *GS232) Close() error { return g.port.Close() }

func normalize(deg float64) float64 {
	deg = math.Mod(deg, 360)
	if deg < 0 {
		deg += 360
	}
	return deg
}

// LongPath returns the reciprocal heading.
func LongPath(deg float64) float64 { return normalize(deg + 180) }
