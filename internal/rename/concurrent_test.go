package rename

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Each manager stands for a FileGot process: locks are taken per open file, so
// two managers exclude each other as two processes do.
func TestConcurrentManagersKeepEveryBatch(t *testing.T) {
	root, journalPath := t.TempDir(), filepath.Join(t.TempDir(), "history.json")
	const managers, renames = 4, 5
	var running sync.WaitGroup
	failures := make(chan error, managers*renames)
	for process := range managers {
		running.Go(func() {
			manager := NewManager(journalPath)
			manager.lockWait = time.Minute
			for number := range renames {
				from := filepath.Join(root, fmt.Sprintf("%d-%d.mkv", process, number))
				if err := os.WriteFile(from, nil, 0o600); err != nil {
					failures <- err
					continue
				}
				// Reading must not disturb a rename in the other process either.
				if _, err := manager.History(); err != nil {
					failures <- err
				}
				if err := manager.Apply([]Operation{{From: from, To: from + ".new"}}); err != nil {
					failures <- err
				}
			}
		})
	}
	running.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if batches := batchesOf(t, NewManager(journalPath)); len(batches) != managers*renames {
		t.Fatalf("history has %d batches, want %d", len(batches), managers*renames)
	}
}

func TestRunningRenameIsNotAnInterruptedOne(t *testing.T) {
	root, journalPath := t.TempDir(), filepath.Join(t.TempDir(), "history.json")
	writeFile(t, filepath.Join(root, "old.mkv"), "movie")
	writeFile(t, filepath.Join(root, "other.mkv"), "other")
	running, other := NewManager(journalPath), NewManager(journalPath)
	other.lockWait = 0
	otherOperations := []Operation{{From: filepath.Join(root, "other.mkv"), To: filepath.Join(root, "x.mkv")}}
	checked := false
	running.rename = func(from, to string) error {
		if !checked {
			checked = true
			if other.HasPendingRecovery() {
				t.Error("recovery is offered for a rename that is still running")
			}
			if _, _, err := other.Interrupted(); !errors.Is(err, ErrBusy) {
				t.Errorf("Interrupted() = %v, want ErrBusy", err)
			}
			for name, err := range map[string]error{
				"Recover": other.Recover(),
				"Apply":   other.Apply(otherOperations),
				"Check":   other.Check(otherOperations),
				"Revert":  other.Revert("any", []int{0}),
			} {
				if !errors.Is(err, ErrBusy) {
					t.Errorf("%s() = %v, want ErrBusy", name, err)
				}
			}
		}
		return os.Rename(from, to)
	}
	if err := running.Apply([]Operation{
		{From: filepath.Join(root, "old.mkv"), To: filepath.Join(root, "new.mkv")},
	}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"new.mkv": "movie", "other.mkv": "other"})
}

// Another process may complete a rename between Apply and ApplyDates.
func TestApplyDatesKeepsToItsOwnBatch(t *testing.T) {
	root, journalPath := t.TempDir(), filepath.Join(t.TempDir(), "history.json")
	date := time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)
	manager, other := NewManager(journalPath), NewManager(journalPath)
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	writeFile(t, from, "movie")
	if err := manager.Apply([]Operation{{From: from, To: to, Date: date}}); err != nil {
		t.Fatal(err)
	}
	applyFiles(t, other, root, "other.mkv")

	if dated, err := manager.ApplyDates(); err != nil || dated != 1 {
		t.Fatalf("ApplyDates() = %d, %v", dated, err)
	}
	if info, err := os.Stat(to); err != nil || !info.ModTime().Equal(date) {
		t.Fatalf("the renamed file was not dated: %v", err)
	}
}

func TestReadingCreatesNothing(t *testing.T) {
	config := filepath.Join(t.TempDir(), "FileGot")
	manager := NewManager(filepath.Join(config, "history.json"))
	manager.HasPendingRecovery()
	_, _, _ = manager.Interrupted()
	_, _ = manager.History()
	_ = manager.Check(nil)
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("reading created %s", config)
	}
}

func TestReadersDoNotHideAnInterruptedRename(t *testing.T) {
	root, journalPath := t.TempDir(), filepath.Join(t.TempDir(), "history.json")
	crashed := NewManager(journalPath)
	writeFile(t, filepath.Join(root, "a.mkv"), "a")
	if err := crashed.save(history{Pending: &transaction{Mode: modeApply, Ops: []journalOperation{
		{From: filepath.Join(root, "a.mkv"), Temp: filepath.Join(root, "a.tmp"), To: filepath.Join(root, "b.mkv")},
	}}}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, crashed.lockPath(), "")
	var hidden atomic.Int32
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for range 100 {
				if !NewManager(journalPath).HasPendingRecovery() {
					hidden.Add(1)
				}
			}
		})
	}
	readers.Wait()
	if count := hidden.Load(); count > 0 {
		t.Fatalf("%d of 400 readers missed the interrupted rename", count)
	}
}

func TestExclusiveKeepsOthersOutBetweenChanges(t *testing.T) {
	root, journalPath := t.TempDir(), filepath.Join(t.TempDir(), "history.json")
	manager, other := NewManager(journalPath), NewManager(journalPath)
	other.lockWait = 0
	from, to := filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv")
	writeFile(t, from, "a")
	err := manager.Exclusive(func(held *Manager) error {
		if err := held.Apply([]Operation{{From: from, To: to, Date: time.Now()}}); err != nil {
			return err
		}
		if err := other.Revert(batchesOf(t, other)[0].ID, []int{0}); !errors.Is(err, ErrBusy) {
			t.Errorf("Revert() = %v, want ErrBusy", err)
		}
		_, err := held.ApplyDates()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Revert(batchesOf(t, other)[0].ID, []int{0}); err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
}
