package logstore

import (
	"database/sql"
	"time"
)

// QTC is one QTC record (WAE contest traffic), table qtcdata.
type QTC struct {
	ID          int
	FreqKHz     float64
	Band        string
	Mode        string
	Time        time.Time // when the QTC was exchanged
	Call        string    // station the QTC was sent to / received from
	Group       string    // QTC series, e.g. "1/10"
	Number      string
	QTCTime     string // HHMM of the reported QSO
	QTCCall     string
	QTCSerial   string
	QTCBand     string
	OriginStnID string
	OriginID    int
	Sent        bool
}

// QTCs returns all QTC records.
func (s *Store) QTCs() ([]QTC, error) {
	rows, err := s.db.Query("select idqtc,frequency,band,mode,datatime,callsign,datagroup,datanumber,qtctime,qtccall,qtcserial,qtcband,originstnid,originidqtc,issentqtc from qtcdata order by idqtc")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QTC
	for rows.Next() {
		var q QTC
		var band, mode, call, grp, num, qt, qc, qs, qb, origin sql.NullString
		var freq sql.NullFloat64
		var origID sql.NullInt64
		var sent sql.NullBool
		var dt any
		if err := rows.Scan(&q.ID, &freq, &band, &mode, &dt, &call, &grp, &num, &qt, &qc, &qs, &qb, &origin, &origID, &sent); err != nil {
			return nil, err
		}
		q.FreqKHz, q.Band, q.Mode, q.Time, q.Call = freq.Float64, band.String, mode.String, parseTime(dt), call.String
		q.Group, q.Number, q.QTCTime, q.QTCCall, q.QTCSerial, q.QTCBand = grp.String, num.String, qt.String, qc.String, qs.String, qb.String
		q.OriginStnID, q.OriginID, q.Sent = origin.String, int(origID.Int64), sent.Bool
		out = append(out, q)
	}
	return out, rows.Err()
}

// SaveQTC inserts or replaces a QTC; zero ID allocates one.
func (s *Store) SaveQTC(q *QTC) error {
	return s.tx(func(tx *sql.Tx) error {
		if q.ID == 0 {
			var n sql.NullInt64
			if err := tx.QueryRow("select max(idqtc) from qtcdata").Scan(&n); err != nil {
				return err
			}
			q.ID = int(n.Int64) + 1
		}
		if _, err := tx.Exec("delete from qtcdata where idqtc=?", q.ID); err != nil {
			return err
		}
		_, err := tx.Exec(`insert into qtcdata (idqtc,frequency,band,mode,datatime,callsign,datagroup,datanumber,qtctime,qtccall,qtcserial,qtcband,originstnid,originidqtc,issentqtc)
values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, q.ID, q.FreqKHz, q.Band, q.Mode, formatTime(q.Time), q.Call, q.Group, q.Number,
			q.QTCTime, q.QTCCall, q.QTCSerial, q.QTCBand, q.OriginStnID, q.OriginID, q.Sent)
		return err
	})
}

// DeleteQTC removes a QTC record.
func (s *Store) DeleteQTC(id int) error {
	return s.tx(func(tx *sql.Tx) error {
		_, err := tx.Exec("delete from qtcdata where idqtc=?", id)
		return err
	})
}

// Sked is a scheduled contact (table skeds).
type Sked struct {
	Call     string
	Time     time.Time
	FreqKHz  float64
	Mode     string
	Comments string
}

// Skeds returns all skeds ordered by time.
func (s *Store) Skeds() ([]Sked, error) {
	rows, err := s.db.Query("select callsign,skedtime,frequency,mode,comments from skeds order by skedtime")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sked
	for rows.Next() {
		var k Sked
		var t any
		var freq sql.NullFloat64
		var mode, comments sql.NullString
		if err := rows.Scan(&k.Call, &t, &freq, &mode, &comments); err != nil {
			return nil, err
		}
		k.Time, k.FreqKHz, k.Mode, k.Comments = parseTime(t), freq.Float64, mode.String, comments.String
		out = append(out, k)
	}
	return out, rows.Err()
}

// AddSked stores a sked.
func (s *Store) AddSked(k Sked) error {
	return s.tx(func(tx *sql.Tx) error {
		_, err := tx.Exec("insert into skeds (callsign,skedtime,frequency,mode,comments) values (?,?,?,?,?)",
			k.Call, formatTime(k.Time), k.FreqKHz, k.Mode, k.Comments)
		return err
	})
}

// DeleteSked removes a sked by call and time.
func (s *Store) DeleteSked(call string, t time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		_, err := tx.Exec("delete from skeds where callsign=? and skedtime=?", call, formatTime(t))
		return err
	})
}

// MultPlan is a planned multiplier (mult_plan) used by the multiplier windows.
type MultPlan struct {
	Mult   int
	MultID string
	Band   string
	Mode   string
}

// MultPlans returns all planned multipliers.
func (s *Store) MultPlans() ([]MultPlan, error) {
	rows, err := s.db.Query("SELECT multnumber, multid, band, mode FROM mult_plan")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MultPlan
	for rows.Next() {
		var p MultPlan
		if err := rows.Scan(&p.Mult, &p.MultID, &p.Band, &p.Mode); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetMultPlan adds or removes a planned multiplier.
func (s *Store) SetMultPlan(p MultPlan, planned bool) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("delete from mult_plan where multnumber=? and multid=? and band=? and mode=?", p.Mult, p.MultID, p.Band, p.Mode); err != nil {
			return err
		}
		if !planned {
			return nil
		}
		_, err := tx.Exec("insert into mult_plan (multnumber, multid, band, mode) values (?,?,?,?)", p.Mult, p.MultID, p.Band, p.Mode)
		return err
	})
}

// WindowLayout is a stored window position (table formlayout).
type WindowLayout struct {
	FormID        int
	Visible       bool
	X, Y          int
	FontName      string
	FontSize      int
	Width, Height int
	Flag          string
	TitleColor    string
	FixedSize     int
}

// Layouts returns stored window layouts.
func (s *Store) Layouts() ([]WindowLayout, error) {
	rows, err := s.db.Query("select idform,state,locx,locy,fontname,fontsize,width,height,flag,titlecolor,fixedsize from formlayout")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WindowLayout
	for rows.Next() {
		var l WindowLayout
		var font, flag, title sql.NullString
		var fixed sql.NullInt64
		if err := rows.Scan(&l.FormID, &l.Visible, &l.X, &l.Y, &font, &l.FontSize, &l.Width, &l.Height, &flag, &title, &fixed); err != nil {
			return nil, err
		}
		l.FontName, l.Flag, l.TitleColor, l.FixedSize = font.String, flag.String, title.String, int(fixed.Int64)
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveLayouts stores window layouts, replacing the rows of those forms.
func (s *Store) SaveLayouts(ls []WindowLayout) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, l := range ls {
			// Replace only the forms being saved, so another program's
			// rows stay untouched.
			if _, err := tx.Exec("delete from formlayout where idform=?", l.FormID); err != nil {
				return err
			}
			if _, err := tx.Exec("insert into formlayout (idform,state,locx,locy,fontname,fontsize,width,height,flag,titlecolor,fixedsize) values (?,?,?,?,?,?,?,?,?,?,?)",
				l.FormID, l.Visible, l.X, l.Y, l.FontName, l.FontSize, l.Width, l.Height, l.Flag, l.TitleColor, l.FixedSize); err != nil {
				return err
			}
		}
		return nil
	})
}
