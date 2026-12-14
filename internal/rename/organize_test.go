package rename

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// libraryFixture returns two downloaded episodes, an empty library root, and
// the operations that organize them.
func libraryFixture(t *testing.T) (base string, operations []Operation) {
	t.Helper()
	base = t.TempDir()
	downloads, library := filepath.Join(base, "downloads"), filepath.Join(base, "TV")
	for _, directory := range []string{downloads, library} {
		if err := os.Mkdir(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for index, content := range []string{"first", "second"} {
		from := filepath.Join(downloads, fmt.Sprintf("e%d.mkv", index+1))
		writeFile(t, from, content)
		operations = append(operations, Operation{
			From: from, Root: library,
			To: filepath.Join(library, "Show (2020)", "Season 01", fmt.Sprintf("Show - S01E0%d.mkv", index+1)),
		})
	}
	return base, operations
}

// tree maps every path below base to its content, and directories to "/".
func tree(t *testing.T, base string) map[string]string {
	t.Helper()
	found := make(map[string]string)
	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == base {
			return err
		}
		relative, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			found[filepath.ToSlash(relative)] = "/"
			return nil
		}
		content, err := os.ReadFile(path)
		found[filepath.ToSlash(relative)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func assertTree(t *testing.T, base string, want map[string]string) {
	t.Helper()
	if got := tree(t, base); !maps.Equal(got, want) {
		t.Fatalf("tree = %v, want %v", got, want)
	}
}

var (
	downloaded = map[string]string{
		"TV": "/", "downloads": "/", "downloads/e1.mkv": "first", "downloads/e2.mkv": "second",
	}
	organized = map[string]string{
		"downloads": "/", "TV": "/", "TV/Show (2020)": "/", "TV/Show (2020)/Season 01": "/",
		"TV/Show (2020)/Season 01/Show - S01E01.mkv": "first",
		"TV/Show (2020)/Season 01/Show - S01E02.mkv": "second",
	}
)

func TestOrganizeAndUndo(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))

	if err := manager.Check(operations); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)

	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, organized)

	// Undo works from the journal alone, after a restart.
	if err := undoLast(NewManager(manager.journalPath)); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
}

func TestUndoOrganizeKeepsWhatIsNotItsOwn(t *testing.T) {
	base, operations := libraryFixture(t)
	if err := os.Mkdir(filepath.Join(base, "TV", "Show (2020)"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(base, "TV", "Show (2020)", "Season 01", "poster.jpg"), "art")
	// The emptied source folder was tidied away.
	if err := os.Remove(filepath.Join(base, "downloads")); err != nil {
		t.Fatal(err)
	}

	if err := undoLast(manager); err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(downloaded)
	want["TV/Show (2020)"] = "/"
	want["TV/Show (2020)/Season 01"] = "/"
	want["TV/Show (2020)/Season 01/poster.jpg"] = "art"
	assertTree(t, base, want)
}

func TestOrganizePreflightChangesNothing(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, base string, operations []Operation, manager *Manager){
		"missing root": func(t *testing.T, base string, operations []Operation, _ *Manager) {
			operations[1].Root = filepath.Join(base, "missing")
			operations[1].To = filepath.Join(base, "missing", "e2.mkv")
		},
		"relative root": func(_ *testing.T, _ string, operations []Operation, _ *Manager) {
			operations[1].Root = "TV"
		},
		"root is a file": func(_ *testing.T, _ string, operations []Operation, _ *Manager) {
			operations[1].Root = operations[0].From
		},
		"outside the root": func(_ *testing.T, base string, operations []Operation, _ *Manager) {
			operations[1].To = filepath.Join(base, "TV", "..", "escaped.mkv")
		},
		"file in place of a folder": func(t *testing.T, base string, operations []Operation, _ *Manager) {
			writeFile(t, filepath.Join(base, "TV", "Blocked"), "file")
			operations[1].To = filepath.Join(base, "TV", "Blocked", "e2.mkv")
		},
		"existing destination": func(t *testing.T, _ string, operations []Operation, _ *Manager) {
			if err := os.MkdirAll(filepath.Dir(operations[1].To), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, operations[1].To, "kept")
		},
		"duplicate destination": func(_ *testing.T, _ string, operations []Operation, _ *Manager) {
			operations[1].To = operations[0].To
		},
		"other filesystem": func(_ *testing.T, base string, _ []Operation, manager *Manager) {
			manager.volume = func(directory string) (uint64, error) {
				if samePath(directory, filepath.Join(base, "TV")) {
					return 2, nil
				}
				return 1, nil
			}
		},
		"no root": func(_ *testing.T, _ string, operations []Operation, _ *Manager) {
			operations[1].Root = ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			base, operations := libraryFixture(t)
			manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
			spoil(t, base, operations, manager)
			before := tree(t, base)

			if err := manager.Check(operations); err == nil {
				t.Error("Check accepted the batch")
			}
			if err := manager.Apply(operations); err == nil {
				t.Fatal("Apply accepted the batch")
			}
			assertTree(t, base, before)
			if manager.HasPendingRecovery() || hasUndo(manager) {
				t.Fatal("a refused batch left a journal")
			}
		})
	}
}

