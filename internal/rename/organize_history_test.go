package rename

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestRevertOrganizedFilesOneByOne(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	id := batchesOf(t, manager)[0].ID

	if err := manager.Revert(id, []int{0}); err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(organized)
	delete(want, "TV/Show (2020)/Season 01/Show - S01E01.mkv")
	want["downloads/e1.mkv"] = "first"
	assertTree(t, base, want)

	restarted := NewManager(manager.journalPath)
	assertStates(t, restarted, id, "reverted", "eligible")
	if err := restarted.Revert(id, []int{1}); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
	if left := batchesOf(t, restarted)[0].CreatedDirs; len(left) != 0 {
		t.Fatalf("the batch still owns %v", left)
	}
}

// The batch that created a folder can be reverted before another one that uses it.
func TestLastBatchInFolderRemovesIt(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	for _, operation := range operations {
		if err := manager.Apply([]Operation{operation}); err != nil {
			t.Fatal(err)
		}
	}
	batches := batchesOf(t, manager)
	if len(batches[1].CreatedDirs) != 2 || len(batches[0].CreatedDirs) != 0 {
		t.Fatalf("batches = %#v", batches)
	}

	if err := manager.Revert(batches[1].ID, []int{0}); err != nil {
		t.Fatal(err)
	}
	if !exists(operations[1].To) {
		t.Fatal("the file of the other batch was affected")
	}
	if err := manager.Revert(batches[0].ID, []int{0}); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
}

func TestRevertKeepsFolderMadeAgainByTheUser(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(operations[0].To), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(downloaded)
	want["TV/Show (2020)"] = "/"
	want["TV/Show (2020)/Season 01"] = "/"
	assertTree(t, base, want)
}

// Files can be organized again from inside a library.
func TestRevertBatchesThatMoveBetweenLibraryFolders(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	var again []Operation
	for _, operation := range operations {
		again = append(again, Operation{
			From: operation.To, Root: operation.Root,
			To: filepath.Join(operation.Root, "Show (2021)", "Season 02", filepath.Base(operation.To)),
		})
	}
	if err := manager.Apply(again); err != nil {
		t.Fatal(err)
	}
	batches := batchesOf(t, manager)
	assertStates(t, manager, batches[1].ID, "blocked", "blocked")

	if err := manager.Revert(batches[0].ID, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, organized)
	if err := manager.Revert(batches[1].ID, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
}

// Losing the drive during a revert must leave it recoverable, history included.
func TestUnavailableFolderKeepsRevertRecoverable(t *testing.T) {
	// Two files take two staging renames, then two back to their folder.
	for failing := 1; failing <= 4; failing++ {
		t.Run(fmt.Sprintf("at rename %d", failing), func(t *testing.T) {
			base, operations := libraryFixture(t)
			manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
			if err := manager.Apply(operations); err != nil {
				t.Fatal(err)
			}
			id := batchesOf(t, manager)[0].ID
			offline := base + "-offline"
			realRename, calls := manager.rename, 0
			manager.rename = func(from, to string) error {
				calls++
				if calls == failing {
					if err := os.Rename(base, offline); err != nil {
						t.Fatal(err)
					}
				}
				return realRename(from, to)
			}
			if err := manager.Revert(id, []int{0, 1}); err == nil {
				t.Fatal("losing the drive should be returned")
			}

			restarted := NewManager(manager.journalPath)
			if err := restarted.Recover(); err == nil || !restarted.HasPendingRecovery() {
				t.Fatalf("recovery without the drive = %v, want it to stay pending", err)
			}
			if err := os.Rename(offline, base); err != nil {
				t.Fatal(err)
			}
			if err := restarted.Recover(); err != nil {
				t.Fatal(err)
			}
			assertTree(t, base, organized)
			if err := restarted.Revert(id, []int{0, 1}); err != nil {
				t.Fatal(err)
			}
			assertTree(t, base, downloaded)
		})
	}
}

// A drive that is away is not a reason to change the history.
func TestRevertWithoutDriveChangesNothing(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	id := batchesOf(t, manager)[0].ID
	if err := os.Rename(base, base+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Revert(id, []int{0}); err == nil || manager.HasPendingRecovery() {
		t.Fatalf("revert = %v", err)
	}
	assertStates(t, manager, id, "blocked", "blocked")
	if err := os.Rename(base+"-offline", base); err != nil {
		t.Fatal(err)
	}
	assertStates(t, manager, id, "eligible", "eligible")
	if batch := batchesOf(t, manager)[0]; len(batch.CreatedDirs) != 2 {
		t.Fatalf("created folders = %v", batch.CreatedDirs)
	}
}
