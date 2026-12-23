package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// newProfiles returns the profiles of an installation that already has settings.
func newProfiles(t *testing.T) (*Profiles, *Store, Settings) {
	t.Helper()
	store := NewStore(newPreferences(t))
	value := Defaults()
	value.TMDBToken = "home-token"
	value.MoviePattern = "{title} home {year}"
	value.MovieLibrary = filepath.Join(t.TempDir(), "Movies")
	if err := store.Save(value); err != nil {
		t.Fatal(err)
	}
	return OpenProfiles(store, filepath.Join(t.TempDir(), "FileGot", "profiles.json"), ""), store, value
}

func newPreferences(t *testing.T) fyne.Preferences {
	t.Helper()
	app := test.NewApp()
	t.Cleanup(app.Quit)
	return app.Preferences()
}

func mustCreate(t *testing.T, profiles *Profiles, name string) Profile {
	t.Helper()
	profile, err := profiles.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func mustList(t *testing.T, profiles *Profiles) []Profile {
	t.Helper()
	list, err := profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func profileNames(t *testing.T, profiles *Profiles) string {
	t.Helper()
	var names []string
	for _, profile := range mustList(t, profiles) {
		names = append(names, profile.Name)
	}
	return strings.Join(names, ",")
}

func TestExistingSettingsAreTheFirstProfile(t *testing.T) {
	profiles, store, original := newProfiles(t)

	list := mustList(t, profiles)
	if len(list) != 1 || list[0].Name != "Default" || list[0].ID != profiles.ActiveID() {
		t.Fatalf("List() = %#v, active %q", list, profiles.ActiveID())
	}
	if got := store.Load(); got != original {
		t.Fatalf("the existing settings changed: %#v", got)
	}
	if _, err := os.Stat(profiles.path); !os.IsNotExist(err) {
		t.Fatalf("listing wrote a profile file: %v", err)
	}
}

func TestSwitchingKeepsTheSettingsOfEachProfile(t *testing.T) {
	profiles, store, home := newProfiles(t)
	checked := time.Unix(1700000000, 0)
	store.SetLastUpdateCheck(checked)
	first := profiles.ActiveID()

	laptop := mustCreate(t, profiles, "  Laptop ")
	if laptop.Name != "Laptop" || profiles.ActiveID() != first || store.Load() != home {
		t.Fatalf("creating %#v changed the active profile", laptop)
	}
	if err := profiles.Switch(laptop.ID); err != nil {
		t.Fatal(err)
	}
	if got := store.Load(); got != home || profiles.ActiveID() != laptop.ID {
		t.Fatalf("a new profile must start as a copy, got %#v", got)
	}
	portable := home
	portable.TMDBToken = "new-token"
	portable.MoviePattern = "{title}.laptop"
	portable.AutoMatch = false
	portable.EmbeddedMetadataFields.Genre = false
	if err := store.Save(portable); err != nil {
		t.Fatal(err)
	}

	// The token is shared: replacing it once is enough.
	home.TMDBToken = "new-token"
	for _, step := range []struct {
		id   string
		want Settings
	}{{first, home}, {laptop.ID, portable}, {first, home}} {
		if err := profiles.Switch(step.id); err != nil {
			t.Fatal(err)
		}
		if got := store.Load(); got != step.want {
			t.Fatalf("after switching to %s: %#v, want %#v", step.id, got, step.want)
		}
	}
	if value, err := profiles.Settings(laptop.ID); err != nil || value != portable {
		t.Fatalf("Settings() = %#v, %v; want %#v", value, err, portable)
	}
	if data, err := os.ReadFile(profiles.path); err != nil || strings.Contains(string(data), "token") {
		t.Fatalf("the profile file has the token: %s, %v", data, err)
	}
	if !store.LastUpdateCheck().Equal(checked) {
		t.Fatal("the update state must be shared by all profiles")
	}

	// Another start of the program, or the command line, sees the same state.
	reopened := OpenProfiles(NewStore(store.preferences), profiles.path, "")
	if reopened.ActiveID() != first || profileNames(t, reopened) != "Default,Laptop" {
		t.Fatalf("reopened: active %q, %#v", reopened.ActiveID(), mustList(t, reopened))
	}
}

func TestProfileNames(t *testing.T) {
	profiles, _, _ := newProfiles(t)
	laptop := mustCreate(t, profiles, "Laptop")
	// Names are never used as filenames, so these are ordinary.
	for _, name := range []string{"CON", `..\Office/1:*?`, "Médiathèque"} {
		mustCreate(t, profiles, name)
	}
	if entries, err := os.ReadDir(filepath.Dir(profiles.path)); err != nil || len(entries) != 2 {
		t.Fatalf("profile folder = %v, %v; want the profiles and their lock", entries, err)
	}
	for _, name := range []string{"", "  ", "laptop", "default", "a\nb", strings.Repeat("x", 65)} {
		if _, err := profiles.Create(name); err == nil {
			t.Errorf("Create(%q) succeeded", name)
		}
		if err := profiles.Rename(laptop.ID, name); err == nil && name != "laptop" {
			t.Errorf("Rename(%q) succeeded", name)
		}
	}
	if err := profiles.Rename(laptop.ID, "LAPTOP"); err != nil {
		t.Fatalf("changing the case of a name: %v", err)
	}
	if err := profiles.Rename(profiles.ActiveID(), "Home"); err != nil {
		t.Fatal(err)
	}
	if names := profileNames(t, profiles); !strings.HasPrefix(names, "Home,LAPTOP,") {
		t.Fatalf("names = %s", names)
	}
	if err := profiles.Rename("missing", "Other"); err == nil {
		t.Fatal("renaming an unknown profile succeeded")
	}
}

func TestDeletingAProfile(t *testing.T) {
	profiles, store, home := newProfiles(t)
	first := profiles.ActiveID()
	if err := profiles.Delete(first); err == nil {
		t.Fatal("the only profile was deleted")
	}
	laptop := mustCreate(t, profiles, "Laptop")
	if err := profiles.Delete(first); err == nil || !strings.Contains(err.Error(), "switch") {
		t.Fatalf("deleting the active profile: %v", err)
	}
	if err := profiles.Switch(laptop.ID); err != nil {
		t.Fatal(err)
	}
	if err := profiles.Delete(first); err != nil {
		t.Fatal(err)
	}
	if names := profileNames(t, profiles); names != "Laptop" || store.Load() != home {
		t.Fatalf("names = %s, settings = %#v", names, store.Load())
	}
	if err := profiles.Switch(first); err == nil {
		t.Fatal("switched to a deleted profile")
	}
}

// failingPreferences loses power before the settings of a switch are written.
type failingPreferences struct{ fyne.Preferences }

func (failingPreferences) WriteValues(func(map[string]any)) {}

func TestInterruptedSwitchLosesNothing(t *testing.T) {
	profiles, store, home := newProfiles(t)
	first := profiles.ActiveID()
	laptop := mustCreate(t, profiles, "Laptop")
	home.MoviePattern = "{title} changed"
	if err := store.Save(home); err != nil {
		t.Fatal(err)
	}

	interrupted := OpenProfiles(NewStore(failingPreferences{store.preferences.(fyne.Preferences)}), profiles.path, "")
	_ = interrupted.Switch(laptop.ID)

	reopened := OpenProfiles(store, profiles.path, "")
	if reopened.ActiveID() != first || store.Load() != home {
		t.Fatalf("active %q, settings %#v", reopened.ActiveID(), store.Load())
	}
	if names := profileNames(t, reopened); names != "Default,Laptop" {
		t.Fatalf("names = %s", names)
	}
}

func TestLostPreferencesAreRestoredFromTheActiveProfile(t *testing.T) {
	profiles, _, home := newProfiles(t)
	mustCreate(t, profiles, "Laptop")

	// Fyne does not replace its preferences file atomically.
	store := NewStore(newPreferences(t))
	reopened := OpenProfiles(store, profiles.path, "")
	home.TMDBToken = "" // it is only in the preferences
	if got := store.Load(); got != home || profileNames(t, reopened) != "Default,Laptop" {
		t.Fatalf("restored %#v, want %#v", got, home)
	}
}

func TestSettingsWithoutAProfileRecordAreNotOverwritten(t *testing.T) {
	profiles, _, home := newProfiles(t)
	mustCreate(t, profiles, "Laptop")

	store := NewStore(newPreferences(t))
	home.MoviePattern = "{title} newer"
	if err := store.Save(home); err != nil {
		t.Fatal(err)
	}
	OpenProfiles(store, profiles.path, "")
	if got := store.Load(); got != home {
		t.Fatalf("newer settings were replaced: %#v", got)
	}
}

func TestUnreadableProfileFileIsLeftAlone(t *testing.T) {
	for name, content := range map[string]string{
		"corrupt": `{"schema_version": 1, "profiles": [`,
		"newer":   `{"schema_version": 99, "profiles": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			profiles, store, home := newProfiles(t)
			laptop := mustCreate(t, profiles, "Laptop")
			if err := os.WriteFile(profiles.path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			profiles = OpenProfiles(store, profiles.path, "")
			if _, err := profiles.List(); err == nil {
				t.Fatal("List() reported no error")
			}
			if _, err := profiles.Create("Other"); err == nil {
				t.Fatal("Create() replaced the file")
			}
			if err := profiles.Switch(laptop.ID); err == nil {
				t.Fatal("Switch() succeeded")
			}
			if data, err := os.ReadFile(profiles.path); err != nil || string(data) != content {
				t.Fatalf("file = %q, %v", data, err)
			}
			if got := store.Load(); got != home {
				t.Fatalf("active settings changed: %#v", got)
			}
		})
	}
}

func TestMissingProfileFileKeepsTheActiveSettings(t *testing.T) {
	profiles, store, home := newProfiles(t)
	laptop := mustCreate(t, profiles, "Laptop")
	if err := profiles.Switch(laptop.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(profiles.path); err != nil {
		t.Fatal(err)
	}
	list := mustList(t, profiles)
	if len(list) != 1 || list[0].ID != laptop.ID || store.Load() != home {
		t.Fatalf("List() = %#v", list)
	}
}

// Fyne empties its preferences file before writing it, so a second window that
// starts in between sees no settings.
func TestPreferencesBeingWrittenAreNotRestored(t *testing.T) {
	profiles, _, home := newProfiles(t)
	mustCreate(t, profiles, "Laptop")
	home.MoviePattern = "{title} newer"
	complete, err := json.Marshal(captureSettings(home))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		time.Sleep(3 * preferencesRetryDelay)
		written <- os.WriteFile(file, complete, 0o600)
	}()
	store := NewStore(newPreferences(t))
	OpenProfiles(store, profiles.path, file)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if got := store.Load(); got != Defaults() {
		t.Fatalf("an old copy replaced the settings being written: %#v", got)
	}

	// A file that stays empty is lost.
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	OpenProfiles(store, profiles.path, file)
	if got := store.Load(); got.MoviePattern != "{title} home {year}" {
		t.Fatalf("lost settings were not restored: %#v", got)
	}
}

func TestSettingsOfANewerVersionAreKept(t *testing.T) {
	profiles, store, _ := newProfiles(t)
	first := profiles.ActiveID()
	laptop := mustCreate(t, profiles, "Laptop")
	data, err := os.ReadFile(profiles.path)
	if err != nil {
		t.Fatal(err)
	}
	newer := strings.ReplaceAll(string(data), `"naming.mode"`, `"naming.future": "kept", "naming.mode"`)
	if err := os.WriteFile(profiles.path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{laptop.ID, first} {
		if err := profiles.Switch(id); err != nil {
			t.Fatal(err)
		}
		if got := store.preferences.String("naming.future"); got != "kept" {
			t.Fatalf("the preferences have %q", got)
		}
	}
	if data, err = os.ReadFile(profiles.path); err != nil || strings.Count(string(data), `"naming.future": "kept"`) != 2 {
		t.Fatalf("the newer setting was lost: %s, %v", data, err)
	}
}

// Every FileGot window has its own Profiles for the same file.
func TestProfilesCreatedAtTheSameTimeAreAllKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "FileGot", "profiles.json")
	const windows = 8
	errs := make(chan error, windows)
	start := make(chan struct{})
	for number := range windows {
		profiles := OpenProfiles(NewStore(newPreferences(t)), path, "")
		go func() {
			<-start
			_, err := profiles.Create(fmt.Sprintf("Window %d", number))
			errs <- err
		}()
	}
	close(start)
	for range windows {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	list, err := OpenProfiles(NewStore(newPreferences(t)), path, "").List()
	if err != nil || len(list) != windows+1 {
		t.Fatalf("List() = %v, %v, want the first profile and %d more", list, err, windows)
	}
}
