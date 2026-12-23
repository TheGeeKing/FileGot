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

func main() {
	if executable, err := os.Executable(); err == nil {
		update.Cleanup(executable)
	}

	a := app.NewWithID(settings.AppID)

	historyPath, err := settings.HistoryPath()
	if err != nil {
		log.Print(err)
		historyPath = filepath.Join("FileGot", "last-rename.json")
	}

	store := settings.NewStore(a.Preferences())
	renamer := rename.NewManager(historyPath)
	application := ui.New(a, store, renamer)
	application.UseProfiles(settings.OpenProfiles(store, filepath.Join(filepath.Dir(historyPath), "profiles.json"),
		filepath.Join(a.Storage().RootURI().Path(), "preferences.json")))
	application.Run()
}
