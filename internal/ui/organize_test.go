package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

// organizeFixture loads one matched movie and one matched episode, and
// configures the library folders that are asked for.
func organizeFixture(t *testing.T, movies, shows bool) (application *Application, movieRoot, tvRoot string) {
	t.Helper()
	application = newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	base := t.TempDir()
	movieRoot, tvRoot = filepath.Join(base, "Movies"), filepath.Join(base, "TV")
	options := application.settings.Load()
	if movies {
		options.MovieLibrary = movieRoot
	}
	if shows {
		options.TVLibrary = tvRoot
	}
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{movieRoot, tvRoot} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	application.files = []media.File{{
		Path: filepath.Join(base, "dune.mkv"), Proposed: "Dune (2021).mkv", Status: media.Ready,
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Dune", Year: 2021},
	}, {
		Path: filepath.Join(base, "s.mkv"), Proposed: "Show - S01E02 - Two.mkv", Status: media.Ready,
		Candidate: media.Candidate{
			ID: 2, Kind: media.Episode, Title: "Show", SeriesYear: 2020, Season: 1, Episode: 2,
		},
	}}
	for _, file := range application.files {
		if err := os.WriteFile(file.Path, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application.refresh()
	return application, movieRoot, tvRoot
}

func TestOrganizeOperationsUseLibraryLayouts(t *testing.T) {
	application, movieRoot, tvRoot := organizeFixture(t, true, true)

	operations, skipped, err := application.organizeOperations()
	if err != nil || skipped != 0 || len(operations) != 2 {
		t.Fatalf("operations = %#v, %d skipped, %v", operations, skipped, err)
	}
	for index, want := range []string{
		filepath.Join(movieRoot, "Dune (2021)", "Dune (2021).mkv"),
		filepath.Join(tvRoot, "Show (2020)", "Season 01", "Show - S01E02 - Two.mkv"),
	} {
		if operations[index].To != want {
			t.Errorf("destination %d = %s, want %s", index, operations[index].To, want)
		}
	}
}

func TestBlankLibraryDisablesItsMediaType(t *testing.T) {
	application, _, _ := organizeFixture(t, true, false)
	operations, skipped, err := application.organizeOperations()
	if err != nil || skipped != 1 || len(operations) != 1 {
		t.Fatalf("operations = %#v, %d skipped, %v", operations, skipped, err)
	}

	application, _, _ = organizeFixture(t, false, false)
	if application.canOrganize() || !application.organizeButton.Disabled() {
		t.Fatal("Organize should be unavailable without a library folder")
	}
	if !application.canRename() {
		t.Fatal("Rename should not depend on library folders")
	}
}

func TestOrganizeShowsDestinationsBeforeMoving(t *testing.T) {
	application, movieRoot, _ := organizeFixture(t, true, true)
	options := application.settings.Load()
	options.ConfirmRename = false
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	source := application.files[0].Path
	destination := filepath.Join(movieRoot, "Dune (2021)", "Dune (2021).mkv")

	application.confirmOrganize()

	operations, _, _ := application.organizeOperations()
	if !dialogShows(application, "Move 2 file(s)?") || !strings.Contains(organizePreview(operations), destination) {
		t.Fatal("the destinations were not shown")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("a file moved before confirmation: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(destination)); !os.IsNotExist(err) {
		t.Fatalf("a folder was created before confirmation: %v", err)
	}
}

func TestOrganizeReportsInvalidLibraryWithoutMoving(t *testing.T) {
	application, movieRoot, _ := organizeFixture(t, true, true)
	if err := os.Remove(movieRoot); err != nil {
		t.Fatal(err)
	}

	application.confirmOrganize()

	if !dialogShows(application, "ibrary folder") {
		t.Fatal("the missing library folder was not reported")
	}
	for _, file := range application.files {
		if _, err := os.Stat(file.Path); err != nil {
			t.Fatalf("a source file was affected: %v", err)
		}
	}
}

func TestConfirmedOrganizeMovesAndCanBeReverted(t *testing.T) {
	application, movieRoot, tvRoot := organizeFixture(t, true, true)
	sources := []string{application.files[0].Path, application.files[1].Path}

	application.confirmOrganize()
	// Confirming waits for the operation in progress, and the test for both.
	application.busy = true
	confirmDialog(t, application)
	if len(application.queued) != 1 {
		t.Fatalf("%d actions are waiting, want the organize batch", len(application.queued))
	}
	application.busy = false
	organize := application.queued[0]
	application.queued = nil
	organize()
	application.tasks.Wait()

	for _, path := range []string{
		filepath.Join(movieRoot, "Dune (2021)", "Dune (2021).mkv"),
		filepath.Join(tvRoot, "Show (2020)", "Season 01", "Show - S01E02 - Two.mkv"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	batches, err := application.renamer.History()
	if err != nil || len(batches) != 1 || len(application.files) != 0 {
		t.Fatalf("history = %#v, %v; files = %#v", batches, err, application.files)
	}

	application.showBatch(batches[0].ID)
	if !dialogShows(application, filepath.Dir(sources[0])+" → "+filepath.Join(movieRoot, "Dune (2021)")) {
		t.Error("the folders of the moved file are not shown")
	}
	test.Tap(overlayButton(t, application, "Revert All"))
	if !dialogShows(application, "original folders") {
		t.Error("the confirmation does not mention the move")
	}
	confirmDialog(t, application)
	application.tasks.Wait()

	for _, path := range sources {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	for _, root := range []string{movieRoot, tvRoot} {
		if left, err := os.ReadDir(root); err != nil || len(left) != 0 {
			t.Errorf("%s still holds %v, %v", root, left, err)
		}
	}
}

func TestOrganizeSkipsFilesAlreadyInPlace(t *testing.T) {
	application, movieRoot, _ := organizeFixture(t, true, false)
	folder := "Dune (2021)"
	if runtime.GOOS == "windows" {
		folder = "dune (2021)" // The same folder there.
	}
	application.files = application.files[:1]
	application.files[0].Path = filepath.Join(movieRoot, folder, "Dune (2021).mkv")
	if operations, _, err := application.organizeOperations(); err != nil || len(operations) != 0 {
		t.Fatalf("operations = %#v, %v", operations, err)
	}
	// The case of the file itself can be corrected.
	application.files[0].Path = filepath.Join(movieRoot, folder, "dune (2021).mkv")
	if operations, _, err := application.organizeOperations(); err != nil || len(operations) != 1 {
		t.Fatalf("operations = %#v, %v", operations, err)
	}
}

func TestFailedRenameLeavesExpectedEpisodesAlone(t *testing.T) {
	application, _, _ := organizeFixture(t, true, true)
	application.files = append(application.files, media.File{Imported: true, Status: media.Expected})
	if err := os.Remove(application.files[0].Path); err != nil {
		t.Fatal(err)
	}

	application.applyRename()
	application.tasks.Wait()

	if application.files[0].Status != media.Error || application.files[2].Status != media.Expected {
		t.Fatalf("files = %#v", application.files)
	}
}

// useMediaCenters names the files of the fixture with media center helpers, as
// saving the settings does.
func useMediaCenters(t *testing.T, application *Application) {
	t.Helper()
	options := application.settings.Load()
	options.NamingMode = settings.NamingAdvanced
	options.MovieTemplate, options.EpisodeTemplate = "{plex.id}", "{jellyfin.id}"
	options.ConfirmRename = false
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	if err := application.refreshProposedNames(); err != nil {
		t.Fatal(err)
	}
}

func TestOrganizeUsesMediaCenterLayouts(t *testing.T) {
	application, movieRoot, tvRoot := organizeFixture(t, true, true)
	useMediaCenters(t, application)

	operations, skipped, err := application.organizeOperations()
	if err != nil || skipped != 0 || len(operations) != 2 {
		t.Fatalf("operations = %#v, %d skipped, %v", operations, skipped, err)
	}
	for index, want := range []string{
		filepath.Join(movieRoot, "Dune (2021) {tmdb-1}", "Dune (2021) {tmdb-1}.mkv"),
		filepath.Join(tvRoot, "Show (2020) [tmdbid-2]", "Season 01", "Show (2020) - S01E02.mkv"),
	} {
		if operations[index].To != want {
			t.Errorf("destination %d = %s, want %s", index, operations[index].To, want)
		}
	}
	if err := application.renamer.Check(operations); err != nil {
		t.Fatal(err)
	}
	application.applyOperations(operations, organizeWording)
	application.tasks.Wait()
	for _, operation := range operations {
		if _, err := os.Stat(operation.To); err != nil {
			t.Error(err)
		}
	}
}

func TestOrganizeWithMediaCenterStaysInsideTheLibrary(t *testing.T) {
	application, movieRoot, _ := organizeFixture(t, true, true)
	application.files = application.files[:1]
	application.files[0].Candidate.Title = `../..\Alien/..`
	useMediaCenters(t, application)

	operations, _, err := application.organizeOperations()
	if err != nil || len(operations) != 1 {
		t.Fatalf("operations = %#v, %v", operations, err)
	}
	relative, err := filepath.Rel(movieRoot, operations[0].To)
	if err != nil || filepath.Dir(filepath.Dir(relative)) != "." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		t.Fatalf("destination %s is not one folder below %s", operations[0].To, movieRoot)
	}
}

func TestOrganizeChecksMediaCenterConflicts(t *testing.T) {
	application, movieRoot, _ := organizeFixture(t, true, true)
	useMediaCenters(t, application)
	existing := filepath.Join(movieRoot, "Dune (2021) {tmdb-1}", "Dune (2021) {tmdb-1}.mkv")
	if err := os.Mkdir(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	operations, _, err := application.organizeOperations()
	if err != nil {
		t.Fatal(err)
	}
	if err := application.renamer.Check(operations); err == nil {
		t.Fatal("an existing file at the destination should be a conflict")
	}
}

func TestRenameWithMediaCenterCreatesNoFolder(t *testing.T) {
	application, movieRoot, tvRoot := organizeFixture(t, true, true)
	useMediaCenters(t, application)
	folder := filepath.Dir(application.files[0].Path)

	application.applyRename()
	application.tasks.Wait()

	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	want := []string{"Dune (2021) {tmdb-1}.mkv", "Movies", "Show (2020) - S01E02.mkv", "TV"}
	if !slices.Equal(names, want) {
		t.Errorf("folder holds %q, want %q", names, want)
	}
	for _, root := range []string{movieRoot, tvRoot} {
		if left, err := os.ReadDir(root); err != nil || len(left) != 0 {
			t.Errorf("%s holds %v, %v", root, left, err)
		}
	}
}

func TestMediaCenterWithoutEpisodeFailsTheRow(t *testing.T) {
	application, _, _ := organizeFixture(t, true, true)
	application.files[1].Candidate.Episode = 0
	useMediaCenters(t, application)

	if file := application.files[1]; file.Status != media.Error || !strings.Contains(file.Message, "episode number is required") {
		t.Fatalf("file = %#v", file)
	}
	if operations, _, err := application.organizeOperations(); err != nil || len(operations) != 1 {
		t.Fatalf("operations = %#v, %v", operations, err)
	}
}
