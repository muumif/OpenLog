package network

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// maxLine bounds one message (a catch-up of a whole log is one line).
const maxLine = 16 << 20

// sendQueue is how many messages may wait for a slow peer before the
// connection is closed: closing is safe because the peer catches up on
// reconnect, while dropping a message silently is not.
const sendQueue = 4096

// writeTimeout bounds one write to the socket.
const writeTimeout = 10 * time.Second

// ErrSlowPeer is returned by Send when the peer did not keep up and the
// connection was closed.
var ErrSlowPeer = errors.New("peer too slow: connection closed")

// ErrClosed is returned by Send on a closed connection.
var ErrClosed = errors.New("connection closed")

// Conn is one end of a link: JSON lines over TCP. Send never blocks; a
// writer goroutine sends queued messages, flushing whenever the queue
// runs empty so a single message goes out at once.
type Conn struct {
	c      net.Conn
	sc     *bufio.Scanner
	out    chan []byte
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex // guards closed and sends to out
	closed bool
}

// NewConn wraps a network connection and starts its writer.
func NewConn(c net.Conn) *Conn {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true) // Go's default, stated: latency matters more than packets
		tc.SetKeepAlive(true)
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	cn := &Conn{c: c, sc: sc, out: make(chan []byte, sendQueue), done: make(chan struct{})}
	go cn.writer()
	return cn
}

func (c *Conn) writer() {
	w := bufio.NewWriterSize(c.c, 64<<10)
	for {
		select {
		case b := <-c.out:
			c.c.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := w.Write(b); err != nil {
				c.Close()
				return
			}
			if len(c.out) == 0 {
				if err := w.Flush(); err != nil {
					c.Close()
					return
				}
			}
		case <-c.done:
			return
		}
	}
}

// Send queues a message. A full queue closes the connection
// (ErrSlowPeer).
func (c *Conn) Send(m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	select {
	case c.out <- b:
		c.mu.Unlock()
		return nil
	default:
	}
	c.mu.Unlock()
	c.Close()
	return ErrSlowPeer
}

// Read waits for the next message, at most timeout (0: no limit).
func (c *Conn) Read(timeout time.Duration) (Message, error) {
	var dl time.Time
	if timeout > 0 {
		dl = time.Now().Add(timeout)
	}
	c.c.SetReadDeadline(dl)
	if !c.sc.Scan() {
		err := c.sc.Err()
		if err == nil {
			err = ErrClosed
		}
		return Message{}, err
	}
	var m Message
	if err := json.Unmarshal(c.sc.Bytes(), &m); err != nil {
		return Message{}, err
	}
	return m, nil
}

// Close closes the connection; it is safe to call more than once.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.done)
		err = c.c.Close()
	})
	return err
}

// Done is closed when the connection is closed.
func (c *Conn) Done() <-chan struct{} { return c.done }

// RemoteAddr is the peer's address.
func (c *Conn) RemoteAddr() net.Addr { return c.c.RemoteAddr() }

// Pipe returns two connected Conns in memory, for tests.
func Pipe() (*Conn, *Conn) {
	a, b := net.Pipe()
	return NewConn(a), NewConn(b)
}
