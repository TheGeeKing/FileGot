package rename

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	originalDate = time.Date(2020, 6, 15, 8, 30, 0, 0, time.UTC)
	releaseDate  = time.Date(1999, 3, 31, 12, 0, 0, 0, time.UTC)
)

// datedFixture writes a file whose timestamps are originalDate.
func datedFixture(t *testing.T, path string) {
	t.Helper()
	writeFile(t, path, filepath.Base(path))
	if err := os.Chtimes(path, originalDate, originalDate); err != nil {
		t.Fatal(err)
	}
}

func modified(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func created(t *testing.T, path string) (time.Time, bool) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return creationTime(info)
}

func assertModified(t *testing.T, path string, want time.Time) {
	t.Helper()
	if got := modified(t, path); !got.Equal(want) {
		t.Fatalf("%s modified %v, want %v", filepath.Base(path), got, want)
	}
}

func TestApplyDatesAndUndo(t *testing.T) {
	for _, setCreation := range []bool{false, true} {
		root := t.TempDir()
		from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
		kept, keptTo := filepath.Join(root, "kept.mkv"), filepath.Join(root, "kept-new.mkv")
		datedFixture(t, from)
		datedFixture(t, kept)
		createdBefore, hasCreation := created(t, from)
		journalPath := filepath.Join(t.TempDir(), "history.json")
		manager := NewManager(journalPath)

		if err := manager.Apply([]Operation{
			{From: from, To: to, Date: releaseDate, SetCreation: setCreation},
			{From: kept, To: keptTo},
		}); err != nil {
			t.Fatal(err)
		}
		assertModified(t, to, originalDate)
		dated, err := manager.ApplyDates()
		if err != nil || dated != 1 {
			t.Fatalf("ApplyDates() = %d, %v", dated, err)
		}
		assertModified(t, to, releaseDate)
		assertModified(t, keptTo, originalDate)
		if hasCreation {
			want := createdBefore
			if setCreation {
				want = releaseDate
			}
			if got, _ := created(t, to); !got.Equal(want) {
				t.Fatalf("created %v, want %v", got, want)
			}
		}

		// The record outlives the program.
		if err := undoLast(NewManager(journalPath)); err != nil {
			t.Fatal(err)
		}
		assertModified(t, from, originalDate)
		assertModified(t, kept, originalDate)
		if hasCreation {
			if got, _ := created(t, from); !got.Equal(createdBefore) {
				t.Fatalf("created after undo %v, want %v", got, createdBefore)
			}
		}
	}
}

// Metadata writing changes the modification time between Apply and ApplyDates.
func TestUndoRestoresDatesFromBeforeTheRename(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	datedFixture(t, from)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply([]Operation{{From: from, To: to, Date: releaseDate}}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, to, "rewritten")
	if _, err := manager.ApplyDates(); err != nil {
		t.Fatal(err)
	}
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	assertModified(t, from, originalDate)
}

func TestDatesAreRecordedBeforeTheyChange(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	datedFixture(t, from)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply([]Operation{{From: from, To: filepath.Join(root, "new.mkv"), Date: releaseDate}}); err != nil {
		t.Fatal(err)
	}
	manager.setTimes = func(string, time.Time, time.Time) error {
		batches, err := manager.History()
		if err != nil || batches[0].Files[0].Dates == nil ||
			!batches[0].Files[0].Dates.PreviousModified.Equal(originalDate) {
			t.Fatalf("history when setting the date = %#v, %v", batches, err)
		}
		return nil
	}
	if _, err := manager.ApplyDates(); err != nil {
		t.Fatal(err)
	}
}

