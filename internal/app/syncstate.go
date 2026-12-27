package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/network"
)

// SyncJournalExt is the suffix of the file beside a networked log that
// takes the changes to its sync state while the log is open, so that a
// logged QSO does not have the whole state written again.
const SyncJournalExt = ".sync.jsonl"

// syncState is what a station remembers about its copy of the server's
// log. Ordering comes only from the server's sequence numbers, never
// from clocks: Revs holds the revision (server seq) each QSO is based
// on, LastSeq the last change seen. See docs/NETWORK.md.
//
// Revs and Pending are changed with setRev and setPending, which note
// what save has to write.
type syncState struct {
	Addr  string `json:"addr"`  // server host:port
	Name  string `json:"name"`  // server name, for display
	Epoch string `json:"epoch"` // the server log this copies
	// Client identifies this copy to the server. It stays when the
	// station ID changes, so the server lists the station once.
	Client  string           `json:"client"`
	LastSeq int64            `json:"last_seq"` // 0: never caught up (full digest)
	Revs    map[string]int64 `json:"revs"`     // GUID → revision
	// Pending are local changes the server has not acknowledged:
	// GUID → opPut or opDel.
	Pending map[string]string `json:"pending"`
	// Gen is a random name for this version of the file. The lines of the
	// journal carry it: those of another version are out of date.
	Gen string `json:"gen,omitempty"`

	journal  *os.File        // nil: the next save writes the whole file
	lines    int             // in the journal
	all      bool            // something the journal does not hold has changed
	touched  map[string]bool // GUIDs to write
	savedSeq int64           // LastSeq as written
}

const (
	opPut = "put"
	opDel = "del"
)

// syncLine is a line of the journal: LastSeq and the QSOs that changed.
type syncLine struct {
	Gen     string    `json:"gen"`
	LastSeq int64     `json:"last_seq"`
	Set     []syncSet `json:"set,omitempty"`
}

// syncSet is a QSO's entry in Revs (0: none) and Pending ("": none).
type syncSet struct {
	GUID    string `json:"guid"`
	Rev     int64  `json:"rev,omitempty"`
	Pending string `json:"pending,omitempty"`
}

// maxSyncLines is how long the journal gets before the whole state is
// written again; a save of more QSOs than that writes it at once.
const maxSyncLines = 1000

func newSyncState() *syncState {
	return &syncState{Revs: map[string]int64{}, Pending: map[string]string{}, Client: newClientID()}
}

// newClientID makes the random ID of a station's copy of a server log.
func newClientID() string { return network.NewNonce()[:16] }

// syncJournalPath is the journal of the sync state file path.
func syncJournalPath(path string) string { return path[:len(path)-len(SyncExt)] + SyncJournalExt }

// setRev sets the revision a QSO is based on; 0 removes it.
func (ss *syncState) setRev(guid string, rev int64) {
	if rev == 0 {
		delete(ss.Revs, guid)
	} else {
		ss.Revs[guid] = rev
	}
	ss.touch(guid)
}

// setPending sets the change the server has yet to acknowledge; ""
// removes it.
func (ss *syncState) setPending(guid, op string) {
	if op == "" {
		delete(ss.Pending, guid)
	} else {
		ss.Pending[guid] = op
	}
	ss.touch(guid)
}

func (ss *syncState) touch(guid string) {
	if ss.touched == nil {
		ss.touched = map[string]bool{}
	}
	ss.touched[guid] = true
}

func loadSyncState(path string) (*syncState, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ss := newSyncState()
	client := ss.Client
	ss.Client = ""
	if err := json.Unmarshal(b, ss); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if ss.Revs == nil {
		ss.Revs = map[string]int64{}
	}
	if ss.Pending == nil {
		ss.Pending = map[string]string{}
	}
	if ss.Client == "" {
		ss.Client = client
	}
	// The journal is still there when the program did not end in order.
	b, err = os.ReadFile(syncJournalPath(path))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for r := bufio.NewReader(bytes.NewReader(b)); ; {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return ss, nil // the end, or a line cut short by a crash
		}
		var l syncLine
		if json.Unmarshal(line, &l) != nil || l.Gen == "" || l.Gen != ss.Gen {
			continue
		}
		ss.LastSeq = l.LastSeq
		for _, e := range l.Set {
			ss.setRev(e.GUID, e.Rev)
			ss.setPending(e.GUID, e.Pending)
		}
	}
}

// save puts what changed on the disk: a line in the journal, or the whole
// state when the journal is long or was not started by this program run.
func (ss *syncState) save(path string) error {
	if len(ss.touched) == 0 && ss.LastSeq == ss.savedSeq && !ss.all && ss.journal != nil {
		return nil
	}
	if ss.journal == nil || ss.all || ss.lines >= maxSyncLines || len(ss.touched) > maxSyncLines {
		return ss.saveAll(path)
	}
	l := syncLine{Gen: ss.Gen, LastSeq: ss.LastSeq}
	for g := range ss.touched {
		l.Set = append(l.Set, syncSet{GUID: g, Rev: ss.Revs[g], Pending: ss.Pending[g]})
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = ss.journal.Write(append(b, '\n'))
	if err == nil {
		err = ss.journal.Sync()
	}
	if err != nil {
		return ss.saveAll(path) // the journal may end in half a line
	}
	ss.lines++
	ss.saved()
	return nil
}

// saveAll writes the whole state and empties the journal. A crash in
// between leaves lines that the new Gen makes out of date.
func (ss *syncState) saveAll(path string) error {
	ss.closeJournal()
	ss.Gen = newClientID()
	b, err := json.Marshal(ss)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFile(path, b, 0o644); err != nil {
		return err
	}
	ss.saved()
	jp := syncJournalPath(path)
	if f, err := os.OpenFile(jp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		ss.journal, ss.lines = f, 0
	} // else the next save writes everything again
	return nil
}

func (ss *syncState) saved() {
	ss.touched, ss.all, ss.savedSeq = nil, false, ss.LastSeq
}

func (ss *syncState) closeJournal() {
	if ss.journal != nil {
		ss.journal.Close()
		ss.journal = nil
	}
}

// finish writes the whole state and removes the journal: the log is
// closed.
func (ss *syncState) finish(path string) error {
	if err := ss.saveAll(path); err != nil {
		return err
	}
	ss.closeJournal()
	if err := os.Remove(syncJournalPath(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
