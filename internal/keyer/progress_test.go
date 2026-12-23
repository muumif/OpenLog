package keyer

import (
	"io"
	"sync"
	"testing"
	"time"
)

// fakePort is a serial port for keyer tests: reads come from in, writes
// are recorded.
type fakePort struct {
	mu      sync.Mutex
	in      chan []byte
	written []byte
	dtr     int // key-downs on DTR
}

func newFakePort() *fakePort { return &fakePort{in: make(chan []byte, 16)} }

func (p *fakePort) Read(b []byte) (int, error) {
	data, ok := <-p.in
	if !ok {
		return 0, io.EOF
	}
	return copy(b, data), nil
}

func (p *fakePort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	return len(b), nil
}

func (p *fakePort) SetDTR(on bool) error {
	if on {
		p.mu.Lock()
		p.dtr++
		p.mu.Unlock()
	}
	return nil
}
func (p *fakePort) SetRTS(bool) error                  { return nil }
func (p *fakePort) SetReadTimeout(time.Duration) error { return nil }
func (p *fakePort) Close() error                       { return nil }

// counter adds up OnSent reports.
type counter struct {
	mu    sync.Mutex
	total int
	calls []int
}

func (c *counter) add(n int) { c.mu.Lock(); c.total += n; c.calls = append(c.calls, n); c.mu.Unlock() }
func (c *counter) get() int  { c.mu.Lock(); defer c.mu.Unlock(); return c.total }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestPlain(t *testing.T) {
	if got := Plain("cq ++test--  k1xm"); got != "CQ TEST  K1XM" {
		t.Errorf("Plain = %q", got)
	}
}

// TestLineKeyerProgress: queued texts are keyed one after the other and
// every character of each is reported once; Abort stops the reports and
// the next Send keys again.
func TestLineKeyerProgress(t *testing.T) {
	p := newFakePort()
	k := NewLineKeyer(p, false, false, MaxWPM)
	var c counter
	k.OnSent(c.add)
	k.Send("E ++E")
	k.Send("T~T")
	want := len(Plain("E ++E")) + len(Plain("T~T"))
	waitFor(t, "both texts", func() bool { return c.get() == want && !k.Busy() })
	p.mu.Lock()
	downs := p.dtr
	p.mu.Unlock()
	if downs != 4 { // E E T T: one element each
		t.Errorf("%d key-downs, want 4", downs)
	}

	c = counter{}
	k.OnSent(c.add)
	k.Send("EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE")
	waitFor(t, "the first character", func() bool { return c.get() > 0 })
	k.Abort()
	got := c.get()
	time.Sleep(50 * time.Millisecond)
	if c.get() != got || got >= 40 {
		t.Errorf("after Abort: %d then %d characters reported", got, c.get())
	}
	k.Send("TT")
	waitFor(t, "a Send after Abort", func() bool { return c.get() == got+2 })
}

// TestWinKeyerProgress: each echoed character reports it with the
// characters the keyer was not given before it; going idle reports the
// rest.
func TestWinKeyerProgress(t *testing.T) {
	p := newFakePort()
	p.in <- []byte{23} // the version, answering host open
	w, err := OpenWinKeyer(p, 28, WinKeyerMode{Paddle: "Iambic B"}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer close(p.in)
	var c counter
	w.OnSent(c.add)
	w.Send("CQ ~TEST~")
	for _, b := range "CQ T" {
		p.in <- []byte{byte(b)}
	}
	waitFor(t, "four echoes", func() bool { return c.get() == 5 })
	c.mu.Lock()
	calls := c.calls
	c.mu.Unlock()
	if len(calls) != 4 || calls[3] != 2 { // "~T" together
		t.Errorf("reports %v, want [1 1 1 2]", calls)
	}
	p.in <- []byte{0xC4} // busy
	p.in <- []byte{0xC0} // idle: E S T ~ are done
	waitFor(t, "idle", func() bool { return c.get() == len(Plain("CQ ~TEST~")) })
	w.Send("TU")
	w.Abort()
	p.in <- []byte{'T'}
	time.Sleep(20 * time.Millisecond)
	if c.get() != len(Plain("CQ ~TEST~")) {
		t.Errorf("an echo after Abort was reported: %d", c.get())
	}
}
