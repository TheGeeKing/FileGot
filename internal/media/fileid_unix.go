//go:build !windows

package media

import (
	"fmt"
	"os"
	"syscall"
)

// identify follows links, like os.Stat.
func identify(path string) (fileID, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileID{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, fmt.Errorf("cannot identify %s", path)
	}
	return fileID{volume: uint64(stat.Dev), index: uint64(stat.Ino)}, nil //nolint:unconvert // Dev is narrower on some systems.
}
