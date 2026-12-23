package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func exportProfile(t *testing.T, profiles *Profiles, id string) string {
	t.Helper()
	data, err := profiles.Export(id)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func importProfile(t *testing.T, profiles *Profiles, document string, keepProgram bool) (Profile, []string) {
	t.Helper()
	imported, err := ReadProfile(strings.NewReader(document))
	if err != nil {
		t.Fatal(err)
	}
	profile, notes, err := profiles.Import(imported, keepProgram)
	if err != nil {
		t.Fatal(err)
	}
	return profile, notes
}

func importAndSwitch(t *testing.T, profiles *Profiles, document string) (Profile, string) {
	t.Helper()
	profile, notes := importProfile(t, profiles, document, false)
	if err := profiles.Switch(profile.ID); err != nil {
		t.Fatal(err)
	}
	return profile, strings.Join(notes, "\n")
}

// edited returns the document with its fields and settings changed.
func edited(t *testing.T, document string, edit func(document, settings map[string]any)) string {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(document), &fields); err != nil {
		t.Fatal(err)
	}
	edit(fields, fields["settings"].(map[string]any))
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExportLeavesCredentialsOut(t *testing.T) {
	profiles, store, home := newProfiles(t)
	laptop := mustCreate(t, profiles, "Laptop")
	for _, id := range []string{profiles.ActiveID(), laptop.ID} {
		document := exportProfile(t, profiles, id)
		if strings.Contains(document, "home-token") || strings.Contains(document, "tmdb.token") {
			t.Fatalf("the export has the token: %s", document)
		}
		if !strings.Contains(document, "{title} home {year}") {
			t.Fatalf("the export lacks the naming: %s", document)
		}
	}
	if store.Load() != home {
		t.Fatal("exporting changed the settings")
	}
	if _, err := profiles.Export("missing"); err == nil {
		t.Fatal("exported an unknown profile")
	}
}

// Every setting must be listed in profileKeys or credentialKeys: exports must
// not depend on guessing which new setting is a credential.
func TestEverySettingIsClassified(t *testing.T) {
	captured := captureSettings(Defaults())
	for key := range captured {
		if profileKeys[key] == credentialKeys[key] {
			t.Errorf("list %q in either profileKeys or credentialKeys", key)
		}
	}
	for key := range profileKeys {
		if _, ok := captured[key]; !ok {
			t.Errorf("profileKeys lists %q, which is not a setting", key)
		}
	}
	for _, key := range []string{"tmdb.token", "tvdb.auth", "tvdb.apiKey", "not.listed"} {
		if belongsToProfile(key) {
			t.Errorf("%q would be exported", key)
		}
	}
}

func TestImportRestoresAProfileOnAnotherMachine(t *testing.T) {
	source, store, home := newProfiles(t)
	home.TVLibrary = t.TempDir()
	home.MovieLibrary = t.TempDir()
	home.Language = "fr-FR"
	home.IncludeAdult = true
	home.TVProvider = media.ProviderTVmaze
	home.NamingMode = NamingAdvanced
	home.MovieTemplate = "{n} [{y}]"
	home.WriteEmbeddedMetadata = true
	home.EmbeddedMetadataFields.Actors = false
	if err := store.Save(home); err != nil {
		t.Fatal(err)
	}
	if err := source.Rename(source.ActiveID(), "Home"); err != nil {
		t.Fatal(err)
	}

	fresh := func() (*Profiles, *Store) {
		store := NewStore(newPreferences(t))
		return OpenProfiles(store, filepath.Join(t.TempDir(), "profiles.json"), ""), store
	}

	target, targetStore := fresh()
	profile, notes := importAndSwitch(t, target, exportProfile(t, source, source.ActiveID()))
	want := home
	want.TMDBToken = ""
	if got := targetStore.Load(); got != want || profile.Name != "Home" {
		t.Fatalf("imported %q: %#v, want %#v", profile.Name, got, want)
	}
	if notes != "" {
		t.Fatalf("notes = %q", notes)
	}

	// The token of the machine works with the imported profile.
	target, targetStore = fresh()
	want.TMDBToken = "target-token"
	existing := Defaults()
	existing.TMDBToken = want.TMDBToken
	if err := targetStore.Save(existing); err != nil {
		t.Fatal(err)
	}
	importAndSwitch(t, target, exportProfile(t, source, source.ActiveID()))
	if got := targetStore.Load(); got != want {
		t.Fatalf("with a token: %#v, want %#v", got, want)
	}
}

func TestImportAddsAnInactiveProfile(t *testing.T) {
	profiles, store, home := newProfiles(t)
	first := profiles.ActiveID()
	document := edited(t, exportProfile(t, profiles, first), func(document, settings map[string]any) {
		document["name"] = "default"
		settings["naming.movie"] = "{title} imported"
	})
	for range 2 {
		importProfile(t, profiles, "\xef\xbb\xbf"+document, false)
	}
	if names := profileNames(t, profiles); names != "Default,default (2),default (3)" {
		t.Fatalf("names = %s", names)
	}
	if profiles.ActiveID() != first || store.Load() != home {
		t.Fatal("importing changed the active profile")
	}
	// The shared credentials keep working.
	if err := profiles.Switch(mustList(t, profiles)[1].ID); err != nil {
		t.Fatal(err)
	}
	home.MoviePattern = "{title} imported"
	if got := store.Load(); got != home {
		t.Fatalf("imported settings = %#v", got)
	}
}

func TestImportAdaptsPathsOfAnotherMachine(t *testing.T) {
	profiles, store, _ := newProfiles(t)
	foreign, missing := `D:\Movies`, filepath.Join(t.TempDir(), "unplugged")
	if runtime.GOOS == "windows" {
		foreign = "/mnt/movies"
	}
	document := edited(t, exportProfile(t, profiles, profiles.ActiveID()), func(_, settings map[string]any) {
		settings["library.movie"] = foreign
		settings["library.tv"] = missing
		settings["mediainfo.executable"] = filepath.Join(missing, "MediaInfo.exe")
	})
	_, notes := importAndSwitch(t, profiles, document)
	got := store.Load()
	// A folder may only be unplugged, but a path of another system never works.
	if got.MovieLibrary != "" || got.TVLibrary != missing || got.MediaInfoExecutable != "" {
		t.Fatalf("paths = %q, %q, %q", got.MovieLibrary, got.TVLibrary, got.MediaInfoExecutable)
	}
	for _, text := range []string{foreign, missing, "MediaInfo.exe"} {
		if !strings.Contains(notes, text) {
			t.Errorf("notes do not mention %q: %s", text, notes)
		}
	}
	if err := store.Validate(got); err != nil {
		t.Fatalf("the imported profile cannot be used: %v", err)
	}
}

func TestImportMentionsNetworkLibraries(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("network paths are ordinary folders on this system")
	}
	profiles, store, _ := newProfiles(t)
	document := edited(t, exportProfile(t, profiles, profiles.ActiveID()), func(_, settings map[string]any) {
		settings["library.movie"] = `\\server.invalid\share\Movies`
		settings["library.tv"] = `\??\UNC\localhost\c$\Windows`
	})
	_, notes := importAndSwitch(t, profiles, document)
	got := store.Load()
	if got.MovieLibrary != `\\server.invalid\share\Movies` || got.TVLibrary != "" {
		t.Fatalf("libraries = %q, %q", got.MovieLibrary, got.TVLibrary)
	}
	if !strings.Contains(notes, `\\server.invalid\share\Movies is on the network`) ||
		!strings.Contains(notes, `\??\UNC\localhost\c$\Windows is not a folder`) {
		t.Fatalf("notes = %s", notes)
	}
}

