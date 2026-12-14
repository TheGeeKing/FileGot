//go:build !windows

package rename

import (
	"io/fs"
	"time"
)

// Only Windows lets the creation time be changed.
func creationTime(fs.FileInfo) (time.Time, bool) { return time.Time{}, false }

func setCreationTime(string, time.Time) error { return nil }
