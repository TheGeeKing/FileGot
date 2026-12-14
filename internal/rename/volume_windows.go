package rename

import "syscall"

// volumeID identifies the filesystem holding directory. Junctions and mount
// points are followed, so a drive letter alone would not be enough.
func volumeID(directory string) (uint64, error) {
	path, err := syscall.UTF16PtrFromString(directory)
	if err != nil {
		return 0, err
	}
	handle, err := syscall.CreateFile(path, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	defer syscall.CloseHandle(handle)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(handle, &info); err != nil {
		return 0, err
	}
	return uint64(info.VolumeSerialNumber), nil
}
