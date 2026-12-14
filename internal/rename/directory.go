package rename

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// checkMove validates the destination of an operation that leaves its source
// directory, and returns the directories that have to be created for it,
// outermost first.
func (manager *Manager) checkMove(from, to string, operation Operation) ([]string, error) {
	if operation.Root != "" {
		if err := checkRoot(operation.Root, to); err != nil {
			return nil, err
		}
	}
	// A relative link would break, and Undo could not read it afterwards.
	if info, err := os.Lstat(from); err != nil {
		return nil, fmt.Errorf("source %s: %w", from, err)
	} else if info.Mode()&os.ModeSymlink != 0 && !samePath(filepath.Dir(from), filepath.Dir(to)) {
		return nil, fmt.Errorf("symbolic links cannot be moved to another folder: %s", from)
	}
	var missing []string
	existing := filepath.Dir(to)
	for {
		info, err := os.Stat(existing)
		if err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("a file is in the way of the destination folder: %s", existing)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("check destination folder %s: %w", existing, err)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return nil, fmt.Errorf("destination drive is not available: %s", existing)
		}
		missing = append(missing, existing)
		existing = parent
	}
	source, err := manager.volume(filepath.Dir(from))
	if err != nil {
		return nil, fmt.Errorf("check filesystem of %s: %w", filepath.Dir(from), err)
	}
	destination, err := manager.volume(existing)
	if err != nil {
		return nil, fmt.Errorf("check filesystem of %s: %w", existing, err)
	}
	if source != destination {
		return nil, fmt.Errorf("moving to another drive or filesystem is not supported: %s -> %s", from, to)
	}
	slices.Reverse(missing)
	return missing, nil
}

func checkRoot(root, to string) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("library folder must be an absolute path: %s", root)
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("library folder %s: %w", root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("library folder is not a folder: %s", root)
	}
	relative, err := filepath.Rel(root, to)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("destination is outside the library folder %s: %s", root, to)
	}
	return nil
}

// createDirectories creates what a journal lists, outermost first. It returns
// those it created: one that appeared since the preflight is not ours to remove.
func createDirectories(directories []string) ([]string, error) {
	var created []string
	for _, directory := range directories {
		err := os.Mkdir(directory, 0o755)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return created, fmt.Errorf("create folder %s: %w", directory, err)
		}
		created = append(created, directory)
	}
	return created, nil
}

// removeEmptyDirectories removes, innermost first, the listed directories that
// are empty. It is best effort: what holds anything, or cannot be removed, stays.
func removeEmptyDirectories(directories []string) {
	for _, directory := range slices.Backward(directories) {
		removeEmptyDirectory(directory)
	}
}

// removeEmptyDirectory reports whether directory is gone. Removing one that is
// not empty fails.
func removeEmptyDirectory(directory string) bool {
	info, err := os.Lstat(directory)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	return info.IsDir() && os.Remove(directory) == nil
}

// removeLeftDirectories removes the directories that a completed revert has
// emptied, if FileGot created them. Any batch may have: one that created a
// folder can be reverted while files of another are still in it. The history
// then forgets them, since a folder made there later is not FileGot's.
//
// It is best effort, as the files are back already. After a failure the folders
// are only left empty.
func (manager *Manager) removeLeftDirectories(reverted []Operation) {
	stored, err := manager.load()
	if err != nil {
		return
	}
	left := make(map[string]bool)
	for _, operation := range reverted {
		for directory := filepath.Dir(operation.From); !left[pathKey(directory)]; directory = filepath.Dir(directory) {
			left[pathKey(directory)] = true
		}
	}
	var candidates []string
	for _, batch := range stored.Batches {
		for _, directory := range batch.CreatedDirs {
			if left[pathKey(directory)] {
				candidates = append(candidates, directory)
			}
		}
	}
	// A folder has a shorter path than those inside it.
	slices.SortFunc(candidates, func(a, b string) int { return len(b) - len(a) })
	gone := make(map[string]bool)
	for _, directory := range candidates {
		if removeEmptyDirectory(directory) {
			gone[pathKey(directory)] = true
		}
	}
	if len(gone) == 0 {
		return
	}
	for index := range stored.Batches {
		batch := &stored.Batches[index]
		batch.CreatedDirs = slices.DeleteFunc(batch.CreatedDirs, func(directory string) bool {
			return gone[pathKey(directory)]
		})
	}
	_ = manager.save(stored)
}
