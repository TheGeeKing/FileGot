//go:build windows

package media

import "syscall"

// identify follows links, like os.Stat.
func identify(path string) (fileID, error) {
	pointer, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return fileID{}, err
	}
	handle, err := syscall.CreateFile(pointer, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fileID{}, err
	}
	defer syscall.CloseHandle(handle)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(handle, &info); err != nil {
		return fileID{}, err
	}
	return fileID{
		volume: uint64(info.VolumeSerialNumber),
		index:  uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}, nil
}
