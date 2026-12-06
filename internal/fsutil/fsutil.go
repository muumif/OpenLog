// Package fsutil writes files so that they never exist half written: the
// data goes to a temporary file in the same folder, which then replaces
// the target.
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
	cerr := tmp.Close()
	err = errors.Join(werr, cerr, os.Chmod(tmp.Name(), perm))
	if err == nil && !modTime.IsZero() {
		err = os.Chtimes(tmp.Name(), modTime, modTime)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
