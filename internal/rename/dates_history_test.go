package rename

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// datedLibrary organizes and dates the two files of libraryFixture.
func datedLibrary(t *testing.T) (base string, operations []Operation, manager *Manager, id string) {
	t.Helper()
	base, operations = libraryFixture(t)
	for index := range operations {
		if err := os.Chtimes(operations[index].From, originalDate, originalDate); err != nil {
			t.Fatal(err)
		}
		operations[index].Date = releaseDate
		operations[index].SetCreation = true
	}
	manager = NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if dated, err := manager.ApplyDates(); err != nil || dated != 2 {
		t.Fatalf("ApplyDates() = %d, %v", dated, err)
	}
	return base, operations, manager, batchesOf(t, manager)[0].ID
}

func TestRevertingOneFileRestoresOnlyItsDates(t *testing.T) {
	base, operations, manager, id := datedLibrary(t)
	if err := manager.Revert(id, []int{0}); err != nil {
		t.Fatal(err)
	}
	assertModified(t, operations[0].From, originalDate)
	assertModified(t, operations[1].To, releaseDate)

	if err := NewManager(manager.journalPath).Revert(id, []int{1}); err != nil {
		t.Fatal(err)
	}
	assertModified(t, operations[1].From, originalDate)
	assertTree(t, base, downloaded)
}

func TestRevertingBatchesRestoresDatesInTurn(t *testing.T) {
	_, operations, manager, first := datedLibrary(t)
	laterDate := releaseDate.AddDate(1, 0, 0)
	renamed := filepath.Join(filepath.Dir(operations[0].To), "renamed.mkv")
	if err := manager.Apply([]Operation{{From: operations[0].To, To: renamed, Date: laterDate}}); err != nil {
		t.Fatal(err)
	}
	// Only the last batch is dated.
	if dated, err := manager.ApplyDates(); err != nil || dated != 1 {
		t.Fatalf("ApplyDates() = %d, %v", dated, err)
	}
	assertModified(t, renamed, laterDate)

	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	assertModified(t, operations[0].To, releaseDate)
	if err := manager.Revert(first, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	assertModified(t, operations[0].From, originalDate)
}

func TestRevertWithoutDatesStillRemovesFolders(t *testing.T) {
	base, _, manager, id := datedLibrary(t)
	manager.setTimes = func(string, time.Time, time.Time) error { return errors.New("forced failure") }
	if err := manager.Revert(id, []int{0, 1}); !errors.Is(err, ErrDatesNotRestored) {
		t.Fatalf("Revert() = %v", err)
	}
	assertTree(t, base, downloaded)
	assertStates(t, manager, id, "reverted", "reverted")
}

// A revert that cannot be saved is rolled back, after it restored the dates.
func TestUnsavedRevertDatesFilesAgain(t *testing.T) {
	base, operations, manager, id := datedLibrary(t)
	blocker := manager.journalPath + ".tmp"
	blocked := false
	manager.setTimes = func(path string, modified, created time.Time) error {
		if !blocked {
			blocked = true
			// A folder in place of its temporary file makes saving fail.
			if err := os.Mkdir(blocker, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return setFileTimes(path, modified, created)
	}
	if err := manager.Revert(id, []int{0, 1}); err == nil || errors.Is(err, ErrDatesNotRestored) {
		t.Fatalf("Revert() = %v", err)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	restarted := NewManager(manager.journalPath)
	if restarted.HasPendingRecovery() {
		if err := restarted.Recover(); err != nil {
			t.Fatal(err)
		}
	}
	assertTree(t, base, organized)
	for _, operation := range operations {
		assertModified(t, operation.To, releaseDate)
	}
	assertStates(t, restarted, id, "eligible", "eligible")
}

func TestLostDatesFollowTheFileThatHasTheName(t *testing.T) {
	root := t.TempDir()
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	date := time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)
	a, b, c := filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv"), filepath.Join(root, "c.mkv")
	lost := func(want ...string) {
		t.Helper()
		got, err := manager.LostDates([]string{b})
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("LostDates() = %v, %v; want %v", got, err, want)
		}
	}
	writeFile(t, b, "never renamed")
	lost()
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a, "a")
	if err := manager.Apply([]Operation{{From: a, To: b, Date: date}}); err != nil {
		t.Fatal(err)
	}
	lost(b)
	if failures, err := manager.RestoreLostDates([]string{b}); err != nil || len(failures) != 0 {
		t.Fatalf("RestoreLostDates() = %v, %v", failures, err)
	}
	lost()
	if err := manager.Apply([]Operation{{From: b, To: c}}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, b, "another file")
	lost()
}

func TestLostDatesAreKnownAgainAfterAnUndo(t *testing.T) {
	root := t.TempDir()
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	date := time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)
	a, b, c := filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv"), filepath.Join(root, "c.mkv")
	writeFile(t, a, "a")
	for _, operation := range []Operation{{From: a, To: b, Date: date}, {From: b, To: c}} {
		if err := manager.Apply([]Operation{operation}); err != nil {
			t.Fatal(err)
		}
	}
	batches, err := manager.History()
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Revert(batches[0].ID, []int{0}); err != nil {
		t.Fatal(err)
	}
	if lost, err := manager.LostDates([]string{b}); err != nil || !slices.Equal(lost, []string{b}) {
		t.Fatalf("LostDates() = %v, %v; want the date from the first batch", lost, err)
	}
}
