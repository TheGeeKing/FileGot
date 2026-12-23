package media

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// failReading makes the walk report the given folders as unreadable the way
// filepath.WalkDir does: once as an entry, then again with the read error.
func failReading(t *testing.T, folders ...string) {
	t.Helper()
	original := walkDir
	t.Cleanup(func() { walkDir = original })
	walkDir = func(root string, visit fs.WalkDirFunc) error {
		return original(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !slices.Contains(folders, filepath.Clean(path)) {
				return visit(path, entry, err)
			}
			if err := visit(path, entry, nil); err != nil {
				return err
			}
			if err := visit(path, entry, &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}); err != nil {
				return err
			}
			return fs.SkipDir
		})
	}
}

func discoverTree(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDiscoverSkipsUnreadableSubfolders(t *testing.T) {
	root := discoverTree(t, "a/First.2024.mkv", "b/Hidden.2024.mkv", "c/d/Hidden.2023.mkv", "e/Last.2024.mkv")
	unreadable := []string{filepath.Join(root, "b"), filepath.Join(root, "c", "d")}
	failReading(t, unreadable...)

	var skipped []string
	// Adding the folder twice must not report its subfolders twice.
	files, err := Discover([]string{root, root}, DiscoverOptions{
		Recursive: true,
		OnSkip: func(folder string, err error) {
			if !errors.Is(err, fs.ErrPermission) {
				t.Errorf("skip error for %s = %v, want the read error", folder, err)
			}
			skipped = append(skipped, folder)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, file := range files {
		found = append(found, filepath.Base(file.Path))
	}
	if want := []string{"First.2024.mkv", "Last.2024.mkv"}; !slices.Equal(found, want) {
		t.Errorf("found %q, want %q", found, want)
	}
	if !slices.Equal(skipped, unreadable) {
		t.Errorf("skipped %q, want %q", skipped, unreadable)
	}
}

func TestDiscoverReportsASkippedSubfolderOnceForEverySpelling(t *testing.T) {
	root := discoverTree(t, "Movie.2024.mkv", "b/Hidden.2024.mkv")
	t.Chdir(root)
	spellings := []string{root, "."}
	unreadable := []string{filepath.Join(root, "b"), "b"}
	if runtime.GOOS == "windows" {
		spellings = append(spellings, strings.ToUpper(root))
		unreadable = append(unreadable, filepath.Join(strings.ToUpper(root), "b"))
	}
	failReading(t, unreadable...)

	var skipped []string
	files, err := Discover(spellings, DiscoverOptions{
		Recursive: true,
		OnSkip:    func(folder string, _ error) { skipped = append(skipped, folder) },
	})
	if err != nil || len(files) != 1 {
		t.Errorf("found %d files, err = %v, want 1 file", len(files), err)
	}
	if want := unreadable[:1]; !slices.Equal(skipped, want) {
		t.Errorf("skipped %q, want %q", skipped, want)
	}
}

func TestDiscoverKeepsReadableItemsWhenAnotherFails(t *testing.T) {
	root := discoverTree(t, "a/First.2024.mkv", "b/Hidden.2024.mkv", "Last.2024.mkv")
	missing, unreadable := filepath.Join(root, "missing.mkv"), filepath.Join(root, "b")
	failReading(t, unreadable)

	files, err := Discover(
		[]string{missing, filepath.Join(root, "a"), unreadable, filepath.Join(root, "Last.2024.mkv")},
		DiscoverOptions{Recursive: true},
	)
	if len(files) != 2 {
		t.Errorf("found %d files, want 2", len(files))
	}
	if !errors.Is(err, fs.ErrNotExist) || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("err = %v, want both failures", err)
	}
}

func TestDiscoverReportsAnUnreadableAddedFolder(t *testing.T) {
	root := discoverTree(t, "Movie.2024.mkv")
	options := DiscoverOptions{Recursive: true, OnSkip: func(folder string, _ error) {
		t.Errorf("%s was reported as skipped", folder)
	}}

	if _, err := Discover([]string{filepath.Join(root, "missing")}, options); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing folder: err = %v, want not exist", err)
	}
	failReading(t, root)
	if _, err := Discover([]string{root}, options); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("unreadable folder: err = %v, want permission", err)
	}
}
