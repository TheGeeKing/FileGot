package rename

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrBusy reports that another FileGot, such as the command line or the window,
// is changing files at the moment.
var ErrBusy = errors.New("another FileGot is changing files; try again once it has finished")

const lockRetryDelay = 20 * time.Millisecond

// Exclusive runs change while no other process can change files. Everything that
// belongs together has to go through held, which works like manager: a rename and
// what is then written into the renamed files, for example.
func (manager *Manager) Exclusive(change func(held *Manager) error) error {
	release, err := manager.lock()
	if err != nil {
		return err
	}
	defer release()
	held := *manager
	held.held = true
	return change(&held)
}

// lock keeps other processes from changing the history, and from taking the
// transaction in progress for an interrupted one, until release is called. The
// system drops it if this process dies. The lock file itself stays: removing it
// would let two processes lock different files.
func (manager *Manager) lock() (release func(), err error) {
	if manager.held {
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(manager.journalPath), 0o700); err != nil {
		return nil, fmt.Errorf("lock rename history: %w", err)
	}
	deadline := time.Now().Add(manager.lockWait)
	for {
		file, err := openLocked(manager.lockPath())
		if err == nil {
			return func() { _ = file.Close() }, nil
		}
		if !errors.Is(err, ErrBusy) {
			return nil, fmt.Errorf("lock rename history: %w", err)
		}
		if err := manager.cancelled(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, ErrBusy
		}
		time.Sleep(lockRetryDelay)
	}
}

func (manager *Manager) lockPath() string {
	return manager.journalPath + ".lock"
}

// loadIdle reads the history like load, but returns ErrBusy while another
// process works on the pending transaction, so that one it returns was
// interrupted. It creates nothing.
func (manager *Manager) loadIdle() (history, error) {
	stored, err := manager.load()
	if err != nil || stored.Pending == nil || manager.held {
		return stored, err
	}
	// Readers share the lock, so that they do not take each other for a change.
	file, err := openShared(manager.lockPath())
	if errors.Is(err, os.ErrNotExist) {
		// Versions without a lock wrote the journal.
		return stored, nil
	}
	if err != nil {
		return stored, err
	}
	defer file.Close()
	// It may have completed since it was read.
	return manager.load()
}

// retryTransient repeats an access to the journal that failed because another
// process had it open, which only happens on Windows.
func retryTransient(access func() error) error {
	err := access()
	for attempt := 0; attempt < 50 && transient(err); attempt++ {
		time.Sleep(lockRetryDelay)
		err = access()
	}
	return err
}
