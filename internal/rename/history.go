package rename

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Batch is one completed rename, kept so that its files can be reverted.
type Batch struct {
	ID          string    `json:"id"`
	CompletedAt time.Time `json:"completed_at"`
	Files       []File    `json:"files"`
	// CreatedDirs are the directories that the batch created and that no revert
	// has removed, outermost first.
	CreatedDirs []string `json:"created_dirs,omitempty"`
}

// File is one rename of a batch.
type File struct {
	// From is the original path and To the one the batch gave the file.
	From string `json:"from"`
	To   string `json:"to"`
	// Provider and ProviderID identify the match that named the file. Older
	// batches lack them.
	Provider   string `json:"provider,omitempty"`
	ProviderID int    `json:"provider_id,omitempty"`
	// RevertedAt is when the file was put back at From.
	RevertedAt *time.Time `json:"reverted_at,omitempty"`
	// Dates is nil for a file whose timestamps the batch did not change.
	Dates *fileDates `json:"dates,omitempty"`
	// Problem says why the file cannot be reverted now. Only Inspect fills it in.
	Problem string `json:"-"`
}

// Eligible reports whether an inspected file can be reverted.
func (file File) Eligible() bool {
	return file.RevertedAt == nil && file.Problem == ""
}

// History returns the completed batches, newest first. It does not look at the
// files; see Inspect.
func (manager *Manager) History() ([]Batch, error) {
	stored, err := manager.load()
	if err != nil {
		return nil, fmt.Errorf("load rename history: %w", err)
	}
	slices.Reverse(stored.Batches)
	return stored.Batches, nil
}

// Inspect returns a batch with each file's current eligibility. A file is
// eligible if reverting every eligible file together is safe; some, such as
// swapped names, cannot be reverted on their own.
func (manager *Manager) Inspect(id string) (Batch, error) {
	stored, err := manager.load()
	if err != nil {
		return Batch{}, fmt.Errorf("load rename history: %w", err)
	}
	index := stored.batchIndex(id)
	if index < 0 {
		return Batch{}, errors.New("that batch is not in the rename history")
	}
	batch := stored.Batches[index]
	all := make([]int, len(batch.Files))
	for file := range all {
		all[file] = file
	}
	for file, problem := range manager.problems(stored, index, all) {
		batch.Files[file].Problem = problem
	}
	return batch, nil
}

// Revert puts the files at the given positions of a batch back under their
// original names. If any of them cannot safely be reverted, none is. With
// ErrDatesNotRestored the files are back, but not every timestamp is.
func (manager *Manager) Revert(id string, files []int) error {
	release, err := manager.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := manager.load()
	if err != nil {
		return fmt.Errorf("load rename history: %w", err)
	}
	if stored.Pending != nil {
		return ErrPendingRecovery
	}
	index := stored.batchIndex(id)
	if index < 0 {
		return errors.New("that batch is not in the rename history")
	}
	batch := stored.Batches[index]
	files = slices.Compact(slices.Sorted(slices.Values(files)))
	if len(files) == 0 {
		return errors.New("no files to revert")
	}
	if files[0] < 0 || files[len(files)-1] >= len(batch.Files) {
		return errors.New("that file is not in the batch")
	}

	problems := manager.problems(stored, index, files)
	var refused []error
	operations := make([]Operation, 0, len(files))
	for _, file := range files {
		record := batch.Files[file]
		if problem := problems[file]; problem != "" {
			refused = append(refused, fmt.Errorf("%s: %s", filepath.Base(record.To), problem))
		}
		operations = append(operations, Operation{From: record.To, To: record.From, restore: true})
	}
	if len(refused) > 0 {
		return fmt.Errorf("nothing was reverted:\n%w", errors.Join(refused...))
	}
	ops, directories, err := manager.prepare(operations)
	if err != nil {
		return err
	}
	// The journal keeps the dates, so that recovery can set them again.
	for position := range ops {
		for _, file := range files {
			if ops[position].From == batch.Files[file].To {
				ops[position].Dates = batch.Files[file].Dates
			}
		}
	}
	stored.Pending = &transaction{
		Mode: modeRevert, CreatedAt: time.Now().UTC(), Ops: ops, BatchID: id, Reverting: files,
		CreatedDirs: directories,
	}
	err = manager.run(stored)
	if err == nil || errors.Is(err, ErrDatesNotRestored) {
		manager.removeLeftDirectories(operations)
	}
	return err
}

// problems says why files of the batch at index cannot be reverted together.
// Files that can are left out.
func (manager *Manager) problems(stored history, index int, files []int) map[int]string {
	batch := stored.Batches[index]
	problems := make(map[int]string)
	// Whatever is now at a path that a later batch used is that batch's concern:
	// reverting this one first could move a different file.
	later := make(map[string]bool)
	for _, newer := range stored.Batches[index+1:] {
		for _, file := range newer.Files {
			if file.RevertedAt == nil {
				later[pathKey(file.From)] = true
				later[pathKey(file.To)] = true
			}
		}
	}
	// A file that this batch or an earlier one put back since is not the one
	// renamed to that path either.
	putBack := make(map[string]bool)
	for _, older := range stored.Batches[:index+1] {
		for _, file := range older.Files {
			if file.RevertedAt != nil && !file.RevertedAt.Before(batch.CompletedAt) {
				putBack[pathKey(file.From)] = true
			}
		}
	}
	for _, position := range files {
		file := batch.Files[position]
		switch info, err := os.Stat(file.To); {
		case file.RevertedAt != nil:
			problems[position] = "already reverted"
		case later[pathKey(file.To)]:
			problems[position] = "a later batch renamed this path; revert that batch first"
		case errors.Is(err, fs.ErrNotExist):
			problems[position] = "the renamed file is missing"
			// As when its drive is disconnected, or a link to it was removed.
			folder := filepath.Dir(file.To)
			if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
				problems[position] = fmt.Sprintf("the folder %s is not available", folder)
			}
		case putBack[pathKey(file.To)]:
			problems[position] = "the renamed file was replaced by one that was reverted"
		case err != nil:
			problems[position] = err.Error()
		case info.IsDir():
			problems[position] = "the renamed path is now a folder"
		case !samePath(filepath.Dir(file.From), filepath.Dir(file.To)):
			if _, err := manager.checkMove(file.To, file.From, Operation{}); err != nil {
				problems[position] = err.Error()
			}
		}
	}
	// An original name may be taken by a file that is leaving it too. Refusing
	// that file can in turn block another, hence the repetition.
	for changed := true; changed; {
		changed = false
		leaving := make(map[string]bool)
		for _, position := range files {
			if problems[position] == "" {
				leaving[pathKey(batch.Files[position].To)] = true
			}
		}
		for _, position := range files {
			file := batch.Files[position]
			if problems[position] != "" || leaving[pathKey(file.From)] {
				continue
			}
			if _, err := os.Lstat(file.From); err == nil {
				problems[position] = "the original name is taken: " + filepath.Base(file.From)
				changed = true
			} else if !errors.Is(err, fs.ErrNotExist) {
				problems[position] = err.Error()
				changed = true
			}
		}
	}
	return problems
}
