package cluster

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Client is a telnet connection to a DX cluster node.
type Client struct {
	Node  Node
	Call  string // login callsign
	Spots chan Spot
	Lines chan string // every received line (cluster window)
	conn  net.Conn
	mu    sync.Mutex
}

// Connect dials the node and logs in with call.
func Connect(ctx context.Context, n Node, call string) (*Client, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", fmt.Sprintf("%s:%d", n.Host, n.Port))
	if err != nil {
		return nil, err
	}
	c := &Client{Node: n, Call: call, conn: conn, Spots: make(chan Spot, 256), Lines: make(chan string, 256)}
	go c.read(ctx)
	return c, nil
}

// promptIdle is how long a partial line may wait before it is shown: login
// and password prompts, and the node prompt, end without a newline.
const promptIdle = 500 * time.Millisecond

// silentLogin is how long a node may stay completely silent after the
// connection opens before the callsign is sent unasked; some nodes wait
// for it without showing a prompt.
const silentLogin = 3 * time.Second

func (c *Client) read(ctx context.Context) {
	defer close(c.Spots)
	defer close(c.Lines)
	c.emit(fmt.Sprintf("*** Connected to %s (%s:%d)", c.Node.Name, c.Node.Host, c.Node.Port))
	rd := bufio.NewReader(c.conn)
	loggedIn, afterCR, heard := false, false, false
	opened := time.Now()
	var line []byte
	for ctx.Err() == nil {
		// Wait briefly when a partial line is pending, then show it; wait
		// for a silent node's prompt only so long.
		deadline := time.Time{}
		switch {
		case len(line) > 0 && rd.Buffered() == 0:
			deadline = time.Now().Add(promptIdle)
		case !heard && !loggedIn:
			deadline = opened.Add(silentLogin)
		}
		c.conn.SetReadDeadline(deadline)
		b, err := rd.ReadByte()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if len(line) > 0 {
					c.emit(string(line))
					line = line[:0]
				} else if !heard && !loggedIn {
					c.emit(fmt.Sprintf("*** No login prompt after %v, sending %s", silentLogin, c.loginName()))
					c.Send(c.loginName())
					loggedIn = true
				}
				continue
			}
			if ctx.Err() == nil {
				c.emit("*** Connection closed by the node")
			}
			return
		}
		heard = true
		switch {
		case b == 0xFF: // telnet IAC: skip command and option
			rd.ReadByte()
			rd.ReadByte()
			continue
		case b == '\n' && afterCR: // second half of CR LF
			afterCR = false
			continue
		case b == '\r' || b == '\n': // CR LF, LF, or a bare CR end a line
			afterCR = b == '\r'
			c.emit(string(line))
			line = line[:0]
			continue
		}
		afterCR = false
		line = append(line, b)
		switch {
		case !loggedIn && isLoginPrompt(string(line)):
			c.emit(string(line))
			line = line[:0]
			c.Send(c.loginName())
			loggedIn = true
		case loggedIn && c.Node.Password != "" && isPasswordPrompt(string(line)):
			c.emit(string(line))
			line = line[:0]
			c.Send(c.Node.Password)
		}
	}
}

// loginName is the callsign (or the node's own login name) to log in with.
func (c *Client) loginName() string {
	if !c.Node.UseDefaultLogin && c.Node.User != "" {
		return c.Node.User
	}
	return c.Call
}

// isLoginPrompt recognises the node's request for a callsign, e.g.
// "login: ", "Please enter your call: ", "Enter your callsign:".
func isLoginPrompt(s string) bool {
	low := strings.ToLower(strings.TrimRight(s, " "))
	return (strings.HasSuffix(low, ":") || strings.HasSuffix(low, ">")) &&
		(strings.Contains(low, "call") || strings.Contains(low, "login"))
}

func isPasswordPrompt(s string) bool {
	low := strings.ToLower(strings.TrimRight(s, " "))
	return strings.HasSuffix(low, ":") && strings.Contains(low, "password")
}

func (c *Client) emit(s string) {
	select {
	case c.Lines <- s:
	default:
	}
	if sp, ok := ParseSpot(s, time.Now()); ok {
		sp.Source = c.Node.Name
		select {
		case c.Spots <- sp:
		default:
		}
	}
}

// Send writes a command line (e.g. "DX 14025 K1XM", "SH/DX 20").
func (c *Client) Send(line string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.conn.Write([]byte(line + "\r\n"))
	return err
}

// SpotDX announces a spot.
func (c *Client) SpotDX(freqKHz float64, call, comment string) error {
	return c.Send(fmt.Sprintf("DX %.1f %s %s", freqKHz, call, comment))
}

// Close disconnects.
func (c *Client) Close() error {
	c.Send("BYE")
	return c.conn.Close()
}