func TestFailedOrganizeRestoresEverything(t *testing.T) {
	// Two files take two staging renames, then two into the library.
	for failing := 1; failing <= 4; failing++ {
		t.Run(fmt.Sprintf("rename %d fails", failing), func(t *testing.T) {
			base, operations := libraryFixture(t)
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
			assertTree(t, base, downloaded)
			if manager.HasPendingRecovery() {
				t.Fatal("a fully reverted batch should not need recovery")
			}
		})
	}
}

// crashAfter makes every rename beyond the first completed ones fail, the
// rollback included.
func crashAfter(manager *Manager, completed int) {
	realRename, calls := manager.rename, 0
	manager.rename = func(from, to string) error {
		calls++
		if calls > completed {
			return errors.New("crashed")
		}
		return realRename(from, to)
	}
}

func TestRecoverOrganizeInterruptedAtEveryStep(t *testing.T) {
	for completed := 0; completed < 4; completed++ {
		t.Run(fmt.Sprintf("after %d renames", completed), func(t *testing.T) {
			base, operations := libraryFixture(t)
			crashed := NewManager(filepath.Join(t.TempDir(), "history.json"))
			crashAfter(crashed, completed)
			if err := crashed.Apply(operations); err == nil {
				t.Fatal("crash should be returned")
			}
			// Nothing is left to restore at zero renames, only folders.
			restarted := NewManager(crashed.journalPath)
			if restarted.HasPendingRecovery() {
				if err := restarted.Recover(); err != nil {
					t.Fatal(err)
				}
			}
			assertTree(t, base, downloaded)
		})
	}
}

func TestRecoverOrganizeAfterSourceFolderRemoved(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err != nil {
		t.Fatal(err)
	}
	// A crash before the batch was marked applied, then the emptied source
	// folder is tidied away.
	stored, err := manager.load()
	if err != nil {
		t.Fatal(err)
	}
	batch := stored.Batches[0]
	stored.Batches = nil
	stored.Pending = &transaction{Mode: modeApply, BatchID: batch.ID, CreatedDirs: batch.CreatedDirs}
	for _, file := range batch.Files {
		stored.Pending.Ops = append(stored.Pending.Ops, journalOperation{
			From: file.From, Temp: file.From + ".tmp", To: file.To, Placed: true,
		})
	}
	if err := manager.save(stored); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(base, "downloads")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
}

func TestInterruptedUndoOfOrganizeCanBeRetried(t *testing.T) {
	for completed := 0; completed < 4; completed++ {
		t.Run(fmt.Sprintf("after %d renames", completed), func(t *testing.T) {
			base, operations := libraryFixture(t)
			manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
			if err := manager.Apply(operations); err != nil {
				t.Fatal(err)
			}
			crashed := NewManager(manager.journalPath)
			crashAfter(crashed, completed)
			if err := undoLast(crashed); err == nil {
				t.Fatal("crash should be returned")
			}

			restarted := NewManager(manager.journalPath)
			if restarted.HasPendingRecovery() {
				if err := restarted.Recover(); err != nil {
					t.Fatal(err)
				}
			}
			assertTree(t, base, organized)
			if err := undoLast(restarted); err != nil {
				t.Fatal(err)
			}
			assertTree(t, base, downloaded)
		})
	}
}