func TestDateFailureKeepsTheRenameAndDatesTheRest(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "first.mkv"), filepath.Join(root, "second.mkv")
	firstTo, secondTo := filepath.Join(root, "first-new.mkv"), filepath.Join(root, "second-new.mkv")
	datedFixture(t, first)
	datedFixture(t, second)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply([]Operation{
		{From: first, To: firstTo, Date: releaseDate},
		{From: second, To: secondTo, Date: releaseDate},
	}); err != nil {
		t.Fatal(err)
	}
	forced := errors.New("forced failure")
	manager.setTimes = func(path string, modified, created time.Time) error {
		if path == firstTo {
			return forced
		}
		return setFileTimes(path, modified, created)
	}

	dated, err := manager.ApplyDates()
	if dated != 1 || !errors.Is(err, forced) {
		t.Fatalf("ApplyDates() = %d, %v", dated, err)
	}
	assertModified(t, secondTo, releaseDate)

	// The same file still refuses on undo: names come back, and that is said.
	manager.setTimes = func(path string, modified, created time.Time) error {
		if path == first {
			return forced
		}
		return setFileTimes(path, modified, created)
	}
	if err := undoLast(manager); !errors.Is(err, ErrDatesNotRestored) || !errors.Is(err, forced) {
		t.Fatalf("Undo() = %v", err)
	}
	assertFiles(t, root, map[string]string{"first.mkv": "first.mkv", "second.mkv": "second.mkv"})
	assertModified(t, second, originalDate)
	if hasUndo(manager) || manager.HasPendingRecovery() {
		t.Fatal("an undo that restored the names should be finished")
	}
}

func TestRecoverUndoInterruptedWhileRestoringDates(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	datedFixture(t, from)
	journalPath := filepath.Join(t.TempDir(), "history.json")
	manager := NewManager(journalPath)
	if err := manager.Apply([]Operation{{From: from, To: to, Date: releaseDate, SetCreation: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ApplyDates(); err != nil {
		t.Fatal(err)
	}
	manager.setTimes = func(path string, modified, created time.Time) error {
		if err := setFileTimes(path, modified, created); err != nil {
			t.Error(err)
		}
		panic("crashed")
	}
	func() {
		defer func() { _ = recover() }()
		_ = undoLast(manager)
	}()

	restarted := NewManager(journalPath)
	if err := restarted.Recover(); err != nil {
		t.Fatal(err)
	}
	assertModified(t, to, releaseDate)
	if err := undoLast(restarted); err != nil {
		t.Fatal(err)
	}
	assertModified(t, from, originalDate)
}

func TestUndoReportsEveryDateItCouldNotRestore(t *testing.T) {
	previous := fileDates{PreviousModified: originalDate, PreviousCreated: &releaseDate}
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	manager.setTimes = func(string, time.Time, time.Time) error { return errors.New("forced failure") }

	err := manager.restoreDates([]journalOperation{{To: "old.mkv", Dates: &previous}})
	for _, date := range []time.Time{originalDate, releaseDate} {
		if err == nil || !strings.Contains(err.Error(), date.Format(time.RFC3339)) {
			t.Errorf("restoreDates() = %v, want it to mention %v", err, date)
		}
	}
}

func TestDatesBeforeTheEpoch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.mkv")
	datedFixture(t, path)
	want := time.Date(1927, 1, 10, 12, 0, 0, 0, time.UTC)
	if err := setFileTimes(path, want, want); err != nil {
		t.Fatal(err)
	}
	assertModified(t, path, want)
}

func TestInterruptedUndoKeepsDates(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	datedFixture(t, from)
	journalPath := filepath.Join(t.TempDir(), "history.json")
	manager := NewManager(journalPath)
	if err := manager.Apply([]Operation{{From: from, To: to, Date: releaseDate}}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ApplyDates(); err != nil {
		t.Fatal(err)
	}
	realRename, calls := manager.rename, 0
	manager.rename = func(source, destination string) error {
		calls++
		if calls > 1 {
			return errors.New("crashed")
		}
		return realRename(source, destination)
	}
	if err := undoLast(manager); err == nil {
		t.Fatal("crash should be returned")
	}

	restarted := NewManager(journalPath)
	if err := restarted.Recover(); err != nil {
		t.Fatal(err)
	}
	assertModified(t, to, releaseDate)
	if err := undoLast(restarted); err != nil {
		t.Fatal(err)
	}
	assertModified(t, from, originalDate)
}
