package rename

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	journalVersion = 2
	// untrackedVersion journals do not record Placed.
	untrackedVersion = 1
)

// ErrPendingRecovery reports that an interrupted rename has to be recovered
// before anything else is renamed.
var ErrPendingRecovery = errors.New("an interrupted rename must be recovered first")

type Operation struct {
	From string
	To   string
}

type journalOperation struct {
	From string `json:"from"`
	Temp string `json:"temp"`
	To   string `json:"to"`
	// Placed means that the file is at To when it is not at Temp, rather than at
	// From. Names alone cannot tell: one file's To may be another one's From.
	Placed bool `json:"placed,omitempty"`
}

type journal struct {
	Version   int                `json:"version"`
	State     string             `json:"state"`
	Mode      string             `json:"mode"`
	CreatedAt time.Time          `json:"created_at"`
	Ops       []journalOperation `json:"operations"`
}

type Manager struct {
	journalPath string
	rename      func(string, string) error
}

func NewManager(journalPath string) *Manager {
	return &Manager{journalPath: journalPath, rename: os.Rename}
}

func (manager *Manager) HasUndo() bool {
	record, err := manager.readJournal()
	return err == nil && record.State == "applied" && record.Mode == "apply"
}

func (manager *Manager) HasPendingRecovery() bool {
	record, err := manager.readJournal()
	return err == nil && record.State == "pending"
}

func (manager *Manager) Apply(operations []Operation) error {
	if manager.HasPendingRecovery() {
		return ErrPendingRecovery
	}
	record, err := manager.prepare(operations, "apply")
	if err != nil {
		return err
	}
	if len(record.Ops) == 0 {
		return errors.New("no filename changes to apply")
	}
	if err := manager.writeJournal(record); err != nil {
		return fmt.Errorf("write rename journal: %w", err)
	}
	if err := manager.execute(record); err != nil {
		return err
	}
	record.State = "applied"
	if err := manager.writeJournal(record); err != nil {
		return errors.Join(fmt.Errorf("durable undo could not be finalized; rename was reverted: %w", err), manager.revert(record))
	}
	return nil
}

func (manager *Manager) Undo() error {
	applied, err := manager.readJournal()
	if err != nil {
		return fmt.Errorf("load rename history: %w", err)
	}
	if applied.State != "applied" || applied.Mode != "apply" {
		return errors.New("there is no completed rename to undo")
	}

	operations := make([]Operation, 0, len(applied.Ops))
	for _, operation := range applied.Ops {
		operations = append(operations, Operation{From: operation.To, To: operation.From})
	}
	record, err := manager.prepare(operations, "undo")
	if err != nil {
		return err
	}
	if err := manager.writeJournal(record); err != nil {
		return fmt.Errorf("write undo journal: %w", err)
	}
	if err := manager.execute(record); err != nil {
		return err
	}
	if err := os.Remove(manager.journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("undo succeeded but history could not be cleared: %w", err)
	}
	return nil
}

func (manager *Manager) Recover() error {
	record, err := manager.readJournal()
	if err != nil {
		return fmt.Errorf("load pending rename: %w", err)
	}
	if record.State != "pending" {
		return errors.New("there is no interrupted rename to recover")
	}
	return manager.revert(record)
}

// revert rolls record back and then settles the journal: a reverted undo can be
// undone again, and a reverted rename leaves nothing behind.
func (manager *Manager) revert(record journal) error {
	if err := manager.rollback(record); err != nil {
		return err
	}

	if record.Mode == "undo" {
		for index := range record.Ops {
			record.Ops[index].From, record.Ops[index].To = record.Ops[index].To, record.Ops[index].From
			record.Ops[index].Temp = ""
			record.Ops[index].Placed = false
		}
		record.State = "applied"
		record.Mode = "apply"
		return manager.writeJournal(record)
	}
	if err := os.Remove(manager.journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear rename journal: %w", err)
	}
	return nil
}

func (manager *Manager) prepare(operations []Operation, mode string) (journal, error) {
	record := journal{
		Version: journalVersion, State: "pending", Mode: mode, CreatedAt: time.Now().UTC(),
	}
	if err := preflight(operations); err != nil {
		return record, err
	}
	for _, operation := range operations {
		from, _ := filepath.Abs(operation.From)
		to, _ := filepath.Abs(operation.To)
		// Compared exactly: changing only the case is a rename on Windows too.
		if from == to {
			continue
		}
		temp, err := temporaryPath(filepath.Dir(from))
		if err != nil {
			return record, err
		}
		record.Ops = append(record.Ops, journalOperation{From: from, Temp: temp, To: to})
	}
	return record, nil
}

