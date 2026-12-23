package settings

import (
	"errors"
	"syscall"
)

const errorSharingViolation = syscall.Errno(32)

// tryLock opens the file for this window alone. Windows closes it, and so
// releases the lock, even if FileGot stops unexpectedly.
func tryLock(path string) (release func(), locked bool, err error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, false, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, errorSharingViolation) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return func() { _ = syscall.CloseHandle(handle) }, true, nil
}
