package network

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"sync"
	"time"
)

var stationIDRe = regexp.MustCompile(`^[A-Z0-9_]+$`)

// ValidStationID checks a station ID: A-Z, 0-9 and _ only.
func ValidStationID(id string) bool { return stationIDRe.MatchString(id) }

// Peer is the local end of the network, either server or client.
type Peer struct {
	ID       string
	Incoming chan Message

	mu       sync.Mutex
	conns    map[net.Conn]string // server: client conns -> station id
	conn     net.Conn            // client: connection to server
	stations map[string]Station
	isServer bool
	numbers  map[string]int // number server: key (band/mode/all) -> last serial
	listener net.Listener
}

func newPeer(id string) (*Peer, error) {
	if !ValidStationID(id) {
		return nil, errors.New("station names may only use A-Z, 0-9 and _")
	}
	return &Peer{ID: id, Incoming: make(chan Message, 256), conns: map[net.Conn]string{},
		stations: map[string]Station{}, numbers: map[string]int{}}, nil
}

// Serve starts a server station listening on addr (e.g. ":9888").
func Serve(ctx context.Context, id, addr string) (*Peer, error) {
	p, err := newPeer(id)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	p.isServer, p.listener = true, l
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			p.conns[c] = ""
			p.mu.Unlock()
			go p.readConn(c)
		}
	}()
	return p, nil
}

// Addr returns the listening address of a server.
func (p *Peer) Addr() net.Addr {
	if p.listener == nil {
		return nil
	}
	return p.listener.Addr()
}

// Join connects a client station to the server at addr.
func Join(ctx context.Context, id, addr string) (*Peer, error) {
	p, err := newPeer(id)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: DefaultTimeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	p.conn = c
	go p.readConn(c)
	go func() {
		<-ctx.Done()
		c.Close()
	}()
	return p, p.Send(Message{Kind: KindHello})
}

// IsServer reports whether this peer is the hub.
func (p *Peer) IsServer() bool { return p.isServer }

func (p *Peer) readConn(c net.Conn) {
	defer func() {
		p.mu.Lock()
		id := p.conns[c]
		delete(p.conns, c)
		delete(p.stations, id)
		p.mu.Unlock()
		c.Close()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var m Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			continue
		}
		if p.isServer {
			p.mu.Lock()
			p.conns[c] = m.From
			p.mu.Unlock()
			if p.serverHandle(c, m) {
				continue
			}
			p.relay(c, m)
		}
		if m.To == "" || m.To == p.ID {
			p.track(m)
			select {
			case p.Incoming <- m:
			default:
			}
		}
	}
}

// serverHandle answers requests the hub owns; true means fully handled.
func (p *Peer) serverHandle(from net.Conn, m Message) bool {
	if m.Kind != KindNumberReq {
		return false
	}
	p.mu.Lock()
	key := m.Band + "/" + m.Mode
	p.numbers[key]++
	n := p.numbers[key]
	p.mu.Unlock()
	writeMsg(from, Message{Kind: KindNumber, From: p.ID, To: m.From, Number: n, Band: m.Band, Mode: m.Mode, Time: time.Now().UTC()})
	return true
}

// SeedNumbers sets the number server state from the log (key "band/mode").
func (p *Peer) SeedNumbers(last map[string]int) {
	p.mu.Lock()
	for k, v := range last {
		if v > p.numbers[k] {
			p.numbers[k] = v
		}
	}
	p.mu.Unlock()
}

func (p *Peer) track(m Message) {
	if m.Station == nil {
		return
	}
	st := *m.Station
	st.Seen = time.Now()
	p.mu.Lock()
	p.stations[st.ID] = st
	p.mu.Unlock()
}

// Stations returns known remote stations.
func (p *Peer) Stations() []Station {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Station, 0, len(p.stations))
	for _, s := range p.stations {
		out = append(out, s)
	}
	return out
}

func (p *Peer) relay(src net.Conn, m Message) {
	p.mu.Lock()
	targets := make([]net.Conn, 0, len(p.conns))
	for c, id := range p.conns {
		if c != src && (m.To == "" || m.To == id) {
			targets = append(targets, c)
		}
	}
	p.mu.Unlock()
	for _, c := range targets {
		writeMsg(c, m)
	}
}

func writeMsg(c net.Conn, m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.SetWriteDeadline(time.Now().Add(DefaultTimeout))
	_, err = c.Write(append(b, '\n'))
	return err
}

// Send stamps and transmits a message to the network.
func (p *Peer) Send(m Message) error {
	m.From = p.ID
	if m.Time.IsZero() {
		m.Time = time.Now().UTC()
	}
	if p.isServer {
		p.relay(nil, m)
		return nil
	}
	if p.conn == nil {
		return errors.New("not connected")
	}
	return writeMsg(p.conn, m)
}

// RequestNumber asks the number server for the next serial on band/mode.
// On the server itself the number is allocated locally.
func (p *Peer) RequestNumber(band, mode string) (int, error) {
	if p.isServer {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.numbers[band+"/"+mode]++
		return p.numbers[band+"/"+mode], nil
	}
	return 0, p.Send(Message{Kind: KindNumberReq, Band: band, Mode: mode})
}

// Close shuts the peer down.
func (p *Peer) Close() error {
	if p.listener != nil {
		p.listener.Close()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for c := range p.conns {
		c.Close()
	}
	if p.conn != nil {
		return p.conn.Close()
	}
	return nil
}