func TestVolumeIDMatchesWithinOneFilesystem(t *testing.T) {
	base := t.TempDir()
	nested := filepath.Join(base, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	outer, outerErr := volumeID(base)
	inner, innerErr := volumeID(nested)
	if outerErr != nil || innerErr != nil || outer != inner {
		t.Fatalf("volumeID = %d, %v and %d, %v", outer, outerErr, inner, innerErr)
	}
}

// A drive that disappears mid-batch fails every rename, and recovery must wait
// for it instead of forgetting the names of the staged files.
func TestUnavailableFolderKeepsRecoveryPending(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	offline := base + "-offline"
	realRename, calls := manager.rename, 0
	manager.rename = func(from, to string) error {
		calls++
		if calls == 4 {
			if err := os.Rename(base, offline); err != nil {
				t.Fatal(err)
			}
		}
		return realRename(from, to)
	}
	if err := manager.Apply(operations); err == nil {
		t.Fatal("losing the drive should be returned")
	}
	if !manager.HasPendingRecovery() {
		t.Fatal("the journal was dropped while the files were unreachable")
	}
	if err := manager.Recover(); err == nil || !manager.HasPendingRecovery() {
		t.Fatalf("recovery without the drive = %v, want it to stay pending", err)
	}

	if err := os.Rename(offline, base); err != nil {
		t.Fatal(err)
	}
	if err := manager.Recover(); err != nil {
		t.Fatal(err)
	}
	assertTree(t, base, downloaded)
}

// Deleting a file after an interruption must not block FileGot for good.
func TestRecoverSettlesDeletedFile(t *testing.T) {
	base, operations := libraryFixture(t)
	crashed := NewManager(filepath.Join(t.TempDir(), "history.json"))
	crashAfter(crashed, 2)
	if err := crashed.Apply(operations); err == nil {
		t.Fatal("crash should be returned")
	}
	stored, err := crashed.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(stored.Pending.Ops[0].Temp); err != nil {
		t.Fatal(err)
	}
	restarted := NewManager(crashed.journalPath)
	if err := restarted.Recover(); err != nil || restarted.HasPendingRecovery() {
		t.Fatalf("recovery = %v", err)
	}
	want := maps.Clone(downloaded)
	delete(want, "downloads/e1.mkv")
	assertTree(t, base, want)
}

func TestFolderCreatedBySomeoneElseIsKept(t *testing.T) {
	base, operations := libraryFixture(t)
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	ops, directories, err := manager.prepare(operations)
	if err != nil {
		t.Fatal(err)
	}
	// It appears between the preflight and the moves.
	if err := os.Mkdir(filepath.Join(base, "TV", "Show (2020)"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager.rename = func(string, string) error { return errors.New("forced failure") }
	if err := manager.execute(history{
		Pending: &transaction{Mode: modeApply, Ops: ops, CreatedDirs: directories},
	}); err == nil {
		t.Fatal("forced failure should be returned")
	}
	want := maps.Clone(downloaded)
	want["TV/Show (2020)"] = "/"
	assertTree(t, base, want)
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
}

// Moving a relative link breaks it, and Undo could not find it again.
func TestOrganizeRefusesSymbolicLinks(t *testing.T) {
	base, operations := libraryFixture(t)
	link := filepath.Join(base, "downloads", "link.mkv")
	symlink(t, "e1.mkv", link)
	operations[0].From = link
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err == nil {
		t.Fatal("a symbolic link was moved")
	}
	if _, err := os.Stat(link); err != nil {
		t.Fatal(err)
	}
}

func TestBrokenLinkAtDestinationIsNotOverwritten(t *testing.T) {
	base, operations := libraryFixture(t)
	destination := filepath.Join(base, "TV", "taken.mkv")
	symlink(t, filepath.Join(base, "unmounted.mkv"), destination)
	operations[0].To = destination
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	if err := manager.Apply(operations); err == nil {
		t.Fatal("a broken link was overwritten")
	}
	if _, err := os.Lstat(destination); err != nil {
		t.Fatal(err)
	}
}

// The temporary directory and /dev/shm are two filesystems on most Linux systems.
func TestOrganizeRefusesRealOtherFilesystem(t *testing.T) {
	base, operations := libraryFixture(t)
	library, err := os.MkdirTemp("/dev/shm", "filegot-")
	if err != nil {
		t.Skipf("no second filesystem: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(library) })
	source, sourceErr := volumeID(base)
	destination, destinationErr := volumeID(library)
	if sourceErr != nil || destinationErr != nil {
		t.Fatal(sourceErr, destinationErr)
	}
	if source == destination {
		t.Skip("no second filesystem")
	}
	for index := range operations {
		operations[index].Root = library
		operations[index].To = filepath.Join(library, "Show", filepath.Base(operations[index].To))
	}
	manager := NewManager(filepath.Join(t.TempDir(), "history.json"))
	manager.rename = func(from, _ string) error {
		t.Errorf("%s was moved", from)
		return errors.New("moved")
	}
	if err := manager.Apply(operations); err == nil {
		t.Fatal("a move to another filesystem was accepted")
	}
	assertTree(t, base, downloaded)
	assertTree(t, library, map[string]string{})
}
