package server

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/logstore"
)

// backupTag marks the server's automatic backups by name: only those are
// ever deleted. Copies made by hand, by the logger or by earlier versions
// have no tag.
const backupTag = "auto"

// backupsKept is how many of the newest automatic backups are all kept;
// of the ones before, the last of each hour is.
const backupsKept = 24

// pruneBackups deletes old automatic backups of the log at logPath from
// dir.
func pruneBackups(dir, logPath string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var made []time.Time
	for _, e := range entries {
		if t, ok := backupTime(e.Name(), logPath); ok && e.Type().IsRegular() {
			made = append(made, t)
		}
	}
	var errs []error
	for _, t := range oldBackups(made) {
		backup := filepath.Join(dir, app.BackupName(logPath, backupTag, t))
		errs = append(errs, os.Remove(backup))
		if err := os.Remove(logstore.NotesPath(backup)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err) // its notes go with it
		}
	}
	return errors.Join(errs...)
}

// backupTime is when the automatic backup called name of the log at
// logPath was made; ok is false for any other file.
func backupTime(name, logPath string) (t time.Time, ok bool) {
	pattern := app.BackupName(logPath, backupTag, time.Time{})
	ext := len(filepath.Ext(logPath))
	from, to := len(pattern)-ext-len(app.BackupTime), len(pattern)-ext
	if len(name) != len(pattern) {
		return t, false
	}
	t, err := time.Parse(app.BackupTime, name[from:to])
	return t, err == nil && name == app.BackupName(logPath, backupTag, t)
}

// oldBackups are the ones of the backups made at these times to delete.
func oldBackups(made []time.Time) (old []time.Time) {
	made = slices.Clone(made)
	slices.SortFunc(made, func(a, b time.Time) int { return b.Compare(a) }) // newest first
	for i, t := range made {
		if i >= backupsKept && t.Truncate(time.Hour).Equal(made[i-1].Truncate(time.Hour)) {
			old = append(old, t)
		}
	}
	return old
}
