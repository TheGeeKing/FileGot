package media

import (
	"path/filepath"
	"runtime"
	"strings"
)

// fileID identifies a file or folder whichever path leads to it.
type fileID struct {
	volume uint64
	index  uint64
}

// Folders remembers the identity of each folder from when it was last scanned,
// so that comparing files already listed needs no access to their drive, which
// may be offline by then.
type Folders struct {
	ids      map[string]fileID
	identify func(path string) (fileID, error)
}

func NewFolders() *Folders {
	return &Folders{ids: make(map[string]fileID), identify: identify}
}

// scan reads the identity of folder again. One without an identity is only known
// by its path.
func (folders *Folders) scan(folder string) {
	id, err := folders.identify(folder)
	if err != nil || id.index == 0 {
		delete(folders.ids, foldCase(folder))
		return
	}
	folders.ids[foldCase(folder)] = id
}

// PathSet holds file paths, and knows a file again when a link to its folder
// gives it another path. Renaming the same file under two paths would fail.
//
// It compares folders and names rather than the files themselves: hard links are
// separate names, and each of them can be renamed.
type PathSet struct {
	folders *Folders
	paths   map[string]struct{}
	entries map[pathEntry][]string
}

type pathEntry struct {
	folder fileID
	name   string
}

func (folders *Folders) NewPathSet() *PathSet {
	return &PathSet{
		folders: folders, paths: make(map[string]struct{}), entries: make(map[pathEntry][]string),
	}
}

// Add reports whether path was not in the set yet.
func (set *PathSet) Add(path string) bool {
	path = filepath.Clean(path)
	key := foldCase(path)
	if _, exists := set.paths[key]; exists {
		return false
	}
	folder, known := set.folders.ids[foldCase(filepath.Dir(path))]
	if known {
		entry := pathEntry{folder: folder, name: foldCase(filepath.Base(path))}
		if len(set.entries[entry]) > 0 {
			return false
		}
		set.entries[entry] = append(set.entries[entry], path)
	}
	set.paths[key] = struct{}{}
	return true
}

func foldCase(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
