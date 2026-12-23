package rename

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// applyFiles creates each named file and renames them all to "new "+name.
func applyFiles(t *testing.T, manager *Manager, root string, names ...string) {
	t.Helper()
	var operations []Operation
	for _, name := range names {
		path := filepath.Join(root, name)
		writeFile(t, path, name)
		operations = append(operations, Operation{From: path, To: filepath.Join(root, "new "+name)})
	}
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
}

func batchesOf(t *testing.T, manager *Manager) []Batch {
	t.Helper()
	batches, err := manager.History()
	if err != nil {
		t.Fatal(err)
	}
	return batches
}

// states describes each file of a batch as inspected.
func states(t *testing.T, manager *Manager, id string) []string {
	t.Helper()
	batch, err := manager.Inspect(id)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, file := range batch.Files {
		switch {
		case file.RevertedAt != nil:
			result = append(result, "reverted")
		case file.Eligible():
			result = append(result, "eligible")
		default:
			result = append(result, "blocked")
		}
	}
	return result
}

func assertStates(t *testing.T, manager *Manager, id string, want ...string) {
	t.Helper()
	if got := states(t, manager, id); !slices.Equal(got, want) {
		t.Fatalf("states = %v, want %v", got, want)
	}
}

func TestHistorySurvivesRestartNewestFirst(t *testing.T) {
	root := t.TempDir()
	journalPath := filepath.Join(t.TempDir(), "history.json")
	manager := NewManager(journalPath)
	applyFiles(t, manager, root, "a.mkv")
	applyFiles(t, manager, root, "b.mkv", "c.mkv")

	batches := batchesOf(t, NewManager(journalPath))
	if len(batches) != 2 || len(batches[0].Files) != 2 || len(batches[1].Files) != 1 {
		t.Fatalf("batches = %#v", batches)
	}
	if batches[0].ID == batches[1].ID || batches[0].CompletedAt.Before(batches[1].CompletedAt) {
		t.Fatalf("batches are not newest first: %#v", batches)
	}
}

func TestRevertOneFileThenTheRest(t *testing.T) {
	root := t.TempDir()
	journalPath := filepath.Join(t.TempDir(), "history.json")
	manager := NewManager(journalPath)
	applyFiles(t, manager, root, "a.mkv", "b.mkv", "c.mkv")
	id := batchesOf(t, manager)[0].ID

	if err := manager.Revert(id, []int{1}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"new a.mkv": "a.mkv", "b.mkv": "b.mkv", "new c.mkv": "c.mkv"})
	manager = NewManager(journalPath)
	assertStates(t, manager, id, "eligible", "reverted", "eligible")
	if err := manager.Revert(id, []int{1}); err == nil {
		t.Fatal("a reverted file cannot be reverted again")
	}

	if err := manager.Revert(id, []int{0, 2}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"a.mkv": "a.mkv", "b.mkv": "b.mkv", "c.mkv": "c.mkv"})
	assertStates(t, manager, id, "reverted", "reverted", "reverted")
}

func TestRevertConflictChangesNothing(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, root string){
		"original name taken": func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "b.mkv"), "intruder")
		},
		"renamed file missing": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "new b.mkv")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
			applyFiles(t, manager, root, "a.mkv", "b.mkv")
			id := batchesOf(t, manager)[0].ID
			spoil(t, root)
			before, err := os.ReadFile(manager.journalPath)
			if err != nil {
				t.Fatal(err)
			}

			if err := manager.Revert(id, []int{0, 1}); err == nil {
				t.Fatal("conflict should be refused")
			}
			if content, _ := os.ReadFile(filepath.Join(root, "new a.mkv")); string(content) != "a.mkv" {
				t.Fatal("an unrelated selected file was moved")
			}
			if after, _ := os.ReadFile(manager.journalPath); string(after) != string(before) {
				t.Fatalf("history changed: %s", after)
			}
			assertStates(t, manager, id, "eligible", "blocked")
		})
	}
}

