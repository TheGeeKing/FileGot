package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/settings"
)

const namingPresetFileName = "filegot-naming.json"

// newNamingPresetButtons builds the preset file actions of the Naming tab.
// current returns the values shown in the settings window, and apply shows an
// imported preset there; it is saved with the window's Save button.
func newNamingPresetButtons(
	window fyne.Window,
	current func() settings.Settings,
	apply func(settings.NamingPreset),
) fyne.CanvasObject {
	status := widget.NewLabel("")
	status.Truncation = fyne.TextTruncateEllipsis

	importButton := widget.NewButton("Import Preset…", func() {
		status.SetText("")
		open := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
			if err != nil {
				dialog.ShowError(err, window)
				return
			}
			if reader == nil {
				return
			}
			defer reader.Close()
			preset, err := settings.ReadNamingPreset(reader)
			if err != nil {
				dialog.ShowError(err, window)
				return
			}
			apply(preset)
			status.SetText("Preset imported. Click Save to keep it.")
		}, window)
		open.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
		open.Show()
	})

	exportButton := widget.NewButton("Export Preset…", func() {
		status.SetText("")
		// Encode before asking for a file: choosing one truncates it.
		data, err := current().NamingPreset().Encode()
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		save := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			if err != nil {
				dialog.ShowError(err, window)
				return
			}
			if writer == nil {
				return
			}
			_, writeErr := writer.Write(data)
			closeErr := writer.Close()
			if writeErr == nil {
				writeErr = closeErr
			}
			if writeErr != nil {
				dialog.ShowError(fmt.Errorf("export naming preset: %w", writeErr), window)
				return
			}
			status.SetText("Preset exported.")
		}, window)
		save.SetFileName(namingPresetFileName)
		save.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
		save.Show()
	})

	helpButton := widget.NewButton("Preset File Format", func() {
		showNamingPresetHelp(window)
	})

	return container.NewBorder(nil, nil,
		container.NewHBox(importButton, exportButton, helpButton), nil, status)
}

func showNamingPresetHelp(window fyne.Window) {
	example, err := settings.Defaults().NamingPreset().Encode()
	if err != nil {
		dialog.ShowError(err, window)
		return
	}
	explanation := widget.NewLabel(
		"A preset is a JSON object with exactly these fields, all required. " +
			"naming_mode is \"Simple\" (uses the patterns) or \"Advanced\" (uses the templates). " +
			"All four patterns must be valid and must name files, not folders.",
	)
	explanation.Wrapping = fyne.TextWrapWord
	code := widget.NewLabel(string(example))
	code.TextStyle = fyne.TextStyle{Monospace: true}
	code.Selectable = true

	help := dialog.NewCustom("Preset File Format", "Close",
		container.NewBorder(explanation, nil, nil, nil, container.NewScroll(code)), window)
	help.Resize(fyne.NewSize(640, 400))
	help.Show()
}
