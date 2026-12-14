package rename

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestApplyAndUndo(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	to := filepath.Join(root, "new.mkv")
	if err := os.WriteFile(from, []byte("movie"), 0o644); err != nil {
		t.Fatal(err)
	}

	manager := NewManager(filepath.Join(root, "config", "last-rename.json"))
	if err := manager.Apply([]Operation{{From: from, To: to}}); err != nil {
		t.Fatal(err)
	}
	if !exists(to) || exists(from) || !hasUndo(manager) {
		t.Fatal("rename was not applied with durable undo")
	}
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	if !exists(from) || exists(to) || hasUndo(manager) {
		t.Fatal("undo did not restore the source")
	}
}

func TestSwap(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "left.mkv")
	right := filepath.Join(root, "right.mkv")
	if err := os.WriteFile(left, []byte("left"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(right, []byte("right"), 0o644); err != nil {
		t.Fatal(err)
	}

	manager := NewManager(filepath.Join(root, "history.json"))
	if err := manager.Apply([]Operation{{From: left, To: right}, {From: right, To: left}}); err != nil {
		t.Fatal(err)
	}
	leftData, _ := os.ReadFile(left)
	rightData, _ := os.ReadFile(right)
	if string(leftData) != "right" || string(rightData) != "left" {
		t.Fatalf("swap result left=%q right=%q", leftData, rightData)
	}
}

func TestCollisionRefused(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	to := filepath.Join(root, "existing.mkv")
	for _, path := range []string{from, to} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manager := NewManager(filepath.Join(root, "history.json"))
	if err := manager.Apply([]Operation{{From: from, To: to}}); err == nil {
		t.Fatal("existing destination should be refused")
	}
	if !exists(from) || !exists(to) {
		t.Fatal("collision check changed files")
	}
}

func TestNoChangeRefused(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "same.mkv")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(filepath.Join(root, "history.json"))
	if err := manager.Apply([]Operation{{From: path, To: path}}); err == nil {
		t.Fatal("no-op batch should be refused")
	}
}

func TestApplyAndUndoCaseChange(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "dune.mkv")
	writeFile(t, from, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))

	if err := manager.Apply([]Operation{{From: from, To: filepath.Join(root, "Dune.mkv")}}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"Dune.mkv": "movie"})
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"dune.mkv": "movie"})
}

func TestDuplicateSourceRefused(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "same.mkv")
	if err := os.WriteFile(from, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(filepath.Join(root, "history.json"))
	err := manager.Apply([]Operation{
		{From: from, To: filepath.Join(root, "one.mkv")},
		{From: from, To: filepath.Join(root, "two.mkv")},
	})
	if err == nil {
		t.Fatal("duplicate source should be refused")
	}
	if !exists(from) {
		t.Fatal("duplicate source check changed the file")
	}
}

func TestRollbackOnFailure(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.mkv")
	second := filepath.Join(root, "second.mkv")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manager := NewManager(filepath.Join(root, "history.json"))
	realRename := manager.rename
	var calls int
	manager.rename = func(from, to string) error {
		calls++
		if calls == 4 {
			return errors.New("forced failure")
		}
		return realRename(from, to)
	}
	err := manager.Apply([]Operation{
		{From: first, To: filepath.Join(root, "first-new.mkv")},
		{From: second, To: filepath.Join(root, "second-new.mkv")},
	})
	if err == nil {
		t.Fatal("forced failure should be returned")
	}
	if !exists(first) || !exists(second) {
		t.Fatal("rollback did not restore all sources")
	}
}

