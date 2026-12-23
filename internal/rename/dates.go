package rename

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

// ErrDatesNotRestored reports a revert that restored the names but not every
// timestamp.
var ErrDatesNotRestored = errors.New("names were restored, but not every file date")

// fileDates is what the journal keeps about one file's timestamps. It is written
// with the rename itself, so that no date changes without a record of the old one.
type fileDates struct {
	Set              time.Time `json:"set"`
	PreviousModified time.Time `json:"previous_modified"`
	// PreviousCreated is only recorded when the creation time is set too.
	PreviousCreated *time.Time `json:"previous_created,omitempty"`
}

func readDates(path string, operation Operation) (*fileDates, error) {
	if operation.Date.IsZero() {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read dates of %s: %w", path, err)
	}
	dates := &fileDates{Set: operation.Date, PreviousModified: info.ModTime()}
	if created, ok := creationTime(info); ok && operation.SetCreation {
		dates.PreviousCreated = &created
	}
	return dates, nil
}

// ApplyDates gives the files of the last completed rename the dates that rename
// was asked to set. It is separate from Apply so that it can run after anything
// else that rewrites the files. A file that fails keeps its name; the others are
// still dated. It reports how many files were dated.
func (manager *Manager) ApplyDates() (int, error) {
	stored, err := manager.load()
	if err != nil {
		return 0, fmt.Errorf("load rename history: %w", err)
	}
	if stored.Pending != nil && manager.applied == "" {
		return 0, ErrPendingRecovery
	}
	if len(stored.Batches) == 0 {
		return 0, errors.New("there is no completed rename to date")
	}
	batch := stored.Batches[len(stored.Batches)-1]
	// Another process may have added a batch since.
	if index := stored.batchIndex(manager.applied); index >= 0 {
		batch = stored.Batches[index]
	}
	dated := 0
	var failures []error
	for _, file := range batch.Files {
		if file.Dates == nil || file.RevertedAt != nil {
			continue
		}
		var created time.Time
		if file.Dates.PreviousCreated != nil {
			created = file.Dates.Set
		}
		if err := manager.setTimes(file.To, file.Dates.Set, created); err != nil {
			failures = append(failures, fmt.Errorf("set date of %s: %w", file.To, err))
			continue
		}
		dated++
	}
	return dated, errors.Join(failures...)
}

// LostDates returns those of paths whose date is no longer the one that their
// last rename gave them, or was meant to. A file without such a record is left
// out, since a revert could not restore its previous date.
func (manager *Manager) LostDates(paths []string) ([]string, error) {
	stored, err := manager.load()
	if err != nil {
		return nil, fmt.Errorf("load rename history: %w", err)
	}
	var lost []string
	for _, path := range paths {
		dates := stored.datesOf(path)
		if dates == nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("read dates of %s: %w", path, err)
		}
		// Some filesystems only keep every other second.
		if info.ModTime().Sub(dates.Set).Abs() >= 2*time.Second {
			lost = append(lost, path)
		}
	}
	return lost, nil
}

// RestoreLostDates sets the dates that LostDates misses, and returns the
// failures by path.
func (manager *Manager) RestoreLostDates(paths []string) (map[string]error, error) {
	lost, err := manager.LostDates(paths)
	if err != nil || len(lost) == 0 {
		return nil, err
	}
	stored, err := manager.load()
	if err != nil {
		return nil, fmt.Errorf("load rename history: %w", err)
	}
	failures := make(map[string]error)
	for _, path := range lost {
		dates := stored.datesOf(path)
		if dates == nil {
			continue
		}
		var created time.Time
		if dates.PreviousCreated != nil {
			created = dates.Set
		}
		if err := manager.setTimes(path, dates.Set, created); err != nil {
			failures[path] = fmt.Errorf("set date of %s: %w", path, err)
		}
	}
	return failures, nil
}

// datesOf returns the dates recorded for the file now at path, or nil.
func (stored history) datesOf(path string) *fileDates {
	key := pathKey(path)
	for _, batch := range slices.Backward(stored.Batches) {
		// A batch can take a name from one file and give it to another.
		for _, file := range batch.Files {
			if file.RevertedAt == nil && pathKey(file.To) == key {
				return file.Dates
			}
		}
		for _, file := range batch.Files {
			// The file left this name. One that was put back has the dates of
			// an earlier batch, if any.
			if file.RevertedAt == nil && pathKey(file.From) == key {
				return nil
			}
		}
	}
	return nil
}

// restoreDates puts back the timestamps of reverted files, which are
// now at their To names.
func (manager *Manager) restoreDates(operations []journalOperation) error {
	var failures []error
	for _, operation := range operations {
		if operation.Dates == nil {
			continue
		}
		var created time.Time
		if operation.Dates.PreviousCreated != nil {
			created = *operation.Dates.PreviousCreated
		}
		if err := manager.setTimes(operation.To, operation.Dates.PreviousModified, created); err != nil {
			// The journal is cleared after this, so the message has to keep both.
			previous := "modified on " + operation.Dates.PreviousModified.Format(time.RFC3339)
			if !created.IsZero() {
				previous += " and created on " + created.Format(time.RFC3339)
			}
			failures = append(failures, fmt.Errorf("%s was %s: %w", operation.To, previous, err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%w: %w", ErrDatesNotRestored, errors.Join(failures...))
	}
	return nil
}

// reapplyDates dates again the files whose old timestamps an interrupted revert had
// already restored, and which are back at their From names. A file changed since
// the rename keeps its timestamps.
func (manager *Manager) reapplyDates(operations []journalOperation) error {
	var failures []error
	for _, operation := range operations {
		if operation.Dates == nil {
			continue
		}
		info, err := os.Stat(operation.From)
		if err == nil && !info.ModTime().Equal(operation.Dates.PreviousModified) {
			continue
		}
		var created time.Time
		if operation.Dates.PreviousCreated != nil {
			created = operation.Dates.Set
		}
		if err == nil {
			err = manager.setTimes(operation.From, operation.Dates.Set, created)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("set date of %s: %w", operation.From, err))
		}
	}
	return errors.Join(failures...)
}

// setFileTimes sets the modification time and, when created is not zero, the
// creation time. The access time is left alone.
func setFileTimes(path string, modified, created time.Time) error {
	if !created.IsZero() {
		if err := setCreationTime(path, created); err != nil {
			return err
		}
	}
	return os.Chtimes(path, time.Time{}, modified)
}
