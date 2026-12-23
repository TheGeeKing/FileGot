//go:build !windows

package rename

import (
	"errors"
	"os"
	"syscall"
)

// openLocked opens the lock file and takes an exclusive lock that lasts until it
// is closed.
func openLocked(path string) (*os.File, error) {
	return openWithLock(path, os.O_RDWR|os.O_CREATE, syscall.LOCK_EX)
}

// openShared is openLocked for a reader. It does not create the file.
func openShared(path string) (*os.File, error) {
	return openWithLock(path, os.O_RDONLY, syscall.LOCK_SH)
}

func openWithLock(path string, flags, lock int) (*os.File, error) {
	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = flock(int(file.Fd()), lock|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	// Some network filesystems have no locks. Renaming still works there, without
	// protection from another process.
	if err == nil || errors.Is(err, syscall.ENOLCK) || errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOSYS) {
		return file, nil
	}
	_ = file.Close()
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrBusy
	}
	return nil, &os.PathError{Op: "lock", Path: path, Err: err}
}

// flock is replaced by tests.
var flock = syscall.Flock

func transient(error) bool { return false }
