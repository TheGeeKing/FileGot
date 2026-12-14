package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestFileDate(t *testing.T) {
	noon := time.Date(2024, 3, 2, 12, 0, 0, 0, time.Local)
	for _, test := range []struct {
		name      string
		candidate media.Candidate
		want      time.Time
	}{
		{"movie", media.Candidate{Kind: media.Movie, ReleaseDate: "2024-03-02"}, noon},
		{"episode", media.Candidate{Kind: media.Episode, AirDate: "2024-03-02", ReleaseDate: "2020-01-01"}, noon},
		{"episode without air date", media.Candidate{Kind: media.Episode, ReleaseDate: "2024-03-02", SeriesYear: 2024}, time.Time{}},
		{"year only", media.Candidate{Kind: media.Movie, ReleaseDate: "2024", Year: 2024}, time.Time{}},
		{"placeholder year", media.Candidate{Kind: media.Movie, ReleaseDate: "0001-01-01"}, time.Time{}},
		{"invalid", media.Candidate{Kind: media.Movie, ReleaseDate: "2024-13-40"}, time.Time{}},
	} {
		if got := fileDate(test.candidate); !got.Equal(test.want) {
			t.Errorf("%s: fileDate() = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestRenameSetsFileDatesOnlyWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		application := newTestApplication(t)
		options := application.settings.Load()
		options.SetFileDates = enabled
		if err := application.settings.Save(options); err != nil {
			t.Fatal(err)
		}
		directory := t.TempDir()
		original := time.Date(2020, 6, 15, 8, 30, 0, 0, time.UTC)
		for index, date := range []string{"2024-03-02", ""} {
			path := filepath.Join(directory, []string{"dated.mkv", "undated.mkv"}[index])
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, original, original); err != nil {
				t.Fatal(err)
			}
			application.files = append(application.files, media.File{
				Path: path, Status: media.Ready, Proposed: "new-" + filepath.Base(path),
				Candidate: media.Candidate{ID: index + 1, Kind: media.Movie, Title: "Movie", ReleaseDate: date},
			})
		}

		application.applyRename()
		application.tasks.Wait()

		wantDated, wantStatus := original, "Renamed 2 file(s). History can revert them."
		if enabled {
			wantDated = time.Date(2024, 3, 2, 12, 0, 0, 0, time.Local)
			wantStatus += " Set the date of 1 file(s). Skipped 1 without a usable date."
		}
		for name, want := range map[string]time.Time{"new-dated.mkv": wantDated, "new-undated.mkv": original} {
			info, err := os.Stat(filepath.Join(directory, name))
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(want) {
				t.Errorf("enabled=%v: %s modified %v, want %v", enabled, name, info.ModTime(), want)
			}
		}
		if got := application.status.Text; got != wantStatus {
			t.Errorf("enabled=%v: status = %q, want %q", enabled, got, wantStatus)
		}
	}
}

func TestOrganizeSetsDatesAndHistoryRestoresThem(t *testing.T) {
	application, movieRoot, tvRoot := organizeFixture(t, true, true)
	options := application.settings.Load()
	options.SetFileDates = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.files[0].Candidate.ReleaseDate = "2021-09-15"
	application.files[1].Candidate.AirDate = "2020-02-03"
	original := time.Date(2022, 6, 15, 8, 30, 0, 0, time.UTC)
	sources := []string{application.files[0].Path, application.files[1].Path}
	for _, path := range sources {
		if err := os.Chtimes(path, original, original); err != nil {
			t.Fatal(err)
		}
	}
	assertDate := func(path string, want time.Time) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(want) {
			t.Errorf("%s modified %v, want %v", path, info.ModTime(), want)
		}
	}

	operations, _, err := application.organizeOperations()
	if err != nil {
		t.Fatal(err)
	}
	application.applyOperations(operations, organizeWording)
	application.tasks.Wait()

	assertDate(filepath.Join(movieRoot, "Dune (2021)", "Dune (2021).mkv"), time.Date(2021, 9, 15, 12, 0, 0, 0, time.Local))
	assertDate(filepath.Join(tvRoot, "Show (2020)", "Season 01", "Show - S01E02 - Two.mkv"), time.Date(2020, 2, 3, 12, 0, 0, 0, time.Local))
	if want := "Organized 2 file(s). History can revert them. Set the date of 2 file(s)."; application.status.Text != want {
		t.Errorf("status = %q, want %q", application.status.Text, want)
	}

	batches, err := application.renamer.History()
	if err != nil {
		t.Fatal(err)
	}
	application.revertFiles(batches[0], []int{0, 1})
	application.tasks.Wait()
	for _, path := range sources {
		assertDate(path, original)
	}
}
