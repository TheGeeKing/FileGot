package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
)

var organizeWording = operationWording{"Organizing files…", "Organized", "Organize"}

// organizeOperations plans the moves of the matched files, or of the selected
// ones, into their libraries. skipped counts those that would move if their
// media type had a library folder.
func (application *Application) organizeOperations() (operations []rename.Operation, skipped int, err error) {
	if application.settings == nil {
		return nil, 0, nil
	}
	options := application.settings.Load()
	for index, file := range application.files {
		if len(application.selectedRows) > 0 && !application.selectedRows[index] {
			continue
		}
		if file.Path == "" || file.Status != media.Ready || file.Candidate.ID == 0 || file.Proposed == "" {
			continue
		}
		root := options.LibraryRoot(file.Candidate.Kind)
		if root == "" {
			skipped++
			continue
		}
		folders, err := options.LibraryFolders(file.Candidate)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: %w", file.Path, err)
		}
		destination := filepath.Join(append(append([]string{root}, folders...), file.Proposed)...)
		// Already in place. Moving into the same folder cannot change the case of
		// its name, only that of the file.
		if pathKey(filepath.Dir(file.Path)) == pathKey(filepath.Dir(destination)) &&
			filepath.Base(file.Path) == file.Proposed {
			continue
		}
		operations = append(operations, rename.Operation{
			From: file.Path, To: destination, Root: filepath.Clean(root),
			Provider: file.Candidate.Provider.Key(), ProviderID: file.Candidate.ID,
		})
	}
	return operations, skipped, nil
}

func (application *Application) canOrganize() bool {
	if application.busy {
		return false
	}
	operations, _, err := application.organizeOperations()
	// An error leaves the action available, so that it can be reported.
	return err != nil || len(operations) > 0 || application.profileOutdated()
}

// confirmOrganize shows every destination before anything moves, whether or not
// renames are confirmed.
func (application *Application) confirmOrganize() {
	if !application.canOrganize() {
		return
	}
	if application.renamer.HasPendingRecovery() {
		application.offerRecovery()
		return
	}
	if application.profileChanged() {
		return
	}
	operations, skipped, err := application.organizeOperations()
	if err == nil {
		err = application.renamer.Check(operations)
	}
	if err != nil {
		dialog.ShowError(err, application.window)
		return
	}

	summary := widget.NewLabel(fmt.Sprintf("Move %d file(s)? Existing files will never be overwritten.", len(operations)))
	if skipped > 0 {
		summary.SetText(summary.Text + fmt.Sprintf(
			"\n%d file(s) stay where they are: no library folder is set for their media type.", skipped))
	}
	destinations := container.NewScroll(widget.NewLabel(organizePreview(operations)))
	destinations.SetMinSize(fyne.NewSize(700, 320))
	preview := dialog.NewCustomConfirm(
		"Organize files", "Organize", "Cancel",
		container.NewBorder(summary, nil, nil, nil, destinations),
		func(confirmed bool) {
			if !confirmed {
				return
			}
			application.whenIdle(func() {
				application.applyOperations(operations, organizeWording)
			})
		},
		application.window,
	)
	preview.Show()
}

func organizePreview(operations []rename.Operation) string {
	moves := make([]string, len(operations))
	for index, operation := range operations {
		moves[index] = operation.From + "\n    → " + operation.To
	}
	return strings.Join(moves, "\n\n")
}