// Samba treats dot files as hidden and can keep that attribute after the
// final rename, so no intermediate name may start with a dot.
func TestTemporaryNameIsNotDotFile(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	if err := os.WriteFile(from, []byte("movie"), 0o644); err != nil {
		t.Fatal(err)
	}

	manager := NewManager(filepath.Join(root, "history.json"))
	realRename := manager.rename
	manager.rename = func(from, to string) error {
		if name := filepath.Base(to); strings.HasPrefix(name, ".") {
			t.Errorf("renamed through a dot file: %s", name)
		}
		return realRename(from, to)
	}
	if err := manager.Apply([]Operation{{From: from, To: filepath.Join(root, "new.mkv")}}); err != nil {
		t.Fatal(err)
	}
	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverPendingApply(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	temp := filepath.Join(root, ".filegot-temp.tmp")
	to := filepath.Join(root, "new.mkv")
	if err := os.WriteFile(temp, []byte("movie"), 0o644); err != nil {
		t.Fatal(err)
	}

	manager := NewManager(filepath.Join(root, "history.json"))
	record := journal{
		Version: journalVersion, State: "pending", Mode: "apply",
		Ops: []journalOperation{{From: from, Temp: temp, To: to}},
	}
	if err := writeLegacy(manager, record); err != nil {
		t.Fatal(err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	if !exists(from) || exists(temp) || manager.HasPendingRecovery() {
		t.Fatal("pending operation was not recovered")
	}
}

// shiftedEpisodes returns two files and the operations that move each one up by
// one episode, so that the first takes the name the second starts with.
func shiftedEpisodes(t *testing.T, root string) []Operation {
	t.Helper()
	one, two, three := filepath.Join(root, "E01.mkv"), filepath.Join(root, "E02.mkv"), filepath.Join(root, "E03.mkv")
	writeFile(t, one, "first")
	writeFile(t, two, "second")
	return []Operation{{From: one, To: two}, {From: two, To: three}}
}

// writeLegacy writes a journal as released versions did.
func writeLegacy(manager *Manager, record journal) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return os.WriteFile(manager.journalPath, data, 0o600)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()
	got := make(map[string]string)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[entry.Name()] = string(content)
	}
	if !maps.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestFailedShiftRestoresEveryFile(t *testing.T) {
	// Two files take two staging renames, then two to their final names.
	for failing := 1; failing <= 4; failing++ {
		t.Run(fmt.Sprintf("rename %d fails", failing), func(t *testing.T) {
			root := t.TempDir()
			operations := shiftedEpisodes(t, root)
			manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
			realRename, calls := manager.rename, 0
			manager.rename = func(from, to string) error {
				calls++
				if calls == failing {
					return errors.New("forced failure")
				}
				return realRename(from, to)
			}

			if err := manager.Apply(operations); err == nil {
				t.Fatal("forced failure should be returned")
			}
			assertFiles(t, root, map[string]string{"E01.mkv": "first", "E02.mkv": "second"})
		})
	}
}

func TestRecoverShiftInterruptedAtEveryStep(t *testing.T) {
	for completed := 0; completed <= 4; completed++ {
		t.Run(fmt.Sprintf("after %d renames", completed), func(t *testing.T) {
			root := t.TempDir()
			operations := shiftedEpisodes(t, root)
			journalPath := filepath.Join(t.TempDir(), "history.json")
			crashed := NewManager(journalPath)
			realRename, calls := crashed.rename, 0
			// Nothing works after the crash, the rollback included.
			crashed.rename = func(from, to string) error {
				calls++
				if calls > completed {
					return errors.New("crashed")
				}
				return realRename(from, to)
			}
			if completed == 4 {
				crashed.rename = func(from, to string) error {
					calls++
					if calls == 4 {
						// The last rename happened but was never reported.
						_ = realRename(from, to)
					}
					if calls >= 4 {
						return errors.New("crashed")
					}
					return realRename(from, to)
				}
			}
			if err := crashed.Apply(operations); err == nil {
				t.Fatal("crash should be returned")
			}

			restarted := NewManager(journalPath)
			if restarted.HasPendingRecovery() {
				if err := restarted.Recover(); err != nil {
					t.Fatal(err)
				}
			}
			assertFiles(t, root, map[string]string{"E01.mkv": "first", "E02.mkv": "second"})
		})
	}
}

func TestRecoverNeverOverwritesAFile(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.mkv")
	writeFile(t, from, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	realRename, calls := manager.rename, 0
	manager.rename = func(from, to string) error {
		calls++
		if calls > 1 {
			return errors.New("crashed")
		}
		return realRename(from, to)
	}
	if err := manager.Apply([]Operation{{From: from, To: filepath.Join(root, "new.mkv")}}); err == nil {
		t.Fatal("crash should be returned")
	}
	writeFile(t, from, "another movie")
	manager.rename = realRename

	if err := manager.Recover(); err == nil {
		t.Fatal("recovery should report the occupied name")
	}
	if content, _ := os.ReadFile(from); string(content) != "another movie" {
		t.Fatalf("recovery overwrote a file with %q", content)
	}
	if !manager.HasPendingRecovery() {
		t.Fatal("incomplete recovery should stay pending")
	}

	// Once the name is free, recovery completes.
	if err := os.Remove(from); err != nil {
		t.Fatal(err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"old.mkv": "movie"})
}

// Version 1 is what FileGot 0.5.0 and earlier leave behind.
func TestRecoverVersionOneJournal(t *testing.T) {
	root := t.TempDir()
	one, two, three := filepath.Join(root, "E01.mkv"), filepath.Join(root, "E02.mkv"), filepath.Join(root, "E03.mkv")
	temp := filepath.Join(root, "filegot-2.tmp")
	writeFile(t, two, "first")
	writeFile(t, temp, "second")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := writeLegacy(manager, journal{
		Version: 1, State: "pending", Mode: "apply",
		Ops: []journalOperation{
			{From: one, Temp: filepath.Join(root, "filegot-1.tmp"), To: two},
			{From: two, Temp: temp, To: three},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"E01.mkv": "first", "E02.mkv": "second"})
}

func TestCleanRollbackLeavesNothingToRecover(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	writeFile(t, from, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	realRename := manager.rename
	failOnce := func() {
		failed := false
		manager.rename = func(source, destination string) error {
			if !failed {
				failed = true
				return errors.New("forced failure")
			}
			return realRename(source, destination)
		}
	}

	failOnce()
	if err := manager.Apply([]Operation{{From: from, To: to}}); err == nil {
		t.Fatal("forced failure should be returned")
	}
	if manager.HasPendingRecovery() {
		t.Fatal("a rename that was fully reverted should not need recovery")
	}

	if err := manager.Apply([]Operation{{From: from, To: to}}); err != nil {
		t.Fatal(err)
	}
	failOnce()
	if err := undoLast(manager); err == nil {
		t.Fatal("forced failure should be returned")
	}
	if manager.HasPendingRecovery() || !hasUndo(manager) {
		t.Fatal("an undo that was fully reverted should still be available")
	}
}

func TestApplyKeepsPendingRecovery(t *testing.T) {
	root := t.TempDir()
	from, other := filepath.Join(root, "old.mkv"), filepath.Join(root, "other.mkv")
	writeFile(t, from, "movie")
	writeFile(t, other, "other movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	realRename, calls := manager.rename, 0
	manager.rename = func(source, destination string) error {
		calls++
		if calls > 1 {
			return errors.New("crashed")
		}
		return realRename(source, destination)
	}
	if err := manager.Apply([]Operation{{From: from, To: filepath.Join(root, "new.mkv")}}); err == nil {
		t.Fatal("crash should be returned")
	}
	manager.rename = realRename

	err := manager.Apply([]Operation{{From: other, To: filepath.Join(root, "other-new.mkv")}})
	if !errors.Is(err, ErrPendingRecovery) {
		t.Fatalf("rename over a pending recovery = %v, want ErrPendingRecovery", err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"old.mkv": "movie", "other.mkv": "other movie"})
}

// undoLast reverts the whole of the newest batch.
func undoLast(manager *Manager) error {
	batches, err := manager.History()
	if err != nil || len(batches) == 0 {
		return errors.Join(err, errors.New("there is nothing to undo"))
	}
	var files []int
	for index, file := range batches[0].Files {
		if file.RevertedAt == nil {
			files = append(files, index)
		}
	}
	return manager.Revert(batches[0].ID, files)
}

func hasUndo(manager *Manager) bool {
	batches, err := manager.History()
	return err == nil && len(batches) > 0 && slices.ContainsFunc(batches[0].Files, func(file File) bool {
		return file.RevertedAt == nil
	})
}
