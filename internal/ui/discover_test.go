package ui

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestAddingAFolderReportsSkippedSubfolders(t *testing.T) {
	directory := t.TempDir()
	movie := filepath.Join(directory, "Movie.2024.mkv")
	first, second := filepath.Join(directory, "first"), filepath.Join(directory, "second")
	for _, test := range []struct {
		name           string
		skipped        []string
		status, dialog string
	}{
		{"none", nil, "Added 1 video file(s).", ""},
		{"one", []string{first}, "Added 1 video file(s); skipped 1 unreadable subfolder(s).", first},
		{
			"several", []string{first, second},
			"Added 1 video file(s); skipped 2 unreadable subfolder(s).", "2 unreadable subfolders",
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