func TestRevertNamesAMissingFolder(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "Shows")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(filepath.Join(root, "rename.json"))
	applyFiles(t, manager, folder, "a.mkv")
	problem := func() string {
		t.Helper()
		batch, err := manager.Inspect(batchesOf(t, manager)[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return batch.Files[0].Problem
	}

	if err := os.Remove(filepath.Join(folder, "new a.mkv")); err != nil {
		t.Fatal(err)
	}
	if got, want := problem(), "the renamed file is missing"; got != want {
		t.Errorf("problem without the file = %q, want %q", got, want)
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if got, want := problem(), "the folder "+folder+" is not available"; got != want {
		t.Errorf("problem without the folder = %q, want %q", got, want)
	}
}

func TestSwappedNamesRevertTogether(t *testing.T) {
	root := t.TempDir()
	left, right := filepath.Join(root, "left.mkv"), filepath.Join(root, "right.mkv")
	writeFile(t, left, "left")
	writeFile(t, right, "right")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply([]Operation{{From: left, To: right}, {From: right, To: left}}); err != nil {
		t.Fatal(err)
	}
	id := batchesOf(t, manager)[0].ID

	assertStates(t, manager, id, "eligible", "eligible")
	if err := manager.Revert(id, []int{0}); err == nil {
		t.Fatal("half of a swap cannot be reverted")
	}
	if err := manager.Revert(id, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"left.mkv": "left", "right.mkv": "right"})
}

func TestLaterBatchIsRevertedFirst(t *testing.T) {
	root := t.TempDir()
	first, second, third := filepath.Join(root, "1.mkv"), filepath.Join(root, "2.mkv"), filepath.Join(root, "3.mkv")
	writeFile(t, first, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	for _, operation := range []Operation{{From: first, To: second}, {From: second, To: third}} {
		if err := manager.Apply([]Operation{operation}); err != nil {
			t.Fatal(err)
		}
	}
	// Another file takes the name that the first batch gave.
	writeFile(t, second, "another movie")
	older, newer := batchesOf(t, manager)[1].ID, batchesOf(t, manager)[0].ID

	assertStates(t, manager, older, "blocked")
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	if err := manager.Revert(newer, []int{0}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Revert(older, []int{0}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"1.mkv": "movie"})
}

func TestRecoverInterruptedRevertAtEveryStep(t *testing.T) {
	// Two files take two staging renames, then two to their original names.
	for completed := 0; completed < 4; completed++ {
		root := t.TempDir()
		journalPath := filepath.Join(t.TempDir(), "history.json")
		crashed := NewManager(journalPath)
		applyFiles(t, crashed, root, "a.mkv", "b.mkv")
		id := batchesOf(t, crashed)[0].ID
		realRename, calls := crashed.rename, 0
		crashed.rename = func(from, to string) error {
			calls++
			if calls > completed {
				return errors.New("crashed")
			}
			return realRename(from, to)
		}
		if err := crashed.Revert(id, []int{0, 1}); err == nil {
			t.Fatal("crash should be returned")
		}

		restarted := NewManager(journalPath)
		if restarted.HasPendingRecovery() {
			if err := restarted.Revert(id, []int{0}); !errors.Is(err, ErrPendingRecovery) {
				t.Fatalf("revert over a pending recovery = %v", err)
			}
			if err := restarted.Recover(); err != nil {
				t.Fatal(err)
			}
		}
		assertFiles(t, root, map[string]string{"new a.mkv": "a.mkv", "new b.mkv": "b.mkv"})
		assertStates(t, restarted, id, "eligible", "eligible")
	}
}

func TestUpgradeKeepsAppliedJournal(t *testing.T) {
	for _, version := range []int{untrackedVersion, journalVersion} {
		root := t.TempDir()
		from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
		writeFile(t, to, "movie")
		manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
		if err := writeLegacy(manager, journal{
			Version: version, State: "applied", Mode: "apply",
			Ops: []journalOperation{{From: from, Temp: filepath.Join(root, "filegot-1.tmp"), To: to}},
		}); err != nil {
			t.Fatal(err)
		}
		applyFiles(t, manager, root, "other.mkv")

		batches := batchesOf(t, manager)
		if len(batches) != 2 || batches[1].Files[0].To != to {
			t.Fatalf("version %d: batches = %#v", version, batches)
		}
		if err := manager.Revert(batches[1].ID, []int{0}); err != nil {
			t.Fatal(err)
		}
		assertFiles(t, root, map[string]string{"old.mkv": "movie", "new other.mkv": "other.mkv"})
	}
}

func TestUpgradeKeepsInterruptedUndo(t *testing.T) {
	root := t.TempDir()
	original, renamed := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	temp := filepath.Join(root, "filegot-1.tmp")
	writeFile(t, temp, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := writeLegacy(manager, journal{
		Version: journalVersion, State: "pending", Mode: "undo",
		Ops: []journalOperation{{From: renamed, Temp: temp, To: original}},
	}); err != nil {
		t.Fatal(err)
	}

	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, root, map[string]string{"new.mkv": "movie"})
	assertStates(t, manager, batchesOf(t, manager)[0].ID, "eligible")
}

func TestUnreadableHistoryIsNotReplaced(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "old.mkv")
	writeFile(t, path, "movie")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	writeFile(t, manager.journalPath, `{"version": 99}`)

	err := manager.Apply([]Operation{{From: path, To: filepath.Join(root, "new.mkv")}})
	if err == nil || !strings.Contains(err.Error(), manager.journalPath) {
		t.Fatalf("rename over an unreadable history = %v, want an error naming the file", err)
	}
	if _, err := manager.History(); err == nil || !strings.Contains(err.Error(), manager.journalPath) {
		t.Fatalf("unreadable history = %v, want an error naming the file", err)
	}
	if content, _ := os.ReadFile(manager.journalPath); string(content) != `{"version": 99}` {
		t.Fatalf("history was replaced: %s", content)
	}
	assertFiles(t, root, map[string]string{"old.mkv": "movie"})
}

// failSaves makes every journal write fail until the returned function is called.
func failSaves(t *testing.T, manager *Manager) func() {
	t.Helper()
	blocker := manager.journalPath + ".tmp"
	if err := os.Mkdir(blocker, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(blocker); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnsavedRollbackStaysRecoverable(t *testing.T) {
	// The journal becomes unwritable during one of the four renames. If that
	// rename still succeeds, the next thing to fail is saving the journal.
	for failing := 1; failing <= 4; failing++ {
		for _, renameFails := range []bool{false, true} {
			t.Run(fmt.Sprintf("rename %d, fails %v", failing, renameFails), func(t *testing.T) {
				root := t.TempDir()
				operations := shiftedEpisodes(t, root)
				manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
				realRename, calls := manager.rename, 0
				var restore func()
				manager.rename = func(from, to string) error {
					calls++
					if calls == failing {
						restore = failSaves(t, manager)
						if renameFails {
							return errors.New("forced failure")
						}
					}
					return realRename(from, to)
				}
				if err := manager.Apply(operations); err == nil {
					t.Fatal("failure should be returned")
				}
				restore()

				restarted := NewManager(manager.journalPath)
				if restarted.HasPendingRecovery() {
					if err := restarted.Recover(); err != nil {
						t.Error(err)
					}
				}
				assertFiles(t, root, map[string]string{"E01.mkv": "first", "E02.mkv": "second"})
			})
		}
	}
}

// A file that was put back at a path must not be taken for the one that an
// unreverted rename left there and that has since disappeared.
func TestRevertDoesNotMoveAnotherRevertedFile(t *testing.T) {
	root := t.TempDir()
	a, b, x := filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv"), filepath.Join(root, "x.mkv")
	writeFile(t, a, "first")
	writeFile(t, x, "second")
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	for _, operation := range []Operation{{From: a, To: b}, {From: x, To: a}} {
		if err := manager.Apply([]Operation{operation}); err != nil {
			t.Fatal(err)
		}
	}
	older, newer := batchesOf(t, manager)[1].ID, batchesOf(t, manager)[0].ID
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	if err := manager.Revert(older, []int{0}); err != nil {
		t.Fatal(err)
	}

	assertStates(t, manager, newer, "blocked")
	if err := manager.Revert(newer, []int{0}); err == nil {
		t.Fatal("the file of another batch was moved")
	}
	assertFiles(t, root, map[string]string{"a.mkv": "first"})
}

func TestHistoryRecordsTheProviderOfEachMatch(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "old.mkv"), filepath.Join(root, "new.mkv")
	if err := os.WriteFile(from, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(root, "journal.json")
	operation := Operation{From: from, To: to, Provider: "tvmaze", ProviderID: 180}
	if err := NewManager(journal).Apply([]Operation{operation}); err != nil {
		t.Fatal(err)
	}
	// Read from disk, as after a restart.
	stored, err := NewManager(journal).load()
	if err != nil {
		t.Fatal(err)
	}
	if file := stored.Batches[0].Files[0]; file.Provider != "tvmaze" || file.ProviderID != 180 {
		t.Errorf("recorded match = %q %d, want tvmaze 180", file.Provider, file.ProviderID)
	}
}
