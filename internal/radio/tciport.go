package radio

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// TCIPort adapts a TCI WebSocket connection to the transport.Port interface
// so the generic session can drive it.
type TCIPort struct {
	conn    *websocket.Conn
	mu      sync.Mutex
	pending []byte
	timeout time.Duration
}

// DialTCI connects to ws://host:port (default TCI port 40001) and sends "start;".
func DialTCI(ctx context.Context, url string) (*TCIPort, error) {
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(1 << 20)
	p := &TCIPort{conn: c}
	_, err = p.Write([]byte("start;"))
	return p, err
}

func (p *TCIPort) Read(b []byte) (int, error) {
	p.mu.Lock()
	if len(p.pending) > 0 {
		n := copy(b, p.pending)
		p.pending = p.pending[n:]
		p.mu.Unlock()
		return n, nil
	}
	p.mu.Unlock()
	ctx := context.Background()
	if p.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}
	typ, data, err := p.conn.Read(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil
		}
		return 0, err
	}
	if typ != websocket.MessageText {
		return 0, nil // binary frames carry audio/IQ, handled elsewhere
	}
	n := copy(b, data)
	p.mu.Lock()
	p.pending = append(p.pending, data[n:]...)
	p.mu.Unlock()
	return n, nil
}

func (p *TCIPort) Write(b []byte) (int, error) {
	if err := p.conn.Write(context.Background(), websocket.MessageText, b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *TCIPort) Close() error                         { return p.conn.Close(websocket.StatusNormalClosure, "") }
func (p *TCIPort) SetDTR(bool) error                    { return nil }
func (p *TCIPort) SetRTS(bool) error                    { return nil }
func (p *TCIPort) SetReadTimeout(d time.Duration) error { p.timeout = d; return nil }

var _ io.ReadWriteCloser = (*TCIPort)(nil)
