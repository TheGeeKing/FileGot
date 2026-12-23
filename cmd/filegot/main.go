package main

import (
	"log"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2/app"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/ui"
	"github.com/TheGeeKing/FileGot/internal/update"
)

const appID = "com.github.thegeeking.filegot"

func main() {
	if executable, err := os.Executable(); err == nil {
		update.Cleanup(executable)
	}

	a := app.NewWithID(appID)

	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Printf("resolve configuration directory: %v", err)
		configDir = "."
	}

	store := settings.NewStore(a.Preferences())
	renamer := rename.NewManager(filepath.Join(configDir, "FileGot", "last-rename.json"))
	application := ui.New(a, store, renamer)
	application.UseProfiles(settings.OpenProfiles(store, filepath.Join(configDir, "FileGot", "profiles.json"),
		filepath.Join(a.Storage().RootURI().Path(), "preferences.json")))
	application.Run()
}
