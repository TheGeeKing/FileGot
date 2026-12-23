package media

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestListedFoldersAreNotReadAgain(t *testing.T) {
	root := t.TempDir()
	listed := writeVideo(t, filepath.Join(root, "nas", "Heat.1995.mkv"))
	added := writeVideo(t, filepath.Join(root, "local", "Alien.1979.mkv"))
	folders := NewFolders()
	var read []string
	folders.identify = func(path string) (fileID, error) {
		read = append(read, path)
		return identify(path)
	}
	options := DiscoverOptions{Folders: folders}
	discoverPaths(t, options, filepath.Dir(listed))
	read = nil

	discoverPaths(t, options, filepath.Dir(added))
	set := folders.NewPathSet()
	if !set.Add(listed) || !set.Add(added) || set.Add(listed) {
		t.Error("want each file added once")
	}
	if want := []string{filepath.Dir(added)}; !slices.Equal(read, want) {
		t.Errorf("read the identity of %q, want only %q", read, want)
	}
}
