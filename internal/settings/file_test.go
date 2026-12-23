package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func writePreferences(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenFileReadsSavedPreferences(t *testing.T) {
	path := writePreferences(t,
		`{"tmdb.token":"saved","tmdb.language":"fr-FR","behavior.scan_subfolders":false,"update.last_check":1700000000}`)
	store, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.TMDBToken, want.Language, want.ScanSubfolders = "saved", "fr-FR", false
	if got := store.Load(); got != want {
		t.Fatalf("Load() = %#v, want %#v", got, want)
	}
	if got := store.LastUpdateCheck().Unix(); got != 1700000000 {
		t.Fatalf("LastUpdateCheck() = %d", got)
	}
}

func TestOpenFileWithoutPreferencesUsesDefaults(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "missing")
	store, err := OpenFile(filepath.Join(directory, "preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Load(); got != Defaults() {
		t.Fatalf("Load() = %#v", got)
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("reading created the folder")
	}
}

// The window rewrites the file in place, so it can be read half-written.
// Falling back to the defaults would then name files wrongly.
func TestOpenFileRefusesDamagedPreferences(t *testing.T) {
	for _, content := range []string{"", `{"tmdb.token":"sec`} {
		if _, err := OpenFile(writePreferences(t, content)); err == nil {
			t.Errorf("OpenFile accepted %q", content)
		}
	}
}

func TestOpenFileNeverWrites(t *testing.T) {
	const content = `{"tmdb.token":"saved"}`
	path := writePreferences(t, content)
	store, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	options := store.Load()
	options.TMDBToken = "other"
	if err := store.Save(options); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != content {
		t.Fatalf("preferences file = %s", got)
	}
}
