//go:build windows

package rename

import (
	"io/fs"
	"strings"
	"syscall"
	"time"
)

func creationTime(info fs.FileInfo) (time.Time, bool) {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	// Zero means that the filesystem does not keep a creation time.
	if !ok || data.CreationTime == (syscall.Filetime{}) {
		return time.Time{}, false
	}
	return time.Unix(0, data.CreationTime.Nanoseconds()), true
}

func setCreationTime(path string, created time.Time) error {
	pointer, err := syscall.UTF16PtrFromString(extendedPath(path))
	if err != nil {
		return err
	}
	handle, err := syscall.CreateFile(pointer, syscall.FILE_WRITE_ATTRIBUTES,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	filetime := syscall.NsecToFiletime(created.UnixNano())
	return syscall.SetFileTime(handle, &filetime, nil, nil)
}

// extendedPath lets a raw system call reach an absolute path longer than
// MAX_PATH, which the os package does on its own.
func extendedPath(path string) string {
	switch {
	case len(path) < 248 || strings.HasPrefix(path, `\\?\`):
		return path
	case strings.HasPrefix(path, `\\`):
		return `\\?\UNC\` + path[2:]
	default:
		return `\\?\` + path
	}
}
