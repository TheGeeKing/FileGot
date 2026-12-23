package rename

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// ErrPendingRecovery reports that an interrupted rename has to be recovered
// before anything else is renamed.
var ErrPendingRecovery = errors.New("an interrupted rename must be recovered first")

type Operation struct {
	From string
	To   string
	// Root is the library folder to move the file into. Without it To has to
	// stay in the directory of From.
	Root string
	// Date is the timestamp ApplyDates gives the file; zero leaves it alone.
	Date time.Time
	// SetCreation extends Date to the creation time, where that can be set.
	SetCreation bool
	// Provider and ProviderID record the match in the history: an ID means
	// nothing without its provider.
	Provider   string
	ProviderID int
	// restore lets Revert move a file back to another directory.
	restore bool
}

type journalOperation struct {
	From string `json:"from"`
	Temp string `json:"temp"`
	To   string `json:"to"`
	// Placed means that the file is at To when it is not at Temp, rather than at
	// From. Names alone cannot tell: one file's To may be another one's From.
	Placed bool `json:"placed,omitempty"`
	// Dates is nil for a file whose timestamps are not changed.
	Dates      *fileDates `json:"dates,omitempty"`
	Provider   string     `json:"provider,omitempty"`
	ProviderID int        `json:"provider_id,omitempty"`
}

// transaction is the batch of moves in progress. It is dropped once the moves
// are either recorded in the history or rolled back.
type transaction struct {
	Mode      string             `json:"mode"`
	CreatedAt time.Time          `json:"created_at"`
	Ops       []journalOperation `json:"operations"`
	// BatchID is the batch being recorded or reverted.
	BatchID string `json:"batch_id"`
	// Reverting lists the positions of the files being reverted in that batch.
	Reverting []int `json:"reverting,omitempty"`
	// CreatedDirs are the directories these moves create, outermost first.
	CreatedDirs []string `json:"created_dirs,omitempty"`
}

const (
	modeApply  = "apply"
	modeRevert = "revert"
)

type Manager struct {
	journalPath string
	rename      func(string, string) error
	volume      func(string) (uint64, error)
	setTimes    func(path string, modified, created time.Time) error
	// lockWait is how long to wait for another process to finish.
	lockWait time.Duration
	// held means that the lock is taken already, by Exclusive.
	held bool
	// ctx cancels operations; nil never does. See WithContext.
	ctx context.Context
	// applied is the batch that Apply completed last, for ApplyDates.
	applied string
}

func NewManager(journalPath string) *Manager {
	return &Manager{
		journalPath: journalPath, rename: os.Rename, volume: volumeID, setTimes: setFileTimes,
		lockWait: 2 * time.Second,
	}
}

func (manager *Manager) HasPendingRecovery() bool {
	stored, err := manager.loadIdle()
	return err == nil && stored.Pending != nil
}

// Check reports why Apply would refuse operations, without changing anything.
func (manager *Manager) Check(operations []Operation) error {
	stored, err := manager.loadIdle()
	if errors.Is(err, ErrBusy) {
		return err
	}
	if err == nil && stored.Pending != nil {
		return ErrPendingRecovery
	}
	_, _, err = manager.prepare(operations)
	return err
}

// Apply renames every operation or none of them, and records the batch in the
// history.
func (manager *Manager) Apply(operations []Operation) error {
	release, err := manager.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := manager.load()
	if err != nil {
		// Writing now would replace a history that cannot be read.
		return fmt.Errorf("load rename history: %w", err)
	}
	if stored.Pending != nil {
		return ErrPendingRecovery
	}
	ops, directories, err := manager.prepare(operations)
	if err != nil {
		return err
	}
	if len(ops) == 0 {
		return errors.New("no filename changes to apply")
	}
	id, err := randomID()
	if err != nil {
		return err
	}
	stored.Pending = &transaction{
		Mode: modeApply, CreatedAt: time.Now().UTC(), Ops: ops, BatchID: id, CreatedDirs: directories,
	}
	if err := manager.run(stored); err != nil {
		return err
	}
	manager.applied = id
	return nil
}

// run carries out the pending transaction of stored. It returns
// ErrDatesNotRestored if a revert is complete except for some timestamps.
func (manager *Manager) run(stored history) error {
	if err := manager.save(stored); err != nil {
		return fmt.Errorf("write rename journal: %w", err)
	}
	if err := manager.execute(stored); err != nil {
		return err
	}
	var datesErr error
	if stored.Pending.Mode == modeRevert {
		datesErr = manager.restoreDates(stored.Pending.Ops)
	}
	if err := manager.save(stored.committed(time.Now().UTC())); err != nil {
		return errors.Join(
			fmt.Errorf("history could not be saved, so the rename is rolled back: %w", err),
			manager.abort(stored),
		)
	}
	return datesErr
}

