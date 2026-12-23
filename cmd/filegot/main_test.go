package main

import (
	"os"
	"testing"

	"fyne.io/fyne/v2/app"

	"github.com/TheGeeKing/FileGot/internal/settings"
)

// The command line reads the preferences file without Fyne, so its idea of the
// location and format has to follow Fyne's.
func TestCommandLineReadsThePreferencesFyneWrites(t *testing.T) {
	// Not t.TempDir: Fyne keeps watching the folder, which Windows then refuses to remove.
	home, err := os.MkdirTemp("", "filegot-preferences")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}

	// Fyne writes the first change at once and gathers later ones.
	app.NewWithID(settings.AppID).Preferences().SetString("tmdb.token", "token")

	path, err := settings.PreferencesPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	store, err := settings.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Load().TMDBToken; got != "token" {
		t.Fatalf("token = %q", got)
	}
}
