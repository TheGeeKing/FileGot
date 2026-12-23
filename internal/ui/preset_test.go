package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/settings"
)

// TestNamingPresetFilesInSettings drives the settings window and the real file
// dialogs: export, import, a refused import, then Save.
func TestNamingPresetFilesInSettings(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := settings.NewStore(app.Preferences())
	original := settings.Defaults()
	original.TMDBToken = "token"
	if err := store.Save(original); err != nil {
		t.Fatal(err)
	}
	saved := false
	ShowSettings(app, store, func() { saved = true })
	windows := app.Driver().AllWindows()
	window := windows[len(windows)-1]
	for _, object := range test.LaidOutObjects(window.Content()) {
		if tabs, ok := object.(*container.AppTabs); ok && tabs.Items[0].Text == "Providers" {
			tabs.SelectIndex(2)
		}
	}

	directory := t.TempDir()
	path := filepath.Join(directory, namingPresetFileName)
	tapButton := func(text string) {
		t.Helper()
		// The file dialogs open in the last used folder.
		app.Preferences().SetString("fyne:fileDialogLastFolder", storage.NewFileURI(directory).String())
		for _, object := range test.LaidOutObjects(window.Content()) {
			if button, ok := object.(*widget.Button); ok && button.Text == text {
				test.Tap(button)
				return
			}
		}
		t.Fatalf("no button %q", text)
	}
	showsLabel := func(text string) bool {
		for _, object := range test.LaidOutObjects(window.Content()) {
			if label, ok := object.(*widget.Label); ok && strings.Contains(label.Text, text) {
				return true
			}
		}
		return false
	}
	importFile := func(preset string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(preset), 0o600); err != nil {
			t.Fatal(err)
		}
		tapButton("Import Preset…")
		// The file is listed after the parent folder.
		var file fyne.Tappable
		for _, object := range test.LaidOutObjects(window.Canvas().Overlays().Top()) {
			if fmt.Sprintf("%T", object) == "*dialog.fileDialogItem" {
				file = object.(fyne.Tappable)
			}
		}
		if file == nil {
			t.Fatal("the dialog lists no file")
		}
		file.Tapped(&fyne.PointEvent{})
		confirmDialog(t, &Application{window: window})
	}

	tapButton("Export Preset…")
	confirmDialog(t, &Application{window: window})
	exported, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	preset, err := settings.ReadNamingPreset(exported)
	_ = exported.Close()
	if err != nil || preset != original.NamingPreset() {
		t.Fatalf("exported preset = %#v, %v", preset, err)
	}

	imported := settings.Defaults()
	imported.NamingMode = settings.NamingAdvanced
	imported.MoviePattern = "{title}"
	imported.EpisodePattern = "{series} {episode}"
	imported.MovieTemplate = "{n} [{y}]"
	imported.EpisodeTemplate = "{n} {s00e00}"
	imported.PreferOriginalTitle = true
	data, err := imported.NamingPreset().Encode()
	if err != nil {
		t.Fatal(err)
	}
	importFile(string(data))
	if !showsLabel("Movie: Dune Part Two [2024].mkv") || !showsLabel("Preset imported") {
		t.Fatal("the import did not refresh the preview and status")
	}
	if got := store.Load(); got != original {
		t.Fatalf("the import was stored before Save: %#v", got)
	}

	importFile("{")
	if window.Canvas().Overlays().Top() == nil {
		t.Fatal("a broken file was refused without an error")
	}
	if !showsLabel("Movie: Dune Part Two [2024].mkv") || showsLabel("Preset imported") {
		t.Fatal("a broken file changed the preview or kept the success status")
	}

	tapButton("Save")
	want := imported
	want.TMDBToken = original.TMDBToken
	if got := store.Load(); !saved || got != want {
		t.Fatalf("saved = %t, settings = %#v, want %#v", saved, got, want)
	}
}