// An imported file may come from someone else, and FileGot runs this program.
func TestImportRunsAProgramOnlyIfAccepted(t *testing.T) {
	profiles, store, _ := newProfiles(t)
	program := filepath.Join(t.TempDir(), "MediaInfo.exe")
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	source := exportProfile(t, profiles, profiles.ActiveID())
	t.Setenv("PATH", filepath.Dir(program))
	for _, test := range []struct{ configured, program string }{
		{"", ""},
		{program, program},
		{"MediaInfo.exe", program}, // the full path is what the user accepts
		{filepath.Join(t.TempDir(), "missing.exe"), ""},
		{`\\server\share\MediaInfo.exe`, ""},
		{`\??\UNC\localhost\c$\Windows\System32\cmd.exe`, ""},
		{`/??/UNC/localhost/c$/Windows/System32/cmd.exe`, ""},
		{`\\?\UNC\localhost\c$\Windows\System32\cmd.exe`, ""},
		{`\??\C:\Windows\System32\cmd.exe`, ""},
		{`C:cmd.exe`, ""},
	} {
		document := edited(t, source, func(_, settings map[string]any) {
			settings["library.movie"] = ""
			settings["mediainfo.executable"] = test.configured
		})
		imported, err := ReadProfile(strings.NewReader(document))
		if err != nil || imported.Program() != test.program {
			t.Fatalf("Program() of %q = %q, %v; want %q", test.configured, imported.Program(), err, test.program)
		}
		for keep, want := range map[bool]string{true: test.program, false: ""} {
			profile, notes := importProfile(t, profiles, document, keep)
			if err := profiles.Switch(profile.ID); err != nil {
				t.Fatal(err)
			}
			if got := store.Load().MediaInfoExecutable; got != want {
				t.Fatalf("%q with keep %t runs %q, want %q", test.configured, keep, got, want)
			}
			if cleared := test.configured != "" && want == ""; cleared != (len(notes) == 1) {
				t.Fatalf("%q with keep %t: notes = %q", test.configured, keep, notes)
			}
		}
	}
}

