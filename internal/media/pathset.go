package media

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// PathSet holds file paths, and knows a file again when a link to its folder
// gives it another path. Renaming the same file under two paths would fail.
//
// It compares folders and names rather than the files themselves: hard links are
// separate names, and each of them can be renamed.
type PathSet struct {
	entries map[pathEntry]struct{}
	// folders numbers the folder at each path; paths of the same one share it.
	folders map[string]int
	known   []os.FileInfo
}

type pathEntry struct {
	folder int
	name   string
}

func NewPathSet() *PathSet {
	return &PathSet{entries: make(map[pathEntry]struct{}), folders: make(map[string]int)}
}

// Add reports whether path was not in the set yet.
func (set *PathSet) Add(path string) bool {
	entry := pathEntry{folder: set.folder(filepath.Dir(path)), name: foldCase(filepath.Base(path))}
	if _, exists := set.entries[entry]; exists {
		return false
	}
	set.entries[entry] = struct{}{}
	return true
}

func (set *PathSet) folder(path string) int {
	key := foldCase(path)
	if number, exists := set.folders[key]; exists {
		return number
	}
	number := len(set.known)
	// A folder that cannot be read is only known by its path.
	info, err := os.Stat(path)
	if err == nil {
		same := slices.IndexFunc(set.known, func(other os.FileInfo) bool {
			return other != nil && os.SameFile(info, other)
		})
		if same >= 0 {
			number = same
		}
	}
	if number == len(set.known) {
		set.known = append(set.known, info)
	}
	set.folders[key] = number
	return number
}

func foldCase(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
