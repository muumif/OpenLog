// Package logstore reads and writes log files: SQLite databases with the
// schema defined in schema.go. OpenLog's .opl logs have the same format
// as .dxn (and .dxl) logs.
package logstore

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"

	"github.com/muumif/openlog/internal/qso"
)

// Store is an open log file.
type Store struct {
	db    *sql.DB
	path  string
	mu    sync.Mutex
	notes *noteFile // the notes on QSOs, a file beside the log (NotesExt)
}

// busyWait is how long a write waits for another program that has the
// log file locked before it fails.
const busyWait = 2 * time.Second

// Open opens or creates a log file and upgrades its schema if needed.
func Open(path string) (*Store, error) {
	// Transactions take the write lock at once: SQLite only waits
	// (busyWait) for another program's lock at the start of one, not
	// when a transaction that has read goes on to write.
	db, err := sql.Open("sqlite", fmt.Sprintf("%s?_pragma=busy_timeout(%d)&_txlock=immediate", path, busyWait.Milliseconds()))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: path}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	if s.notes, err = openNotes(NotesPath(path)); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Path returns the file path.
func (s *Store) Path() string { return s.path }

// Close closes the log.
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.notes.close()) }

func (s *Store) init() error {
	var n int
	if err := s.db.QueryRow("select count(*) from sqlite_master where type='table' and name='dbinfo'").Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		err := s.tx(func(tx *sql.Tx) error {
			for _, stmt := range createStatements {
				if _, err := tx.Exec(stmt); err != nil {
					return fmt.Errorf("%s: %w", stmt, err)
				}
			}
			_, err := tx.Exec("insert into dbinfo (infokey,infovalue) values('DBVersion',?)", strconv.Itoa(SchemaVersion))
			return err
		})
		if err != nil {
			return err
		}
	}
	var v string
	if err := s.db.QueryRow("select infovalue from dbinfo where infokey='DBVersion'").Scan(&v); err != nil {
		return fmt.Errorf("not a log file: %w", err)
	}
	ver, _ := strconv.Atoi(v)
	if ver > SchemaVersion {
		return fmt.Errorf("log version %d is newer than supported %d", ver, SchemaVersion)
	}
	if ver == SchemaVersion {
		return s.migrateRSTRcvd()
	}
	err := s.tx(func(tx *sql.Tx) error {
		for ver < SchemaVersion {
			for _, stmt := range migrations[ver-1] {
				if _, err := tx.Exec(stmt); err != nil {
					return err
				}
			}
			ver++
			if _, err := tx.Exec("update dbinfo set infovalue=? where infokey='DBVersion'", strconv.Itoa(ver)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.migrateRSTRcvd()
}

func (s *Store) tx(fn func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Changes counts the rows written since the log was opened; it only
// grows, and stays the same while nothing is written.
func (s *Store) Changes() (n int64, err error) {
	err = s.db.QueryRow("select total_changes()").Scan(&n)
	return n, err
}

// QuickCheck runs SQLite's integrity check.
func (s *Store) QuickCheck() error {
	var res string
	if err := s.db.QueryRow("pragma quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return errors.New(res)
	}
	return nil
}

// ---- header and messages ----

// Header returns all headerinfo values.
func (s *Store) Header() (map[string]string, error) {
	return s.kv("select hdrname,hdrvalue from headerinfo")
}

// SetHeader replaces the header values given.
func (s *Store) SetHeader(values map[string]string) error {
	return s.tx(func(tx *sql.Tx) error {
		for k, v := range values {
			if _, err := tx.Exec("delete from headerinfo where hdrname=?", k); err != nil {
				return err
			}
			if _, err := tx.Exec("insert into headerinfo (hdrname,hdrvalue) values(?,?)", k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// Messages returns the stored CW/RTTY function key messages.
func (s *Store) Messages() (map[string]string, error) {
	return s.kv("select msgname,msgvalue from cwrttymsgs")
}

// SetMessages replaces all function key messages.
func (s *Store) SetMessages(values map[string]string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("delete from cwrttymsgs"); err != nil {
			return err
		}
		for k, v := range values {
			if _, err := tx.Exec("insert into cwrttymsgs (msgname,msgvalue) values(?,?)", k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) kv(query string) (map[string]string, error) {
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v.String
	}
	return out, rows.Err()
}

// ---- QSOs ----

const qsoColumns = "t1.idqso,t1.band,t1.period,t1.frequency,t1.mode,t1.qsotime,t1.callsign,t1.sent,t1.nr,t1.rcvd,t1.recinfo,t1.recinfo2,t1.recinfo3,t1.stn,t1.originstnid,t1.originidqso,t1.qsotimestamp,t1.qsoguid,t1.operator,t1.recfileindex,t1.recfileposition,t1.xqso"

// QSOs returns all QSOs ordered by id, with stored calc data when present.
func (s *Store) QSOs() ([]*qso.QSO, error) {
	rows, err := s.db.Query("select " + qsoColumns +
		",c.points,c.mult1,c.mult2,c.mult3,c.dxcc,c.cqzone,c.ituzone,c.invalidqso,c.doubleqso,c.multkey" +
		" from qsodata t1 left join qsodatacalc c on c.idqso=t1.idqso order by t1.idqso")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*qso.QSO
	for rows.Next() {
		q, err := scanQSO(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	s.notes.fill(out)
	return out, rows.Err()
}

type scanner interface{ Scan(...any) error }

func scanQSO(r scanner) (*qso.QSO, error) {
	var (
		q                                          qso.QSO
		band, mode, call, sent, rcvd, ri, ri2, ri3 sql.NullString
		stn, origin, op                            sql.NullString
		period, nr, originID, recIdx, recPos       sql.NullInt64
		freq                                       sql.NullFloat64
		qtime, tstamp                              any
		guid                                       any
		xqso                                       sql.NullBool
		pts                                        sql.NullFloat64
		m1, m2, m3, dxcc, cqz, ituz                sql.NullString
		inval, dbl                                 sql.NullBool
		mkey                                       sql.NullInt64
	)
	err := r.Scan(&q.ID, &band, &period, &freq, &mode, &qtime, &call, &sent, &nr, &rcvd, &ri, &ri2, &ri3,
		&stn, &origin, &originID, &tstamp, &guid, &op, &recIdx, &recPos, &xqso,
		&pts, &m1, &m2, &m3, &dxcc, &cqz, &ituz, &inval, &dbl, &mkey)
	if err != nil {
		return nil, err
	}
	q.Band, q.Mode, q.Call, q.RST = band.String, mode.String, call.String, sent.String
	q.RSTRcvd, q.Rcvd = splitRcvd(rcvd.String)
	q.RecInfo, q.RecInfo2, q.RecInfo3 = ri.String, ri2.String, ri3.String
	q.Stn, q.OriginStnID, q.Operator = stn.String, origin.String, op.String
	q.Period, q.Nr, q.OriginID = int(period.Int64), int(nr.Int64), int(originID.Int64)
	q.RecFile, q.RecPos = int(recIdx.Int64), int(recPos.Int64)
	q.FreqKHz, q.XQSO = freq.Float64, xqso.Bool
	q.Time, q.Timestamp = parseTime(qtime), parseTime(tstamp)
	q.GUID = parseGUID(guid)
	q.Calc = qso.Calc{
		Points: pts.Float64, Mults: [3]string{m1.String, m2.String, m3.String},
		DXCC: dxcc.String, CQZone: cqz.String, ITUZone: ituz.String,
		Invalid: inval.Bool, Dupe: dbl.Bool, MultKey: int(mkey.Int64),
	}
	return &q, nil
}

// timeFormat matches System.Data.SQLite's ISO8601 DateTime storage.
const timeFormat = "2006-01-02 15:04:05.0000000"

var timeLayouts = []string{timeFormat, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05.999999999-07:00", time.RFC3339Nano}

func parseTime(v any) time.Time {
	switch x := v.(type) {
	case time.Time:
		return x.UTC()
	case string:
		for _, l := range timeLayouts {
			if t, err := time.ParseInLocation(l, strings.TrimSuffix(x, "Z"), time.UTC); err == nil {
				return t.UTC()
			}
		}
	case []byte:
		return parseTime(string(x))
	case float64: // Julian day
		return time.Unix(int64((x-2440587.5)*86400), 0).UTC()
	}
	return time.Time{}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeFormat)
}

// parseGUID accepts System.Data.SQLite's binary GUID (16 bytes, .NET byte
// order) or a textual GUID.
func parseGUID(v any) string {
	switch x := v.(type) {
	case []byte:
		if len(x) == 16 {
			b := x
			return fmt.Sprintf("%02x%02x%02x%02x-%02x%02x-%02x%02x-%x-%x",
				b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8:10], b[10:16])
		}
		return string(x)
	case string:
		return strings.ToLower(x)
	}
	return ""
}

func guidBytes(g string) []byte {
	raw, err := hex.DecodeString(strings.ReplaceAll(g, "-", ""))
	if err != nil || len(raw) != 16 {
		return nil
	}
	return []byte{raw[3], raw[2], raw[1], raw[0], raw[5], raw[4], raw[7], raw[6],
		raw[8], raw[9], raw[10], raw[11], raw[12], raw[13], raw[14], raw[15]}
}

// NewGUID returns a random RFC 4122 v4 GUID.
func NewGUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// NextID returns the next free QSO id.
func (s *Store) NextID() (int, error) {
	var n sql.NullInt64
	err := s.db.QueryRow("SELECT MAX(idqso) FROM qsodata").Scan(&n)
	return int(n.Int64) + 1, err
}

// nextIDTx is NextID inside a transaction, so that ids handed out cannot
// be taken by a concurrent save.
func nextIDTx(tx *sql.Tx) (int, error) {
	var n sql.NullInt64
	err := tx.QueryRow("SELECT MAX(idqso) FROM qsodata").Scan(&n)
	return int(n.Int64) + 1, err
}

// Count returns the number of QSOs.
func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM qsodata").Scan(&n)
	return n, err
}

// Save inserts or replaces a QSO and its calc data. A zero ID gets the next id.
func (s *Store) Save(q *qso.QSO) error {
	q.Timestamp = time.Now().UTC()
	return s.SaveAll([]*qso.QSO{q})
}

// SaveAll writes many QSOs in one transaction (import, re-score). QSOs
// with a zero ID get the next free ids, and a GUID when they have none.
// Notes that changed then get their rows in the notes file.
func (s *Store) SaveAll(qsos []*qso.QSO) error {
	if err := s.saveAll(qsos); err != nil {
		return err
	}
	return s.notes.record(qsos)
}

func (s *Store) saveAll(qsos []*qso.QSO) error {
	return s.tx(func(tx *sql.Tx) error {
		next, err := nextIDTx(tx)
		if err != nil {
			return err
		}
		// Rows to replace: qsodatacalc has no index on idqso, so delete
		// their calc rows in a few set-based statements, not one table
		// scan per QSO. New ids cannot have calc rows yet.
		var existing []any
		for _, q := range qsos {
			if q.ID == 0 {
				q.ID = next
				next++
			} else {
				existing = append(existing, q.ID)
			}
			if q.GUID == "" {
				q.GUID = NewGUID()
			}
		}
		if err := deleteIDs(tx, "qsodata", existing); err != nil {
			return err
		}
		if err := deleteIDs(tx, "qsodatacalc", existing); err != nil {
			return err
		}
		ins, err := tx.Prepare(insertQSO)
		if err != nil {
			return err
		}
		defer ins.Close()
		calc, err := tx.Prepare(insertCalc)
		if err != nil {
			return err
		}
		defer calc.Close()
		for _, q := range qsos {
			if _, err := ins.Exec(q.ID, q.Band, q.Period, q.FreqKHz, q.Mode, formatTime(q.Time), q.Call, q.RST, q.Nr,
				joinRcvd(q.RSTRcvd, q.Rcvd), q.RecInfo, q.RecInfo2, q.RecInfo3, q.Stn, q.OriginStnID, q.OriginID, q.XQSO,
				formatTime(q.Timestamp), guidBytes(q.GUID), q.Operator, q.RecFile, q.RecPos); err != nil {
				return err
			}
			if err := execCalc(calc, q); err != nil {
				return err
			}
		}
		return nil
	})
}

// deleteChunk bounds the ids per "in (...)" list, below SQLite's limit
// on statement parameters.
const deleteChunk = 500

// deleteIDs deletes the rows of table whose idqso is in ids.
func deleteIDs(tx *sql.Tx, table string, ids []any) error {
	for len(ids) > 0 {
		n := min(len(ids), deleteChunk)
		q := "delete from " + table + " where idqso in (?" + strings.Repeat(",?", n-1) + ")"
		if _, err := tx.Exec(q, ids[:n]...); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

const insertQSO = `insert into qsodata (idqso,band,period,frequency,mode,qsotime,callsign,sent,nr,rcvd,recinfo,recinfo2,recinfo3,stn,originstnid,originidqso,xqso,qsotimestamp,qsoguid,operator,recfileindex,recfileposition)
values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

const insertCalc = `insert into qsodatacalc (idqso,points,mult1,mult2,mult3,dxcc,cqzone,ituzone,invalidqso,doubleqso,multkey)
values (?,?,?,?,?,?,?,?,?,?,?)`

func execCalc(st *sql.Stmt, q *qso.QSO) error {
	c := q.Calc
	_, err := st.Exec(q.ID, int(c.Points), c.Mults[0], c.Mults[1], c.Mults[2], c.DXCC, c.CQZone, c.ITUZone,
		c.Invalid, c.Dupe, c.MultKey)
	return err
}

// SaveCalc rewrites the calc data after re-scoring. qsos must be the
// whole log: the calc rows of QSOs not given are removed.
func (s *Store) SaveCalc(qsos []*qso.QSO) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("delete from qsodatacalc"); err != nil {
			return err
		}
		st, err := tx.Prepare(insertCalc)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, q := range qsos {
			if err := execCalc(st, q); err != nil {
				return err
			}
		}
		return nil
	})
}

// UpdateCalc replaces the calc rows of some QSOs (those whose score
// changed), leaving the others.
func (s *Store) UpdateCalc(qsos []*qso.QSO) error {
	return s.tx(func(tx *sql.Tx) error {
		ids := make([]any, len(qsos))
		for i, q := range qsos {
			ids[i] = q.ID
		}
		if err := deleteIDs(tx, "qsodatacalc", ids); err != nil {
			return err
		}
		st, err := tx.Prepare(insertCalc)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, q := range qsos {
			if err := execCalc(st, q); err != nil {
				return err
			}
		}
		return nil
	})
}

// Delete removes a QSO.
func (s *Store) Delete(id int) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("delete from qsodata where idqso=?", id); err != nil {
			return err
		}
		_, err := tx.Exec("delete from qsodatacalc where idqso=?", id)
		return err
	})
}

// DeleteAll removes all QSOs and QTCs (the "Delete all" command).
func (s *Store) DeleteAll() error {
	return s.tx(func(tx *sql.Tx) error {
		for _, t := range []string{"qsodata", "qsodatacalc", "qtcdata"} {
			if _, err := tx.Exec("delete from " + t); err != nil {
				return err
			}
		}
		return nil
	})
}
