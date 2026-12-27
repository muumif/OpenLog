package logstore

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

// NotesExt is the suffix of the file beside a log that keeps the
// operators' notes on its QSOs (qso.QSO.Note). The notes are not in the
// log file, whose tables stay as other programs read and write them.
const NotesExt = ".notes.csv"

// NotesPath is the notes file of the log at logPath.
func NotesPath(logPath string) string { return logPath + NotesExt }

// notesHeader names the columns of the notes file. A row is added for
// every change of a note, so the file is its history; the last row of a
// QSO (by GUID: its number and call can change) is its note now, and an
// empty note removes it.
var notesHeader = []string{"time_utc", "station", "qso", "call", "band", "mode", "note", "guid"}

// notesTime is how a note's time is written: UTC, to the second.
const notesTime = "2006-01-02 15:04:05"

// note is the latest note on one QSO.
type note struct {
	text string
	by   string    // station that wrote it
	at   time.Time // when, UTC
}

// noteFile is a log's notes file, read when the log is opened and added
// to as notes change.
type noteFile struct {
	path string
	mu   sync.Mutex
	f    *os.File        // opened at the first change
	torn bool            // the file may end in half a row: start the next on a new line
	by   map[string]note // latest note by QSO GUID; removed notes are left out
}

// openNotes reads the notes file at path; a missing file has no notes.
// Every row is one line (record keeps line breaks out of the fields), and
// each line is read on its own, so a line that cannot be read, such as
// half a row written when the computer stopped, spoils only itself.
func openNotes(path string) (*noteFile, error) {
	n := &noteFile{path: path, by: map[string]note{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return n, nil
	}
	if err != nil {
		return nil, fmt.Errorf("notes: %w", err)
	}
	n.torn = len(b) > 0 && b[len(b)-1] != '\n'
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		rec, err := csv.NewReader(bytes.NewReader(bytes.TrimSuffix(line, []byte{'\r'}))).Read()
		if err != nil || len(rec) < len(notesHeader) || rec[0] == notesHeader[0] {
			continue
		}
		at, _ := time.ParseInLocation(notesTime, rec[0], time.UTC)
		guid := rec[7]
		if rec[6] == "" {
			delete(n.by, guid)
		} else {
			n.by[guid] = note{text: rec[6], by: rec[1], at: at}
		}
	}
	return n, nil
}

// fill gives the QSOs their notes.
func (n *noteFile) fill(qsos []*qso.QSO) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, q := range qsos {
		nt := n.by[q.GUID]
		q.Note, q.NoteBy, q.NoteTime = nt.text, nt.by, nt.at
	}
}

// record adds a row for each QSO whose note differs from the one on file,
// and puts the rows on the disk. A note without a time is given the
// present one.
func (n *noteFile) record(qsos []*qso.QSO) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	changed := map[string]note{}
	for _, q := range qsos {
		cur, ok := changed[q.GUID]
		if !ok {
			cur = n.by[q.GUID]
		}
		text := oneLine(q.Note)
		if q.GUID == "" || text == cur.text {
			continue
		}
		at := q.NoteTime
		if at.IsZero() {
			at = time.Now()
		}
		nt := note{text: text, by: oneLine(q.NoteBy), at: at.UTC().Truncate(time.Second)}
		w.Write([]string{nt.at.Format(notesTime), nt.by, strconv.Itoa(q.ID), oneLine(q.Call), q.Band, q.Mode, nt.text, q.GUID})
		changed[q.GUID] = nt
	}
	if len(changed) == 0 {
		return nil
	}
	w.Flush()
	if err := n.write(buf.Bytes()); err != nil {
		return fmt.Errorf("notes: %w", err)
	}
	for g, nt := range changed {
		if nt.text == "" {
			delete(n.by, g)
		} else {
			n.by[g] = nt
		}
	}
	return nil
}

// oneLine puts s on one line: line breaks become spaces.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
}

// write appends rows, after the header when the file is new, and syncs.
func (n *noteFile) write(rows []byte) error {
	if n.f == nil {
		f, err := os.OpenFile(n.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		n.f = f
		if st, err := f.Stat(); err == nil && st.Size() == 0 {
			var h bytes.Buffer
			w := csv.NewWriter(&h)
			w.Write(notesHeader)
			w.Flush()
			rows = append(h.Bytes(), rows...)
		}
	}
	if n.torn {
		rows = append([]byte{'\n'}, rows...) // so that half a row spoils only itself
	}
	bw := bufio.NewWriter(n.f)
	_, err := bw.Write(rows)
	if err == nil {
		err = bw.Flush()
	}
	if err == nil {
		err = n.f.Sync()
	}
	n.torn = err != nil
	return err
}

// close closes the file if it was opened.
func (n *noteFile) close() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.f == nil {
		return nil
	}
	err := n.f.Close()
	n.f = nil
	return err
}