func preflight(operations []Operation) error {
	sources := make(map[string]string, len(operations))
	destinations := make(map[string]string, len(operations))

	for _, operation := range operations {
		from, err := filepath.Abs(operation.From)
		if err != nil {
			return err
		}
		to, err := filepath.Abs(operation.To)
		if err != nil {
			return err
		}
		if !samePath(filepath.Dir(from), filepath.Dir(to)) {
			return fmt.Errorf("destination must stay in the source directory: %s", to)
		}
		info, err := os.Stat(from)
		if err != nil {
			return fmt.Errorf("source %s: %w", from, err)
		}
		if info.IsDir() {
			return fmt.Errorf("source is a directory: %s", from)
		}

		sourceKey := pathKey(from)
		if previous, exists := sources[sourceKey]; exists {
			return fmt.Errorf("duplicate source paths: %s and %s", previous, from)
		}
		sources[sourceKey] = from

		destinationKey := pathKey(to)
		if previous, exists := destinations[destinationKey]; exists {
			return fmt.Errorf("duplicate destination paths: %s and %s", previous, to)
		}
		destinations[destinationKey] = to
	}

	for key, destination := range destinations {
		if _, source := sources[key]; source {
			continue
		}
		if _, err := os.Stat(destination); err == nil {
			return fmt.Errorf("destination already exists: %s", destination)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check destination %s: %w", destination, err)
		}
	}
	return nil
}

func (manager *Manager) execute(record journal) error {
	for _, operation := range record.Ops {
		if err := manager.rename(operation.From, operation.Temp); err != nil {
			return errors.Join(fmt.Errorf("stage %s: %w", operation.From, err), manager.revert(record))
		}
	}
	if err := manager.recordPlaced(record, func(journalOperation) bool { return true }); err != nil {
		return errors.Join(fmt.Errorf("write rename journal: %w", err), manager.revert(record))
	}
	for _, operation := range record.Ops {
		if err := manager.rename(operation.Temp, operation.To); err != nil {
			return errors.Join(fmt.Errorf("rename %s: %w", operation.From, err), manager.revert(record))
		}
	}
	return nil
}

// recordPlaced sets Placed on every operation and saves the journal.
func (manager *Manager) recordPlaced(record journal, placed func(journalOperation) bool) error {
	for index := range record.Ops {
		record.Ops[index].Placed = placed(record.Ops[index])
	}
	return manager.writeJournal(record)
}

// rollback moves every file back to its temporary name before restoring any
// original name, so that a name shared by two operations is free again. What it
// cannot move stays where it is, and a later rollback continues from there.
func (manager *Manager) rollback(record journal) error {
	var rollbackErrors []error
	move := func(from, to string) {
		if err := manager.rename(from, to); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s -> %s: %w", from, to, err))
		}
	}
	for _, operation := range record.Ops {
		if operation.Placed && !exists(operation.Temp) && exists(operation.To) {
			move(operation.To, operation.Temp)
		}
	}
	// The files can be restored even if this is not saved, so that only matters
	// when some are left for later.
	journalErr := manager.recordPlaced(record, func(operation journalOperation) bool {
		return operation.Placed && !exists(operation.Temp) && exists(operation.To)
	})
	for _, operation := range record.Ops {
		if !exists(operation.Temp) {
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

func (manager *Manager) readJournal() (journal, error) {
	var record journal
	data, err := os.ReadFile(manager.journalPath)
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return record, fmt.Errorf("decode rename journal: %w", err)
	}
	switch record.Version {
	case journalVersion:
	case untrackedVersion:
		record.Version = journalVersion
		if record.State == "pending" {
			inferPlaced(record.Ops)
		}
	default:
		return record, fmt.Errorf("unsupported rename journal version %d", record.Version)
	}
	return record, nil
}

func (manager *Manager) writeJournal(record journal) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(manager.journalPath), 0o700); err != nil {
		return err
	}
	temp := manager.journalPath + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, manager.journalPath)
}

func temporaryPath(directory string) (string, error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return filepath.Join(directory, "filegot-"+hex.EncodeToString(random[:])+".tmp"), nil
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func samePath(left, right string) bool {
	return pathKey(left) == pathKey(right)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
