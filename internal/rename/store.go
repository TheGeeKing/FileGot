package rename

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	// historyVersion files hold every completed batch and the pending one, so
	// that a single write both records a batch and ends its transaction.
	historyVersion = 3
	// journalVersion and untrackedVersion files are the journal of the last batch
	// that released versions up to 0.5.1 wrote. Untracked ones do not record
	// Placed.
	journalVersion   = 2
	untrackedVersion = 1
)

// history is the content of the journal file.
type history struct {
	Version int          `json:"version"`
	Pending *transaction `json:"pending,omitempty"`
	// Batches are in the order they completed.
	Batches []Batch `json:"batches"`
}

// committed returns the history once the pending transaction has succeeded. It
// leaves stored untouched, which is still needed if the result cannot be saved.
func (stored history) committed(now time.Time) history {
	pending := stored.Pending
	stored.Pending = nil
	stored.Batches = slices.Clone(stored.Batches)
	if pending.Mode == modeRevert {
		index := stored.batchIndex(pending.BatchID)
		if index < 0 {
			return stored
		}
		files := slices.Clone(stored.Batches[index].Files)
		for _, file := range pending.Reverting {
			files[file].RevertedAt = &now
		}
		stored.Batches[index].Files = files
		return stored
	}
	batch := Batch{ID: pending.BatchID, CompletedAt: now, CreatedDirs: pending.CreatedDirs}
	for _, operation := range pending.Ops {
		batch.Files = append(batch.Files, File{
			From: operation.From, To: operation.To, Dates: operation.Dates,
			Provider: operation.Provider, ProviderID: operation.ProviderID,
		})
	}
	stored.Batches = append(stored.Batches, batch)
	return stored
}

func (stored history) batchIndex(id string) int {
	return slices.IndexFunc(stored.Batches, func(batch Batch) bool { return batch.ID == id })
}

// load reads the journal file. A missing file is an empty history.
func (manager *Manager) load() (history, error) {
	stored := history{Version: historyVersion}
	var data []byte
	err := retryTransient(func() (err error) {
		data, err = os.ReadFile(manager.journalPath)
		return err
	})
	if errors.Is(err, os.ErrNotExist) {
		return stored, nil
	}
	if err != nil {
		return stored, err
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return stored, fmt.Errorf("decode %s: %w", manager.journalPath, err)
	}
	switch header.Version {
	case historyVersion:
		err = json.Unmarshal(data, &stored)
	case journalVersion, untrackedVersion:
		var record journal
		if err = json.Unmarshal(data, &record); err == nil {
			stored = record.history()
		}
	default:
		return stored, fmt.Errorf("%s has unsupported version %d", manager.journalPath, header.Version)
	}
	if err != nil {
		return stored, fmt.Errorf("decode %s: %w", manager.journalPath, err)
	}
	return stored, nil
}

func (manager *Manager) save(stored history) error {
	stored.Version = historyVersion
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(manager.journalPath), 0o700); err != nil {
		return err
	}
	temp := manager.journalPath + ".tmp"
	if err := writeSynced(temp, data); err != nil {
		return err
	}
	return retryTransient(func() error { return os.Rename(temp, manager.journalPath) })
}

// writeSynced writes data to disk before returning, so that replacing the
// journal cannot leave an empty file where the history was.
func writeSynced(path string, data []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

// journal is the format of versions 1 and 2.
type journal struct {
	Version   int                `json:"version"`
	State     string             `json:"state"`
	Mode      string             `json:"mode"`
	CreatedAt time.Time          `json:"created_at"`
	Ops       []journalOperation `json:"operations"`
}

// legacyBatchID names the only batch an old journal can hold. It has to be the
// same on every load until the history is saved.
const legacyBatchID = "legacy"

// history converts an old journal: a completed rename becomes the first batch,
// and an interrupted rename or undo stays pending.
func (record journal) history() history {
	stored := history{Version: historyVersion}
	undo := record.Mode == "undo"
	if record.Version == untrackedVersion && record.State == "pending" {
		inferPlaced(record.Ops)
	}
	batch := Batch{ID: legacyBatchID, CompletedAt: record.CreatedAt}
	for _, operation := range record.Ops {
		file := File{From: operation.From, To: operation.To}
		if undo {
			file.From, file.To = operation.To, operation.From
		}
		batch.Files = append(batch.Files, file)
	}
	if record.State != "pending" {
		if record.State == "applied" && !undo && len(batch.Files) > 0 {
			stored.Batches = []Batch{batch}
		}
		return stored
	}
	stored.Pending = &transaction{
		Mode: modeApply, CreatedAt: record.CreatedAt, Ops: record.Ops, BatchID: legacyBatchID,
	}
	if undo {
		stored.Batches = []Batch{batch}
		stored.Pending.Mode = modeRevert
		for index := range batch.Files {
			stored.Pending.Reverting = append(stored.Pending.Reverting, index)
		}
	}
	return stored
}
