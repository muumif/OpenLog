// Package network links multi-operator stations. One station runs the
// server (hub); others connect as clients. Messages are JSON lines over TCP.
package network

import (
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// Kind identifies a message type.
type Kind string

// Message kinds.
const (
	KindHello     Kind = "hello"     // client introduces itself
	KindSync      Kind = "sync"      // QSO added/changed
	KindDelete    Kind = "delete"    // QSO deleted
	KindSyncReq   Kind = "sync_req"  // request all QSOs
	KindSyncQTC   Kind = "sync_qtc"  // QTC record
	KindTXReq     Kind = "tx_req"    // ask for transmit permission
	KindTXStatus  Kind = "tx_status" // transmitting / idle
	KindText      Kind = "text"      // operator talk
	KindSked      Kind = "sked"      // sked passed to another station
	KindInfo      Kind = "info"      // station info: band, mode, freq, operator
	KindStatus    Kind = "status"    // network status list
	KindNumberReq Kind = "nr_req"    // serial number request
	KindNumber    Kind = "nr"        // serial number reply
	KindAbort     Kind = "abort"     // stop transmitting
	KindPartner   Kind = "partner"   // partner window message
	KindSpot      Kind = "spot"      // share a DX spot
	KindTime      Kind = "time"      // time synchronisation
	KindGAB       Kind = "gab"       // GAB (operator chat log)
	KindPassFreq  Kind = "pass_freq" // pass a frequency / mult to another station
)

// Message is the envelope for all network traffic.
type Message struct {
	Kind    Kind       `json:"kind"`
	From    string     `json:"from"`         // station ID (A-Z, 0-9, _)
	To      string     `json:"to,omitempty"` // empty = everyone
	Time    time.Time  `json:"time"`
	QSO     *qso.QSO   `json:"qso,omitempty"`
	QSOs    []*qso.QSO `json:"qsos,omitempty"`
	GUID    string     `json:"guid,omitempty"`
	Text    string     `json:"text,omitempty"`
	Station *Station   `json:"station,omitempty"`
	List    []Station  `json:"list,omitempty"`
	Number  int        `json:"number,omitempty"`
	Band    string     `json:"band,omitempty"`
	Mode    string     `json:"mode,omitempty"`
	FreqKHz float64    `json:"freq,omitempty"`
	Call    string     `json:"call,omitempty"`
	TX      bool       `json:"tx,omitempty"`
	Data    any        `json:"data,omitempty"`
}

// Station describes a networked station for the status window.
type Station struct {
	ID       string    `json:"id"`
	Operator string    `json:"operator"`
	Band     string    `json:"band"`
	Mode     string    `json:"mode"`
	FreqKHz  float64   `json:"freq"`
	Role     string    `json:"role"` // RUN, MULT, S&P
	TX       bool      `json:"tx"`
	QSOs     int       `json:"qsos"`
	Seen     time.Time `json:"seen"`
}

// Network defaults.
const (
	DefaultPort      = 9888
	DefaultTimeout   = 30 * time.Second
	BroadcastAddress = "127.255.255.255:12060"
)
