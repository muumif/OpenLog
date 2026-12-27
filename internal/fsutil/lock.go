package fsutil

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrLocked is returned by Lock when another program holds the lock.
var ErrLocked = errors.New("in use by another program")

// Lock takes the lock file path, which the system frees when the program
// ends, also after a crash. unlock frees it and removes the file.
func Lock(path string) (unlock func(), err error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
		if err := lockFile(f); err != nil {
			f.Close()
			return nil, err
		}
		// The program that had it may have removed the file meanwhile:
		// then this is the lock of a file nobody else will find.
		a, err1 := f.Stat()
		b, err2 := os.Stat(filepath.Clean(path))
		if err1 == nil && err2 == nil && os.SameFile(a, b) {
			return func() { unlockFile(f, path) }, nil
		}
		f.Close()
		if err2 != nil && !errors.Is(err2, os.ErrNotExist) {
			return nil, err2
		}
	}
}
