// Package qso defines the log record used throughout the application.
// Fields mirror the log file's qsodata / qsodatacalc tables.
package qso

import "time"

// QSO is one log entry.
type QSO struct {
	ID          int       // idqso
	Band        string    // band name as used by contest files, e.g. "20"
	Period      int       // contest period number (for PERIOD contests)
	FreqKHz     float64   // frequency in kHz
	Mode        string    // CW, SSB, RTTY, FT8, ...
	Time        time.Time // QSO time, UTC
	Call        string    // worked callsign
	RST         string    // RST sent (qsodata.sent)
	RSTRcvd     string    // RST received (the first part of the rcvd column)
	Nr          int       // sent serial number
	Rcvd        string    // received exchange field 1
	RecInfo     string    // received exchange field 2
	RecInfo2    string    // received exchange field 3
	RecInfo3    string    // received exchange field 4
	Stn         string    // station/radio designator (RUN/MULT, STN1...)
	OriginStnID string    // network station that logged the QSO
	OriginID    int       // QSO id on the originating station
	XQSO        bool      // excluded from scoring (X-QSO in Cabrillo)
	Timestamp   time.Time // last modification time
	GUID        string    // qsoguid
	Operator    string    // operator callsign
	RecFile     int       // contest recorder file index
	RecPos      int       // position (seconds) in the recording
	Note        string    // the operator's note on the QSO (logstore.NotesExt, not the log file)
	NoteBy      string    // station that wrote the note
	NoteTime    time.Time // when the note was written, UTC

	Calc Calc // derived scoring data
}

// Calc holds the derived values stored in qsodatacalc.
type Calc struct {
	Points  float64
	Mults   [3]string // mult1..mult3 values that were NEW when the QSO was evaluated
	DXCC    string    // primary prefix of the worked entity
	CQZone  string
	ITUZone string
	Invalid bool // invalid QSO (zero points, not counted)
	Dupe    bool // duplicate according to DOUBLE_QSO
	MultKey int  // bit mask of which multipliers this QSO set (1,2,4)
	WPX     string
	Cont    string
	// Reason explains why a QSO is invalid, e.g. "exchange not valid".
	Reason string
}

// IsNewMult reports whether multiplier n (1-based) was new with this QSO.
func (c Calc) IsNewMult(n int) bool { return c.MultKey&(1<<(n-1)) != 0 }

// Counted reports whether the QSO contributes to the score.
func (q *QSO) Counted() bool { return !q.XQSO && !q.Calc.Dupe && !q.Calc.Invalid }

// ExchangeFields are the received exchange fields by their contest-file
// names, in entry order.
var ExchangeFields = [...]string{"RCVD", "RECINFO", "RECINFO2", "RECINFO3"}

// ExchangeRef returns the received exchange field called name (one of
// ExchangeFields), or nil for another name.
func (q *QSO) ExchangeRef(name string) *string {
	switch name {
	case "RCVD":
		return &q.Rcvd
	case "RECINFO":
		return &q.RecInfo
	case "RECINFO2":
		return &q.RecInfo2
	case "RECINFO3":
		return &q.RecInfo3
	}
	return nil
}

// Exchange returns the received exchange field called name, or "".
func (q *QSO) Exchange(name string) string {
	if p := q.ExchangeRef(name); p != nil {
		return *p
	}
	return ""
}
