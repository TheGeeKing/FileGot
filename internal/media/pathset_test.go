package media

import (
	"os"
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

// Some network and virtual drives give every folder the same identity.
func TestDiscoverKeepsFilesOfFoldersThatOnlyLookTheSame(t *testing.T) {
	for name, identifyPath := range map[string]func(path string) (fileID, error){
		"no identity": func(string) (fileID, error) { return fileID{volume: 1}, nil },
		"one identity for everything": func(string) (fileID, error) {
			return fileID{volume: 1, index: 7}, nil
		},
		"one identity for every folder": func(path string) (fileID, error) {
			if info, err := os.Stat(path); err != nil || info.IsDir() {
				return fileID{volume: 1, index: 7}, err
			}
			return identify(path)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			want := []string{
				writeVideo(t, filepath.Join(root, "A", "movie.mkv")),
				writeVideo(t, filepath.Join(root, "B", "movie.mkv")),
			}
			folders := NewFolders()
			folders.identify = identifyPath
			got := discoverPaths(t, DiscoverOptions{Recursive: true, Folders: folders}, root, want[1])
			if !slices.Equal(got, want) {
				t.Errorf("Discover() = %q, want %q", got, want)
			}
		})
	}
}
