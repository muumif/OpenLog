package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/logstore"
)

// TestPruneBackups: of 48 hours of backups every 10 minutes the newest 24
// stay and one per hour before, a deleted backup's notes file with it; no
// other file is touched.
func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "CQWW-2026.opl")
	touch := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	others := []string{
		"CQWW-2026.opl",
		"CQWW-2026.opl" + JournalExt,
		"CQWW-2026.opl" + logstore.NotesExt,
		"CQWW-2026_20261127_000500.opl",              // by hand, or an earlier version
		"CQWW-2026_auto_20261127_000500.dxn",         // not an .opl
		"CQWW-2026_auto_20261127_000500.opl.bak",     // longer
		"CQWW-2026_auto_20261399_000500.opl",         // no such date
		"CQWW-2026-2_auto_20261127_000500.opl",       // another log
		"XQWW-2026_auto_20261127_000500.opl",         // another log
		"CQWW-2026_auto_20261127_000500_keep-me.opl", // renamed
	}
	for _, n := range others {
		touch(n)
	}
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	const n = 48 * 6
	for i := range n {
		touch(app.BackupName(log, backupTag, start.Add(time.Duration(i)*10*time.Minute)))
	}
	deleted, kept := app.BackupName(log, backupTag, start), app.BackupName(log, backupTag, start.Add(50*time.Minute))
	touch(deleted + logstore.NotesExt)
	touch(kept + logstore.NotesExt)
	if err := pruneBackups(dir, log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, deleted+logstore.NotesExt)); err == nil {
		t.Error("a deleted backup's notes file stayed")
	}
	if _, err := os.Stat(filepath.Join(dir, kept+logstore.NotesExt)); err != nil {
		t.Error("a kept backup's notes file was deleted")
	}
	for _, n := range others {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s was deleted", n)
		}
	}
	entries, _ := os.ReadDir(dir)
	if got, want := len(entries)-len(others)-1, 24+44; got != want { // the last 4 hours, and 44 before; less the kept notes file
		t.Errorf("%d backups kept, want %d", got, want)
	}
	for _, at := range []time.Duration{50 * time.Minute, 43*time.Hour + 50*time.Minute, 44 * time.Hour, 47*time.Hour + 50*time.Minute} {
		if _, err := os.Stat(filepath.Join(dir, app.BackupName(log, backupTag, start.Add(at)))); err != nil {
			t.Errorf("the backup at %v was deleted", at)
		}
	}
	// Pruning again deletes nothing more.
	if err := pruneBackups(dir, log); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadDir(dir); len(again) != len(entries) {
		t.Errorf("%d files, then %d", len(entries), len(again))
	}
}
