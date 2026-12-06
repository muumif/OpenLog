// Package antenna is a client for antenna switching servers using a text
// protocol: messages are "<CMD>arg;arg;..." lines framed by <BOM>...<EOM>.
package antenna

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Antenna is one switchable antenna reported by the server.
type Antenna struct {
	Controller string
	ID         string
	Name       string
	InUse      bool
	RX         bool // receive-only
	Locked     bool
}

// Client is a connection to an antenna server.
type Client struct {
	conn     net.Conn
	station  string
	mu       sync.Mutex
	ants     map[string]*Antenna
	onChange func([]Antenna)
	done     chan struct{}
}

// Dial connects and identifies this station.
func Dial(addr, station string) (*Client, error) {
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	cl := &Client{conn: c, station: station, ants: map[string]*Antenna{}, done: make(chan struct{})}
	go cl.readLoop()
	go cl.ping()
	return cl, cl.send("ALST", station, "")
}

func (c *Client) send(cmd string, args ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := fmt.Fprintf(c.conn, "<BOM><%s>%s<EOM>", cmd, strings.Join(args, ";"))
	return err
}

func (c *Client) ping() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			c.mu.Lock()
			c.conn.Write([]byte("<PING>"))
			c.mu.Unlock()
		}
	}
}

// OnChange registers a callback receiving the antenna list on updates.
func (c *Client) OnChange(fn func([]Antenna)) { c.mu.Lock(); c.onChange = fn; c.mu.Unlock() }

// Select requests an antenna for a radio (<CHA>controller;antenna;radio).
func (c *Client) Select(controller, antenna string, radio int) error {
	return c.send("CHA", controller, antenna, fmt.Sprint(radio))
}

// Swap swaps antennas between the two radios (<SWA>station;radio).
func (c *Client) Swap(radio int) error { return c.send("SWA", c.station, fmt.Sprint(radio)) }

// Lock toggles the interlock for an antenna (<ILOCK>antenna;on).
func (c *Client) Lock(antenna string, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	return c.send("ILOCK", antenna, v)
}

// Antennas returns the current list.
func (c *Client) Antennas() []Antenna {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Antenna, 0, len(c.ants))
	for _, a := range c.ants {
		out = append(out, *a)
	}
	return out
}

func (c *Client) readLoop() {
	sc := bufio.NewScanner(c.conn)
	sc.Split(splitEOM)
	for sc.Scan() {
		c.handle(sc.Text())
	}
}

// splitEOM frames messages ending in <EOM> (or bare <PONG>).
func splitEOM(data []byte, atEOF bool) (int, []byte, error) {
	s := string(data)
	if i := strings.Index(s, "<EOM>"); i >= 0 {
		return i + 5, []byte(strings.TrimPrefix(s[:i], "<BOM>")), nil
	}
	if i := strings.Index(s, "<PONG>"); i >= 0 {
		return i + 6, []byte("<PONG>"), nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func (c *Client) handle(msg string) {
	if !strings.HasPrefix(msg, "<") {
		return
	}
	end := strings.IndexByte(msg, '>')
	if end < 0 {
		return
	}
	cmd, args := msg[1:end], strings.Split(msg[end+1:], ";")
	c.mu.Lock()
	switch cmd {
	case "INP", "ILS", "ILG", "UCH":
		// antenna info: controller;id;name;state
		if len(args) >= 3 {
			key := args[0] + "/" + args[1]
			a := c.ants[key]
			if a == nil {
				a = &Antenna{Controller: args[0], ID: args[1]}
				c.ants[key] = a
			}
			a.Name = args[2]
			if len(args) > 3 {
				a.InUse = args[3] == "1" || args[3] == "TX"
				a.RX = args[3] == "RX"
			}
			a.Locked = cmd == "ILS"
		}
	case "CLEAR", "CLEARC":
		c.ants = map[string]*Antenna{}
	}
	fn := c.onChange
	c.mu.Unlock()
	if fn != nil {
		fn(c.Antennas())
	}
}

// Close disconnects.
func (c *Client) Close() error {
	close(c.done)
	return c.conn.Close()
}
