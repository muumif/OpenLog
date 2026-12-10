// Package lookup queries online callsign databases (QRZ.com XML and
// HamQTH.com XML).
package lookup

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/muumif/openlog/internal/httpx"
)

// Result is the information shown in the extra info window.
type Result struct {
	Call    string `json:"call"`
	Name    string `json:"name"`
	QTH     string `json:"qth"`
	State   string `json:"state"`
	County  string `json:"county"`
	Country string `json:"country"`
	Grid    string `json:"grid"`
	CQZone  string `json:"cq_zone"`
	ITUZone string `json:"itu_zone"`
	Email   string `json:"email"`
	Image   string `json:"image,omitempty"` // URL of the operator's photo, if they put one up
	Source  string `json:"source"`
}

// Page is the call's page on the service that answered (QRZ.com or
// HamQTH), for opening in a browser; "" for any other source.
func (r Result) Page() string {
	call := url.PathEscape(strings.ToUpper(r.Call))
	switch {
	case r.Call == "":
		return ""
	case r.Source == "QRZ.com":
		return "https://www.qrz.com/db/" + call
	case r.Source == "HamQTH":
		return "https://www.hamqth.com/" + call
	}
	return ""
}

// Service looks up a callsign.
type Service interface {
	Lookup(ctx context.Context, call string) (Result, error)
}

// ErrNotFound is returned for unknown callsigns.
var ErrNotFound = errors.New("callsign not found")

// QRZ implements the QRZ.com XML API.
type QRZ struct {
	User, Password string
	Endpoint       string // default https://xmldata.qrz.com/xml/current/
	Client         *http.Client
	mu             sync.Mutex
	key            string
}

type qrzDB struct {
	Session struct {
		Key   string `xml:"Key"`
		Error string `xml:"Error"`
	} `xml:"Session"`
	Callsign struct {
		Call    string `xml:"call"`
		Fname   string `xml:"fname"`
		Name    string `xml:"name"`
		Addr2   string `xml:"addr2"`
		State   string `xml:"state"`
		County  string `xml:"county"`
		Country string `xml:"country"`
		Grid    string `xml:"grid"`
		CQZone  string `xml:"cqzone"`
		ITUZone string `xml:"ituzone"`
		Email   string `xml:"email"`
		Image   string `xml:"image"`
	} `xml:"Callsign"`
}

func (q *QRZ) endpoint() string {
	if q.Endpoint != "" {
		return q.Endpoint
	}
	return "https://xmldata.qrz.com/xml/current/"
}

func (q *QRZ) get(ctx context.Context, params url.Values) (qrzDB, error) {
	return getXML[qrzDB](ctx, q.Client, q.endpoint(), params)
}

// getXML asks a lookup service's XML API and decodes the answer.
func getXML[T any](ctx context.Context, client *http.Client, endpoint string, params url.Values) (T, error) {
	var out T
	data, err := httpx.Request{Client: client}.Get(ctx, endpoint+"?"+params.Encode())
	if err != nil {
		return out, err
	}
	return out, xml.Unmarshal(data, &out)
}

// Lookup returns QRZ data for call, logging in when needed.
func (q *QRZ) Lookup(ctx context.Context, call string) (Result, error) {
	q.mu.Lock()
	key := q.key
	q.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if key == "" {
			db, err := q.get(ctx, url.Values{"username": {q.User}, "password": {q.Password}, "agent": {"openlog"}})
			if err != nil {
				return Result{}, err
			}
			if db.Session.Key == "" {
				return Result{}, fmt.Errorf("QRZ login: %s", db.Session.Error)
			}
			key = db.Session.Key
			q.mu.Lock()
			q.key = key
			q.mu.Unlock()
		}
		db, err := q.get(ctx, url.Values{"s": {key}, "callsign": {call}})
		if err != nil {
			return Result{}, err
		}
		if db.Session.Key == "" { // session expired
			key = ""
			continue
		}
		if db.Callsign.Call == "" {
			return Result{}, ErrNotFound
		}
		c := db.Callsign
		return Result{Call: strings.ToUpper(c.Call), Name: strings.TrimSpace(c.Fname + " " + c.Name), QTH: c.Addr2,
			State: c.State, County: c.County, Country: c.Country, Grid: c.Grid, CQZone: c.CQZone, ITUZone: c.ITUZone,
			Email: c.Email, Image: c.Image, Source: "QRZ.com"}, nil
	}
	return Result{}, errors.New("QRZ session error")
}

// HamQTH implements the HamQTH.com XML API.
type HamQTH struct {
	User, Password string
	Endpoint       string // default https://www.hamqth.com/xml.php
	Client         *http.Client
	mu             sync.Mutex
	session        string
}

type hamqthResp struct {
	Session struct {
		ID    string `xml:"session_id"`
		Error string `xml:"error"`
	} `xml:"session"`
	Search struct {
		Callsign string `xml:"callsign"`
		Nick     string `xml:"nick"`
		Name     string `xml:"adr_name"`
		QTH      string `xml:"qth"`
		Country  string `xml:"country"`
		Grid     string `xml:"grid"`
		State    string `xml:"us_state"`
		County   string `xml:"us_county"`
		CQ       string `xml:"cq"`
		ITU      string `xml:"itu"`
		Email    string `xml:"email"`
		Picture  string `xml:"picture"`
	} `xml:"search"`
}

func (h *HamQTH) endpoint() string {
	if h.Endpoint != "" {
		return h.Endpoint
	}
	return "https://www.hamqth.com/xml.php"
}

func (h *HamQTH) get(ctx context.Context, params url.Values) (hamqthResp, error) {
	return getXML[hamqthResp](ctx, h.Client, h.endpoint(), params)
}

// Lookup returns HamQTH data for call.
func (h *HamQTH) Lookup(ctx context.Context, call string) (Result, error) {
	h.mu.Lock()
	sid := h.session
	h.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if sid == "" {
			r, err := h.get(ctx, url.Values{"u": {h.User}, "p": {h.Password}})
			if err != nil {
				return Result{}, err
			}
			if r.Session.ID == "" {
				return Result{}, fmt.Errorf("HamQTH login: %s", r.Session.Error)
			}
			sid = r.Session.ID
			h.mu.Lock()
			h.session = sid
			h.mu.Unlock()
		}
		r, err := h.get(ctx, url.Values{"id": {sid}, "callsign": {call}, "prg": {"openlog"}})
		if err != nil {
			return Result{}, err
		}
		if strings.Contains(strings.ToLower(r.Session.Error), "session") {
			sid = ""
			continue
		}
		if r.Search.Callsign == "" {
			return Result{}, ErrNotFound
		}
		s := r.Search
		name := s.Nick
		if name == "" {
			name = s.Name
		}
		return Result{Call: strings.ToUpper(s.Callsign), Name: name, QTH: s.QTH, State: s.State, County: s.County,
			Country: s.Country, Grid: s.Grid, CQZone: s.CQ, ITUZone: s.ITU, Email: s.Email, Image: s.Picture, Source: "HamQTH"}, nil
	}
	return Result{}, errors.New("HamQTH session error")
}
