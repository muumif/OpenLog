package network

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"
)

// NewNonce returns a fresh random challenge.
func NewNonce() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// MAC proves knowledge of the password for one challenge and station:
// HMAC-SHA256(password, nonce "|" station). The password itself never
// crosses the network. See docs/NETWORK.md for what this does not
// protect against.
func MAC(password, nonce, station string) string {
	h := hmac.New(sha256.New, []byte(password))
	h.Write([]byte(nonce + "|" + station))
	return hex.EncodeToString(h.Sum(nil))
}

// CheckMAC reports whether mac answers the challenge for password.
func CheckMAC(password, nonce, station, mac string) bool {
	return hmac.Equal([]byte(MAC(password, nonce, station)), []byte(mac))
}

// Reasons a server rejects a station (Message.Reason of KindReject).
const (
	ReasonPassword  = "wrong password"
	ReasonProto     = "different OpenLog network version"
	ReasonStationID = "station ID already connected"
	ReasonBadID     = "station ID may only use A-Z, 0-9 and _"
	ReasonNoLog     = "the server has no log open"
)

// RejectError is a server's refusal.
type RejectError struct{ Reason string }

func (e *RejectError) Error() string { return "server refused: " + e.Reason }

// ErrPasswordNeeded is returned by Dial when the server wants a password
// and none was given.
var ErrPasswordNeeded = errors.New("the server needs a password")

// Hello is what a station tells the server when it connects.
type Hello struct {
	Station string // station ID
	// Client identifies the station's copy of the server's log. It stays
	// when the station ID changes, so the server replaces the station's
	// entry instead of listing it twice.
	Client   string
	Operator string
	Password string // "" without
}

// WithPort adds the default port to an address without one.
func WithPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return net.JoinHostPort(addr, strconv.Itoa(DefaultPort))
	}
	return addr
}

// Dial connects to a server and runs the handshake, unless ctx ends first. It returns the open
// connection and the welcome message.
func Dial(ctx context.Context, addr string, h Hello) (*Conn, Message, error) {
	if !ValidStationID(h.Station) {
		return nil, Message{}, errors.New(ReasonBadID)
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	nc, err := d.DialContext(ctx, "tcp", WithPort(addr))
	if err != nil {
		return nil, Message{}, err
	}
	c := NewConn(nc)
	// The handshake ends with ctx too, not only the dialling.
	defer context.AfterFunc(ctx, func() { c.Close() })()
	fail := func(err error) (*Conn, Message, error) {
		c.Close()
		return nil, Message{}, err
	}
	ch, err := c.Read(HandshakeTimeout)
	if err != nil {
		return fail(fmt.Errorf("no answer from %s: %w", addr, err))
	}
	if ch.Kind != KindChallenge {
		return fail(fmt.Errorf("%s is not an OpenLog server", addr))
	}
	if ch.Proto != Proto {
		return fail(&RejectError{Reason: ReasonProto})
	}
	if ch.Auth && h.Password == "" {
		return fail(ErrPasswordNeeded)
	}
	hello := Message{Kind: KindHello, Proto: Proto, Station: h.Station, Client: h.Client, Operator: h.Operator}
	if ch.Auth {
		hello.MAC = MAC(h.Password, ch.Nonce, h.Station)
	}
	if err := c.Send(hello); err != nil {
		return fail(err)
	}
	w, err := c.Read(HandshakeTimeout)
	switch {
	case err != nil:
		return fail(fmt.Errorf("no welcome from %s: %w", addr, err))
	case w.Kind == KindReject:
		return fail(&RejectError{Reason: w.Reason})
	case w.Kind != KindWelcome || w.Server == nil:
		return fail(fmt.Errorf("unexpected %q from %s", w.Kind, addr))
	}
	return c, w, nil
}