func TestRefusedImportChangesNothing(t *testing.T) {
	profiles, store, home := newProfiles(t)
	mustCreate(t, profiles, "Laptop")
	valid := exportProfile(t, profiles, profiles.ActiveID())
	change := func(edit func(document, settings map[string]any)) string { return edited(t, valid, edit) }
	before, err := os.ReadFile(profiles.path)
	if err != nil {
		t.Fatal(err)
	}
	naming, err := home.NamingPreset().Encode()
	if err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct{ document, want string }{
		"empty":         {"", "JSON"},
		"truncated":     {valid[:len(valid)/2], "JSON"},
		"list":          {"[]", "JSON"},
		"trailing data": {valid + "{}", "JSON"},
		"naming preset": {string(naming), "unknown field"},
		"newer version": {change(func(document, _ map[string]any) {
			document["schema_version"] = 2
			document["future"] = true
		}), "schema_version 2"},
		"no version":        {change(func(document, _ map[string]any) { delete(document, "schema_version") }), "schema_version"},
		"no name":           {change(func(document, _ map[string]any) { delete(document, "name") }), "name"},
		"bad name":          {change(func(document, _ map[string]any) { document["name"] = "a\nb" }), "name"},
		"no settings":       {change(func(document, _ map[string]any) { delete(document, "settings") }), "settings"},
		"unknown field":     {change(func(document, _ map[string]any) { document["extra"] = 1 }), "extra"},
		"unknown setting":   {change(func(_, settings map[string]any) { settings["extra"] = 1 }), "extra"},
		"active profile":    {change(func(_, settings map[string]any) { settings[activeProfileKey] = "x" }), activeProfileKey},
		"missing setting":   {change(func(_, settings map[string]any) { delete(settings, "naming.mode") }), "naming.mode"},
		"null setting":      {change(func(_, settings map[string]any) { settings["naming.mode"] = nil }), "naming.mode"},
		"wrong type":        {change(func(_, settings map[string]any) { settings["behavior.auto_match"] = "yes" }), "behavior.auto_match"},
		"token":             {change(func(_, settings map[string]any) { settings["tmdb.token"] = "home-token" }), "tmdb.token"},
		"bad pattern":       {change(func(_, settings map[string]any) { settings["naming.movie"] = "{nope}" }), "nope"},
		"inactive pattern":  {change(func(_, settings map[string]any) { settings["naming.advanced.movie"] = "{broken" }), "movie_template"},
		"folder in pattern": {change(func(_, settings map[string]any) { settings["naming.movie"] = "../{title}" }), "movie_pattern"},
		"bad language":      {change(func(_, settings map[string]any) { settings["tmdb.language"] = "english" }), "language"},
		"unknown specials":  {change(func(_, settings map[string]any) { settings["library.specials_folder"] = "Extras" }), "specials folder"},
		"unknown provider":  {change(func(_, settings map[string]any) { settings["tv.provider"] = "other" }), "other"},
		"duplicate":         {strings.Replace(valid, `"naming.mode"`, `"naming.movie": "{title}", "naming.mode"`, 1), "twice"},
		"too large":         {valid + strings.Repeat(" ", maxProfileSize), "larger"},
	} {
		t.Run(name, func(t *testing.T) {
			imported, err := ReadProfile(strings.NewReader(test.document))
			if err == nil {
				_, _, err = profiles.Import(imported, true)
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Import() = %v, want an error with %q", err, test.want)
			}
			if strings.Contains(err.Error(), "home-token") {
				t.Fatalf("the error shows the token: %v", err)
			}
			after, readErr := os.ReadFile(profiles.path)
			if readErr != nil || string(after) != string(before) || store.Load() != home {
				t.Fatalf("a refused import changed the profiles: %v", readErr)
			}
		})
	}
}

// A program name is looked up before the user accepts it, so the search must not
// contact the servers in PATH.
func TestImportedProgramIsNotSearchedOnServers(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows has such paths")
	}
	shared, local := t.TempDir(), t.TempDir()
	for _, folder := range []string{shared, local} {
		if err := os.WriteFile(filepath.Join(folder, "MediaInfo.exe"), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	share := `\\localhost\` + strings.Replace(shared, ":", "$", 1)
	if _, err := os.Stat(share); err != nil {
		t.Skipf("no administrative share: %v", err)
	}
	t.Setenv("PATH", share+string(os.PathListSeparator)+local)
	if got, want := findProgram("MediaInfo.exe"), filepath.Join(local, "MediaInfo.exe"); got != want {
		t.Fatalf("findProgram() = %q, want %q", got, want)
	}
}
