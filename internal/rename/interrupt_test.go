package rename

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCancelledRenameIsRolledBack(t *testing.T) {
	for cancelAt := range 5 {
		t.Run(fmt.Sprintf("after %d renames", cancelAt), func(t *testing.T) {
			root := t.TempDir()
			operations := shiftedEpisodes(t, root)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			manager := NewManager(filepath.Join(t.TempDir(), "history.json")).WithContext(ctx)
			calls := 0
			manager.rename = func(from, to string) error {
				calls++
				err := os.Rename(from, to)
				if calls == cancelAt {
					cancel()
				}
				return err
			}
			if cancelAt == 0 {
				cancel()
			}
			err := manager.Apply(operations)
			if cancelAt == 4 {
				// Everything is renamed by then.
				if err != nil || len(batchesOf(t, manager)) != 1 {
					t.Fatalf("completed rename = %v", err)
				}
				return
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Apply() = %v, want context.Canceled", err)
			}
			assertFiles(t, root, map[string]string{"E01.mkv": "first", "E02.mkv": "second"})
			if manager.HasPendingRecovery() || len(batchesOf(t, manager)) != 0 {
				t.Fatal("the cancelled rename was not cleared")
			}
		})
	}
}

func TestInterruptedListsWhatRecoverMovesBack(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv")
	writeFile(t, first, "a")
	writeFile(t, second, "b")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if operations, pending, err := manager.Interrupted(); err != nil || pending || len(operations) != 0 {
		t.Fatalf("without a journal: %v, %v, %v", operations, pending, err)
	}
	calls := 0
	manager.rename = func(from, to string) error {
		if calls++; calls > 1 {
			return errors.New("crashed")
		}
		return os.Rename(from, to)
	}
	if err := manager.Apply([]Operation{{From: first, To: first + ".x"}, {From: second, To: second + ".x"}}); err == nil {
		t.Fatal("the crash was not returned")
	}

	restarted := NewManager(manager.journalPath)
	operations, pending, err := restarted.Interrupted()
	if err != nil || !pending || len(operations) != 2 {
		t.Fatalf("Interrupted() = %v, %v, %v", operations, pending, err)
	}
	if !exists(operations[0].Current) || operations[0].Current == first || operations[0].Original != first ||
		operations[1].Current != second || operations[1].Original != second {
		t.Fatalf("operations = %#v", operations)
	}
	if err := restarted.Recover(); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"a.mkv": "a", "b.mkv": "b"})
}
