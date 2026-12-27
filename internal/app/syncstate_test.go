package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestSyncStateJournal: the state read back after a crash is the one last
// saved, whether it went in the journal or in the whole file.
func TestSyncStateJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.opl"+SyncExt)
	ss := newSyncState()
	ss.Addr, ss.Epoch = "a:1", "e"
	same := func(what string) {
		t.Helper()
		got, err := loadSyncState(path)
		if err != nil {
			t.Fatal(err)
		}
		if got.LastSeq != ss.LastSeq || got.Addr != ss.Addr || got.Client != ss.Client ||
			!reflect.DeepEqual(got.Revs, ss.Revs) || !reflect.DeepEqual(got.Pending, ss.Pending) {
			t.Fatalf("%s: read %+v, want %+v", what, got, ss)
		}
	}
	for i := range maxSyncLines + 20 { // past one rewrite
		g := fmt.Sprint("q", i%50)
		switch i % 5 {
		case 0, 1:
			ss.setPending(g, opPut)
		case 2:
			ss.setRev(g, int64(i))
			ss.setPending(g, "")
		case 3:
			ss.setPending(g, opDel)
		case 4:
			ss.setRev(g, 0)
		}
		ss.LastSeq = int64(i)
		if err := ss.save(path); err != nil {
			t.Fatal(err)
		}
		if i%97 == 0 || i > maxSyncLines-3 {
			same(fmt.Sprint("save ", i))
		}
	}
	jp := syncJournalPath(path)
	old, err := os.ReadFile(jp)
	if err != nil || len(old) == 0 {
		t.Fatalf("journal: %d bytes, %v", len(old), err)
	}
	ss.Addr, ss.all = "b:2", true
	if err := ss.save(path); err != nil {
		t.Fatal(err)
	}
	same("address")
	ss.setPending("last", opPut)
	if err := ss.save(path); err != nil {
		t.Fatal(err)
	}
	// Lines of the file before this one, and half a line, change nothing.
	now, _ := os.ReadFile(jp)
	os.WriteFile(jp, []byte(string(old)+string(now)+strings.TrimSuffix(string(now), "\n")[:20]), 0o644)
	same("old lines and half a line")
	if err := ss.finish(path); err != nil {
		t.Fatal(err)
	}
	same("finished")
	if _, err := os.Stat(jp); !os.IsNotExist(err) {
		t.Errorf("the journal stays: %v", err)
	}
}

// TestSyncStateOfOlderVersion: a file without a journal still opens, and
// a journal left by a newer version does not count for it.
func TestSyncStateOfOlderVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.opl"+SyncExt)
	os.WriteFile(path, []byte(`{"addr":"a:1","name":"n","epoch":"e","client":"c","last_seq":7,"revs":{"x":7},"pending":{"y":"put"}}`), 0o644)
	os.WriteFile(syncJournalPath(path), []byte(`{"gen":"g","last_seq":99,"set":[{"guid":"x"}]}`+"\n"), 0o644)
	ss, err := loadSyncState(path)
	if err != nil {
		t.Fatal(err)
	}
	if ss.LastSeq != 7 || ss.Revs["x"] != 7 || ss.Pending["y"] != opPut || ss.Client != "c" {
		t.Errorf("read %+v", ss)
	}
}
