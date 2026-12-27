//go:build !windows

package fsutil

import (
	"errors"
	"os"
	"syscall"
)

func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrLocked
	}
	return err
}

// unlockFile removes the file while it is still locked, so that no other
// program's lock is removed.
func unlockFile(f *os.File, path string) {
	os.Remove(path)
	f.Close()
}