// Recover puts the files of an interrupted operation back where they were
// before it started.
func (manager *Manager) Recover() error {
	release, err := manager.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := manager.load()
	if err != nil {
		return fmt.Errorf("load pending rename: %w", err)
	}
	if stored.Pending == nil {
		return errors.New("there is no interrupted rename to recover")
	}
	return manager.abort(stored)
}

// abort rolls the pending transaction back and then drops it, which leaves the
// history as it was.
func (manager *Manager) abort(stored history) error {
	if err := manager.rollback(stored); err != nil {
		return err
	}
	removeEmptyDirectories(stored.Pending.CreatedDirs)
	// Before the transaction is dropped, so that a crash here is recovered too.
	var datesErr error
	if stored.Pending.Mode == modeRevert {
		datesErr = manager.reapplyDates(stored.Pending.Ops)
	}
	stored.Pending = nil
	if err := manager.save(stored); err != nil {
		return errors.Join(fmt.Errorf("clear rename journal: %w", err), datesErr)
	}
	return datesErr
}

// prepare validates operations and returns the moves they need, with the
// directories to create for them.
func (manager *Manager) prepare(operations []Operation) ([]journalOperation, []string, error) {
	directories, err := manager.preflight(operations)
	if err != nil {
		return nil, nil, err
	}
	var ops []journalOperation
	for _, operation := range operations {
		from, _ := filepath.Abs(operation.From)
		to, _ := filepath.Abs(operation.To)
		// Compared exactly: changing only the case is a rename on Windows too.
		if from == to {
			continue
		}
		temp, err := temporaryPath(filepath.Dir(from))
		if err != nil {
			return nil, nil, err
		}
		dates, err := readDates(from, operation)
		if err != nil {
			return nil, nil, err
		}
		ops = append(ops, journalOperation{
			From: from, Temp: temp, To: to, Dates: dates,
			Provider: operation.Provider, ProviderID: operation.ProviderID,
		})
	}
	return ops, directories, nil
}

// preflight validates the whole batch and returns the directories it needs
// created, outermost first.
func (manager *Manager) preflight(operations []Operation) ([]string, error) {
	sources := make(map[string]string, len(operations))
	destinations := make(map[string]string, len(operations))
	var directories []string
	planned := make(map[string]bool)

	for _, operation := range operations {
		from, err := filepath.Abs(operation.From)
		if err != nil {
			return nil, err
		}
		to, err := filepath.Abs(operation.To)
		if err != nil {
			return nil, err
		}
		moves := !samePath(filepath.Dir(from), filepath.Dir(to))
		if moves && operation.Root == "" && !operation.restore {
			return nil, fmt.Errorf("destination must stay in the source directory: %s", to)
		}
		info, err := os.Stat(from)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", from, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("source is a directory: %s", from)
		}
		// An unchanged path is skipped, so it needs no checks of its folder.
		if from != to && (moves || operation.Root != "") {
			missing, err := manager.checkMove(from, to, operation)
			if err != nil {
				return nil, err
			}
			for _, directory := range missing {
				if key := pathKey(directory); !planned[key] {
					planned[key] = true
					directories = append(directories, directory)
				}
			}
		}

		sourceKey := pathKey(from)
		if previous, exists := sources[sourceKey]; exists {
			return nil, fmt.Errorf("duplicate source paths: %s and %s", previous, from)
		}
		sources[sourceKey] = from

		destinationKey := pathKey(to)
		if previous, exists := destinations[destinationKey]; exists {
			return nil, fmt.Errorf("duplicate destination paths: %s and %s", previous, to)
		}
		destinations[destinationKey] = to
	}

	for key, destination := range destinations {
		if _, source := sources[key]; source {
			continue
		}
		// A link whose target is missing would be overwritten too.
		if _, err := os.Lstat(destination); err == nil {
			return nil, fmt.Errorf("destination already exists: %s", destination)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("check destination %s: %w", destination, err)
		}
	}
	return directories, nil
}

func (manager *Manager) execute(stored history) error {
	// The journal already lists them, so recovery removes what was created.
	created, err := createDirectories(stored.Pending.CreatedDirs)
	stored.Pending.CreatedDirs = created
	if err != nil {
		return errors.Join(err, manager.abort(stored))
	}
	for _, operation := range stored.Pending.Ops {
		if err := manager.cancelled(); err != nil {
			return errors.Join(err, manager.abort(stored))
		}
		if err := manager.rename(operation.From, operation.Temp); err != nil {
			return errors.Join(fmt.Errorf("stage %s: %w", operation.From, err), manager.abort(stored))
		}
	}
	if err := manager.recordPlaced(stored, func(journalOperation) bool { return true }); err != nil {
		// The saved journal still says otherwise, and rollback relies on it.
		for index := range stored.Pending.Ops {
			stored.Pending.Ops[index].Placed = false
		}
		return errors.Join(fmt.Errorf("write rename journal: %w", err), manager.abort(stored))
	}
	for _, operation := range stored.Pending.Ops {
		if err := manager.cancelled(); err != nil {
			return errors.Join(err, manager.abort(stored))
		}
		// Every source is staged, so whatever is there now appeared meanwhile.
		if exists(operation.To) {
			return errors.Join(fmt.Errorf("destination already exists: %s", operation.To), manager.abort(stored))
		}
		if err := manager.rename(operation.Temp, operation.To); err != nil {
			return errors.Join(fmt.Errorf("rename %s: %w", operation.From, err), manager.abort(stored))
		}
	}
	return nil
}

