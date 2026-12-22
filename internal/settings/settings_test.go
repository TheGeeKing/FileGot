package settings

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestStoreRoundTrip(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)

	store := NewStore(app.Preferences())
	value := Defaults()
	value.TMDBToken = "token"
	value.Language = "fr-FR"
	value.MoviePattern = "{title}.{year}"
	value.MediaInfoExecutable = `C:\Tools\MediaInfo.exe`
	value.IncludeSpecials = false
	value.MovieLibrary = filepath.Join(t.TempDir(), "Movies")
	value.TVLibrary = filepath.Join(t.TempDir(), "TV")
	value.SpecialsFolder = "Specials"
	value.SortMatchedByStatus = true
	value.WriteEmbeddedMetadata = true
	value.SetFileDates = true
	value.SetCreationDate = true
	if err := store.Save(value); err != nil {
		t.Fatal(err)
	}

	got := store.Load()
	if got != value {
		t.Fatalf("Load() = %#v, want %#v", got, value)
	}
	if name := PresetName(got); name != PresetCustom {
		t.Fatalf("PresetName() = %q, want Custom", name)
	}
}

func TestValidation(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := NewStore(app.Preferences())

	value := Defaults()
	if err := store.Validate(value); err == nil {
		t.Fatal("empty token should fail validation")
	}
	value.TMDBToken = "token"
	value.TVLibrary = "relative/TV"
	if err := store.Validate(value); err == nil {
		t.Fatal("relative library folder should fail validation")
	}
	value.TVLibrary = ""
	value.Language = "english"
	if err := store.Validate(value); err == nil {
		t.Fatal("invalid locale should fail validation")
	}
}

func TestAdvancedNamingValidationAndRendering(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := NewStore(app.Preferences())

	value := Defaults()
	value.TMDBToken = "token"
	value.NamingMode = NamingAdvanced
	value.MovieTemplate = `{n}{" ($y)"}`
	value.EpisodeTemplate = `{n} - {s00e00}{" - $t"}`
	if err := store.Validate(value); err != nil {
		t.Fatal(err)
	}

	got, err := value.FormatName("movie.mkv", media.Candidate{
		Kind: media.Movie, Title: "Dune: Part Two", Year: 2024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Dune Part Two (2024).mkv"; got != want {
		t.Fatalf("FormatName() = %q, want %q", got, want)
	}

	value.MovieTemplate = `{n.unknown()}`
	if err := store.Validate(value); err == nil {
		t.Fatal("unsupported template action should fail validation")
	}
}

func TestSpecialsFolder(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := NewStore(app.Preferences())

	// Settings saved before the choice existed.
	app.Preferences().SetString("tmdb.token", "token")
	if got := store.Load().SpecialsFolder; got != "Season 00" {
		t.Fatalf("specials folder = %q, want Season 00", got)
	}

	value := store.Load()
	for _, folder := range []string{"Season 0", "Specials", "Season 00"} {
		value.SpecialsFolder = folder
		if err := store.Save(value); err != nil {
			t.Fatal(err)
		}
		if got := store.Load().SpecialsFolder; got != folder {
			t.Errorf("specials folder = %q, want %q", got, folder)
		}
	}
	for _, folder := range []string{"", "Extras", `..\Specials`} {
		value.SpecialsFolder = folder
		if err := store.Validate(value); err == nil {
			t.Errorf("specials folder %q should fail validation", folder)
		}
	}

	app.Preferences().SetString("library.specials_folder", `..\Extras`)
	if got := store.Load().SpecialsFolder; got != "Season 00" {
		t.Errorf("an unknown stored folder loads as %q, want Season 00", got)
	}
}
