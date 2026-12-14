//go:build !windows

package rename

import (
	"fmt"
	"os"
	"syscall"
)

// volumeID identifies the filesystem holding directory.
func volumeID(directory string) (uint64, error) {
	info, err := os.Stat(directory)
	if err != nil {
		return 0, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("cannot identify the filesystem of %s", directory)
	}
	return uint64(stat.Dev), nil //nolint:unconvert // Dev is narrower on some systems.
}
