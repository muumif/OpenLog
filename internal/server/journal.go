package server

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"

	"github.com/muumif/openlog/internal/fsutil"
)

// JournalExt is the suffix of the change journal beside the master log.
const JournalExt = ".journal.jsonl"

// rev is the server's record of one QSO: the seq of its last change.
type rev struct {
	Seq int64  `json:"seq"`
	By  string `json:"by,omitempty"` // station that made the change
	Del bool   `json:"del,omitempty"`
}

// journalLine is one line of the journal: the first holds Epoch and the
// highest seq used so far; Clean is the last line of a journal that was
// closed in order.
type journalLine struct {
	Clean bool   `json:"clean,omitempty"`
	Epoch string `json:"epoch,omitempty"`
	GUID  string `json:"guid,omitempty"`
	rev
}

// journal orders the master log's changes. Every accepted change gets
// the next seq, a counter that only goes up; stations ask for "changes
// after seq N" when they reconnect. It is a file beside the log (not a
// table in it) so the log file keeps the format other programs read.
// Deleted QSOs stay as tombstones, so stations that were away learn of
// the delete.
type journal struct {
	path  string
	f     *os.File
	epoch string
	seq   int64
	revs  map[string]rev
	torn  bool // the last write failed and may have left half a line
}

// seqJump is how far the seq skips ahead when the journal was not closed
// in order (a crash, a power cut). Should its last lines be missing, the
// stations have seen seqs it does not know of, and would take new
// changes with the same seqs for old ones.
const seqJump = 1000

// newEpoch makes a random log identity.
func newEpoch() string {
	var b [12]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// openJournal reads (or starts) the journal of a log and brings it in
// line with the log's QSOs: a QSO the journal does not know gets a seq,
// a journalled delete the log still holds is listed in toDelete (the
// server finishes it), and a QSO the journal holds that the log lacks
// becomes a tombstone. The file is then rewritten with one line per QSO.
func openJournal(path string, guids []string) (j *journal, toDelete []string, err error) {
	j = &journal{path: path, revs: map[string]rev{}}
	if b, err := os.ReadFile(path); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		clean := false
		for sc.Scan() {
			var l journalLine
			clean = false
			if json.Unmarshal(sc.Bytes(), &l) != nil {
				continue // a line cut short by a crash
			}
			if l.Clean {
				clean = true
				continue
			}
			if l.Epoch != "" {
				j.epoch, j.seq = l.Epoch, max(j.seq, l.Seq)
				continue
			}
			if l.GUID == "" {
				continue
			}
			j.revs[l.GUID] = l.rev
			j.seq = max(j.seq, l.Seq)
		}
		if !clean {
			j.seq += seqJump
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	if j.epoch == "" {
		j.epoch, j.seq, j.revs = newEpoch(), 0, map[string]rev{}
	}
	inLog := map[string]bool{}
	for _, g := range guids {
		inLog[g] = true
		r, ok := j.revs[g]
		switch {
		case !ok:
			j.seq++
			j.revs[g] = rev{Seq: j.seq}
		case r.Del:
			toDelete = append(toDelete, g)
		}
	}
	for g, r := range j.revs {
		if !r.Del && !inLog[g] {
			j.seq++
			j.revs[g] = rev{Seq: j.seq, Del: true}
		}
	}
	if err := j.compact(); err != nil {
		return nil, nil, err
	}
	j.f, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	return j, toDelete, err
}

// compact rewrites the file with the epoch and one line per QSO.
func (j *journal) compact() error {
	var buf bytes.Buffer
	b, _ := json.Marshal(journalLine{Epoch: j.epoch, rev: rev{Seq: j.seq}})
	buf.Write(append(b, '\n'))
	for _, g := range j.sorted(0) {
		b, _ := json.Marshal(journalLine{GUID: g, rev: j.revs[g]})
		buf.Write(append(b, '\n'))
	}
	return fsutil.WriteFile(j.path, buf.Bytes(), 0o644)
}

// add records changes and gives each its seq. The lines are on the disk
// before the changes are acknowledged. When that fails no seq is used.
func (j *journal) add(entries []journalLine) error {
	var buf []byte
	for i := range entries {
		entries[i].Seq = j.seq + int64(i) + 1
		b, _ := json.Marshal(entries[i])
		buf = append(buf, b...)
		if i < len(entries)-1 {
			buf = append(buf, '\n')
		}
	}
	if err := j.write(buf); err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	for _, e := range entries {
		j.seq = e.Seq
		j.revs[e.GUID] = e.rev
	}
	return nil
}

// write appends a line, or several, and puts them on the disk.
func (j *journal) write(lines []byte) error {
	b := append(lines, '\n')
	if j.torn {
		b = append([]byte{'\n'}, b...) // so that half a line spoils only itself
	}
	_, err := j.f.Write(b)
	if err == nil {
		err = j.f.Sync()
	}
	j.torn = err != nil
	return err
}

// sorted lists the GUIDs changed after seq, oldest change first.
func (j *journal) sorted(after int64) []string {
	var out []string
	for g, r := range j.revs {
		if r.Seq > after {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(a, b int) bool { return j.revs[out[a]].Seq < j.revs[out[b]].Seq })
	return out
}

func (j *journal) close() error {
	if j.f == nil {
		return nil
	}
	b, _ := json.Marshal(journalLine{Clean: true})
	return errors.Join(j.write(b), j.f.Close())
}

func splitHostPort(addr string) (string, int, error) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(p)
	return h, n, err
}