// recordPlaced sets Placed on every pending operation and saves the journal.
func (manager *Manager) recordPlaced(stored history, placed func(journalOperation) bool) error {
	ops := stored.Pending.Ops
	for index := range ops {
		ops[index].Placed = placed(ops[index])
	}
	return manager.save(stored)
}

// rollback moves every file back to its temporary name before restoring any
// original name, so that a name shared by two operations is free again. What it
// cannot move stays where it is, and a later rollback continues from there.
func (manager *Manager) rollback(stored history) error {
	ops := stored.Pending.Ops
	var rollbackErrors []error
	move := func(from, to string) {
		if err := manager.rename(from, to); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s -> %s: %w", from, to, err))
		}
	}
	placed := slices.ContainsFunc(ops, func(operation journalOperation) bool { return operation.Placed })
	for _, operation := range ops {
		if operation.Placed && !exists(operation.Temp) && exists(operation.To) {
			// A source folder emptied by a move may have been removed since.
			if err := os.MkdirAll(filepath.Dir(operation.Temp), 0o755); err != nil {
				rollbackErrors = append(rollbackErrors, err)
			}
			move(operation.To, operation.Temp)
		}
	}
	journalErr := manager.recordPlaced(stored, func(operation journalOperation) bool {
		return operation.Placed && !exists(operation.Temp) && (exists(operation.To) || unreachable(operation))
	})
	// If the saved journal still says that the files are placed, a later recovery
	// would take a restored file for the one placed under the same name. Staged
	// files are safe to leave for it.
	if journalErr != nil && placed && sharesNames(ops) {
		return fmt.Errorf("rollback incomplete: %w", errors.Join(append(rollbackErrors, journalErr)...))
	}
	for _, operation := range ops {
		if !exists(operation.Temp) {
			if unreachable(operation) {
				rollbackErrors = append(rollbackErrors, fmt.Errorf(
					"%s is not available; reconnect its drive and recover again, or give up on it and the history by deleting %s",
					filepath.Dir(operation.From), manager.journalPath))
			}
			continue
		}
		if exists(operation.From) {
			rollbackErrors = append(rollbackErrors,
				fmt.Errorf("%s -> %s: that name is taken", operation.Temp, operation.From))
			continue
		}
		move(operation.Temp, operation.From)
	}
	if len(rollbackErrors) > 0 {
		return fmt.Errorf("rollback incomplete: %w", errors.Join(append(rollbackErrors, journalErr)...))
	}
	return nil
}

// sharesNames reports whether an operation gives a file the name that another
// one takes away.
func sharesNames(ops []journalOperation) bool {
	sources := make(map[string]int, len(ops))
	for index, operation := range ops {
		sources[pathKey(operation.From)] = index
	}
	for index, operation := range ops {
		if source, shared := sources[pathKey(operation.To)]; shared && source != index {
			return true
		}
	}
	return false
}

// unreachable reports whether a file that is nowhere to be found may still exist,
// because its folders are gone too, as when a drive is disconnected. A missing
// file in a folder that is there was deleted.
func unreachable(operation journalOperation) bool {
	return !exists(operation.From) && !exists(operation.To) &&
		!exists(filepath.Dir(operation.From)) && !exists(filepath.Dir(operation.To))
}

// inferPlaced fills in Placed for a journal that did not record it. Every file
// is staged before the first one is placed, and both go in order.
func inferPlaced(operations []journalOperation) {
	if len(operations) == 0 || exists(operations[0].Temp) {
		return
	}
	placed := false
	for _, operation := range operations {
		placed = placed || exists(operation.Temp) || !exists(operation.From)
	}
	for index := range operations {
		operations[index].Placed = placed
	}
}

func temporaryPath(directory string) (string, error) {
	id, err := randomID()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "filegot-"+id+".tmp"), nil
}

func randomID() (string, error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(random[:]), nil
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// SamePath compares paths as the filesystem usually does: without regard to case
// on Windows.
func SamePath(left, right string) bool {
	return samePath(left, right)
}

func samePath(left, right string) bool {
	return pathKey(left) == pathKey(right)
}

// exists does not follow links: one whose target is missing still has the name.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
