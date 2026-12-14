package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
)

const historyTimeFormat = "2006-01-02 15:04:05"

// showHistory opens the list of completed batches under the History button.
func (application *Application) showHistory() {
	if application.busy {
		return
	}
	// Until then the files are not where the history says.
	if application.renamer.HasPendingRecovery() {
		application.offerRecovery()
		return
	}
	menu, err := application.historyMenu()
	if err != nil {
		dialog.ShowError(err, application.window)
		return
	}
	button := application.historyButton
	position := fyne.CurrentApp().Driver().AbsolutePositionForObject(button)
	widget.ShowPopUpMenuAtPosition(menu, application.window.Canvas(), position.AddXY(0, button.Size().Height))
}

func (application *Application) historyMenu() (*fyne.Menu, error) {
	batches, err := application.renamer.History()
	if err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		empty := fyne.NewMenuItem("Nothing renamed or organized yet", nil)
		empty.Disabled = true
		return fyne.NewMenu("History", empty), nil
	}
	items := make([]*fyne.MenuItem, len(batches))
	for index, batch := range batches {
		items[index] = fyne.NewMenuItem(batchLabel(batch), func() { application.showBatch(batch.ID) })
	}
	return fyne.NewMenu("History", items...), nil
}

func batchLabel(batch rename.Batch) string {
	reverted := 0
	for _, file := range batch.Files {
		if file.RevertedAt != nil {
			reverted++
		}
	}
	label := fmt.Sprintf("%s — %d file(s)", batch.CompletedAt.Local().Format(historyTimeFormat), len(batch.Files))
	switch reverted {
	case 0:
		return label
	case len(batch.Files):
		return label + ", all reverted"
	default:
		return fmt.Sprintf("%s, %d reverted", label, reverted)
	}
}

func fileState(file rename.File) string {
	switch {
	case file.RevertedAt != nil:
		return "Reverted " + file.RevertedAt.Local().Format(historyTimeFormat)
	case file.Problem != "":
		return "Cannot revert: " + file.Problem
	default:
		return "Can be reverted"
	}
}

// moved reports whether the batch moved file to another folder.
func moved(file rename.File) bool {
	return pathKey(filepath.Dir(file.From)) != pathKey(filepath.Dir(file.To))
}

// fileFolders names the original folder of a file, and the one it was moved to.
func fileFolders(file rename.File) string {
	if moved(file) {
		return filepath.Dir(file.From) + " → " + filepath.Dir(file.To)
	}
	return filepath.Dir(file.From)
}

// showBatch lists the files of a batch and lets the user pick some to revert.
func (application *Application) showBatch(id string) {
	batch, err := application.renamer.Inspect(id)
	if err != nil {
		dialog.ShowError(err, application.window)
		return
	}
	var eligible []int
	unavailable := 0
	for index, file := range batch.Files {
		switch {
		case file.Eligible():
			eligible = append(eligible, index)
		case file.RevertedAt == nil:
			unavailable++
		}
	}

	selected := make(map[int]bool)
	var batchDialog *dialog.CustomDialog
	revert := func(files []int, skipped int) {
		application.confirmRevert(batchDialog, batch, files, skipped)
	}
	selection := func() []int {
		files := make([]int, 0, len(selected))
		for index := range selected {
			files = append(files, index)
		}
		slices.Sort(files)
		return files
	}
	revertSelected := widget.NewButton("Revert Selected", func() { revert(selection(), 0) })
	revertSelected.Disable()
	revertAll := widget.NewButton("Revert All", func() { revert(eligible, unavailable) })
	setEnabled(revertAll, len(eligible) > 0)

	list := widget.NewList(
		func() int { return len(batch.Files) },
		func() fyne.CanvasObject {
			names := widget.NewLabel("")
			names.Truncation = fyne.TextTruncateEllipsis
			state := widget.NewLabel("")
			state.Truncation = fyne.TextTruncateEllipsis
			return container.NewBorder(nil, nil, widget.NewCheck("", nil), nil, container.NewVBox(names, state))
		},
		func(row widget.ListItemID, object fyne.CanvasObject) {
			objects := object.(*fyne.Container).Objects
			labels := objects[0].(*fyne.Container).Objects
			check := objects[1].(*widget.Check)
			file := batch.Files[row]
			labels[0].(*widget.Label).SetText(filepath.Base(file.To) + " (was " + filepath.Base(file.From) + ")")
			labels[1].(*widget.Label).SetText(fileState(file) + " — " + fileFolders(file))
			// Rows are reused, so the handler of the previous file has to go first.
			check.OnChanged = nil
			check.SetChecked(selected[row])
			setCheckEnabled(check, file.Eligible())
			check.OnChanged = func(checked bool) {
				if checked {
					selected[row] = true
				} else {
					delete(selected, row)
				}
				setEnabled(revertSelected, len(selected) > 0)
			}
		},
	)

	batchDialog = dialog.NewCustomWithoutButtons(
		"Batch of "+batch.CompletedAt.Local().Format(historyTimeFormat), list, application.window,
	)
	batchDialog.SetButtons([]fyne.CanvasObject{
		widget.NewButton("Close", func() { batchDialog.Hide() }), revertSelected, revertAll,
	})
	batchDialog.Resize(fyne.NewSize(750, 450))
	batchDialog.Show()
}

func setCheckEnabled(check *widget.Check, enabled bool) {
	if enabled {
		check.Enable()
	} else {
		check.Disable()
	}
}

// confirmRevert asks before reverting files of batch. skipped counts the files
// that "Revert All" leaves out.
func (application *Application) confirmRevert(
	batchDialog dialog.Dialog, batch rename.Batch, files []int, skipped int,
) {
	message := fmt.Sprintf("Restore the original names of %d file(s)?", len(files))
	if slices.ContainsFunc(files, func(index int) bool { return moved(batch.Files[index]) }) {
		message = fmt.Sprintf("Move %d file(s) back to their original folders and names?", len(files))
	}
	if skipped > 0 {
		message += fmt.Sprintf("\n%d file(s) cannot be reverted and will be left as they are.", skipped)
	}
	dialog.ShowConfirm("Revert files", message, func(confirmed bool) {
		if !confirmed || application.busy {
			return
		}
		batchDialog.Hide()
		application.revertFiles(batch, files)
	}, application.window)
}

func (application *Application) revertFiles(batch rename.Batch, files []int) {
	application.busy = true
	application.setStatus("Reverting files…")
	application.updateButtons()
	application.tasks.Go(func() {
		err := application.renamer.Revert(batch.ID, files)
		fyne.Do(func() {
			application.busy = false
			defer application.runQueued()
			if err != nil {
				dialog.ShowError(err, application.window)
			}
			if err != nil && !errors.Is(err, rename.ErrDatesNotRestored) {
				application.setStatus("Revert failed.")
			} else {
				application.removeReverted(batch, files)
				status := fmt.Sprintf("Reverted %d file(s).", len(files))
				if err != nil {
					status += " Some file dates could not be restored."
				}
				application.setStatus(status)
			}
			application.refresh()
		})
	})
}

// removeReverted drops the rows of files that are no longer where they say.
func (application *Application) removeReverted(batch rename.Batch, files []int) {
	gone := make(map[string]bool, len(files))
	for _, index := range files {
		gone[pathKey(batch.Files[index].To)] = true
	}
	count := len(application.files)
	application.files = slices.DeleteFunc(application.files, func(file media.File) bool {
		return file.Path != "" && gone[pathKey(file.Path)]
	})
	if len(application.files) != count {
		application.clearSelection()
	}
}
