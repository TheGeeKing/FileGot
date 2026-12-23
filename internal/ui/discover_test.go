package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestAddingAFolderReportsSkippedSubfolders(t *testing.T) {
	directory := t.TempDir()
	movie := filepath.Join(directory, "Movie.2024.mkv")
	var folders []string
	for index := range 7 {
		folders = append(folders, filepath.Join(directory, fmt.Sprintf("folder%d", index)))
	}
	for _, test := range []struct {
		name           string
		skipped        []string
		status, dialog string
	}{
		{"none", nil, "Added 1 video file(s).", ""},
		{"one", folders[:1], "Added 1 video file(s); 1 subfolder(s) could not be fully read.", "subfolder could not be fully read: open " + folders[0]},
		{
			"five", folders[:5],
			"Added 1 video file(s); 5 subfolder(s) could not be fully read.",
			"5 subfolders could not be fully read:\n" + strings.Join(folders[:5], "\n"),
		},
		{
			"more than five", folders,
			"Added 1 video file(s); 7 subfolder(s) could not be fully read.",
			"7 subfolders could not be fully read:\n" + strings.Join(folders[:5], "\n") + "\nand 2 more",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			application := newTestApplication(t)
			options := application.settings.Load()
			options.AutoMatch = false
			if err := application.settings.Save(options); err != nil {
				t.Fatal(err)
			}
			application.discover = func(_ []string, options media.DiscoverOptions) ([]media.File, error) {
				for _, folder := range test.skipped {
					if options.OnSkip != nil {
						options.OnSkip(folder, &fs.PathError{Op: "open", Path: folder, Err: fs.ErrPermission})
					}
				}
				return []media.File{{Path: movie, Parsed: media.Parse(movie)}}, nil
			}

			application.addPaths([]string{directory})

			if len(application.files) != 1 {
				t.Errorf("files = %#v, want the readable one", application.files)
			}
			if application.status.Text != test.status {
				t.Errorf("status = %q, want %q", application.status.Text, test.status)
			}
			// Automatic matching replaces the status, so a dialog is needed too.
			if test.dialog == "" {
				if application.window.Canvas().Overlays().Top() != nil {
					t.Error("a dialog opened although nothing was skipped")
				}
			} else if application.window.Canvas().Overlays().Top() == nil {
				t.Error("no dialog reports the skipped subfolders")
			} else if !dialogShows(application, test.dialog) {
				t.Errorf("the dialog does not show %q", test.dialog)
			} else if len(test.skipped) <= 5 && dialogShows(application, " more") {
				t.Error("the dialog counts more folders although all are named")
			}
		})
	}
}

func TestAddingAMissingFolderIsAnError(t *testing.T) {
	application := newTestApplication(t)
	missing := filepath.Join(t.TempDir(), "missing")

	application.addPaths([]string{missing})

	if application.window.Canvas().Overlays().Top() == nil || !dialogShows(application, missing) {
		t.Error("the missing folder was not reported")
	}
}

func TestAddingSeveralItemsKeepsTheReadableOnes(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.AutoMatch = false
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	movie, missing := filepath.Join(directory, "Movie.2024.mkv"), filepath.Join(directory, "missing")
	if err := os.WriteFile(movie, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	application.addPaths([]string{missing, movie})

	if len(application.files) != 1 || application.status.Text != "Added 1 video file(s)." {
		t.Errorf("files = %#v, status = %q, want the readable file", application.files, application.status.Text)
	}
	if application.window.Canvas().Overlays().Top() == nil || !dialogShows(application, missing) {
		t.Error("the missing item was not reported")
	}
}

func TestAddingItemsReportsErrorsAndSkippedSubfoldersTogether(t *testing.T) {
	application := newTestApplication(t)
	application.discover = func(_ []string, options media.DiscoverOptions) ([]media.File, error) {
		options.OnSkip("locked", &fs.PathError{Op: "open", Path: "locked", Err: fs.ErrPermission})
		return nil, errors.New("a missing item")
	}

	application.addPaths([]string{"any"})

	if overlays := application.window.Canvas().Overlays().List(); len(overlays) != 1 {
		t.Fatalf("%d dialogs are open, want 1", len(overlays))
	}
	if !dialogShows(application, "missing item") || !dialogShows(application, "locked") {
		t.Error("the dialog does not show both problems")
	}
}
