// Package fsutil writes files so that they never exist half written: the
// data goes to a temporary file in the same folder, which then replaces
// the target. It is on the disk before it does, so a power cut leaves
// the old file or the new one, never an empty one.
package fsutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// WriteFile writes data to path with permissions perm.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return write(path, bytes.NewReader(data), perm, time.Time{})
}

// WriteFileAt is WriteFile with the file's modification time set to
// modTime (e.g. when cached data was fetched).
func WriteFileAt(path string, data []byte, perm os.FileMode, modTime time.Time) error {
	return write(path, bytes.NewReader(data), perm, modTime)
}

// CopyFile copies src to dst with permissions perm.
func CopyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return write(dst, in, perm, time.Time{})
}

func write(path string, r io.Reader, perm os.FileMode, modTime time.Time) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, werr := io.Copy(tmp, r)
	serr := tmp.Sync()
	cerr := tmp.Close()
	err = errors.Join(werr, serr, cerr, os.Chmod(tmp.Name(), perm))
	if err == nil && !modTime.IsZero() {
		err = os.Chtimes(tmp.Name(), modTime, modTime)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err == nil {
		syncDir(filepath.Dir(path))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// syncDir puts a rename in the folder dir on the disk, where the system
// can (Windows cannot open folders for it).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
