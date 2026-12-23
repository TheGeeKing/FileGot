package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

// profileTest drives the Profiles tab of the settings window.
type profileTest struct {
	*testing.T
	application *Application
	profiles    *settings.Profiles
	path        string
}

func newProfileTest(t *testing.T) *profileTest {
	t.Helper()
	application := newTestApplication(t)
	path := filepath.Join(t.TempDir(), "profiles.json")
	profiles := settings.OpenProfiles(application.settings, path, "")
	application.UseProfiles(profiles)
	return &profileTest{T: t, application: application, profiles: profiles, path: path}
}

// window returns the open settings window, or nil.
func (t *profileTest) window() fyne.Window {
	var found fyne.Window
	for _, window := range t.application.app.Driver().AllWindows() {
		if window.Title() == "FileGot Settings" {
			found = window
		}
	}
	return found
}

func (t *profileTest) open() {
	t.Helper()
	t.application.openSettings(false)
	t.showTab("Profiles")
}

func (t *profileTest) showTab(name string) {
	t.Helper()
	for _, object := range test.LaidOutObjects(t.window().Content()) {
		if tabs, ok := object.(*container.AppTabs); ok && tabs.Items[0].Text == "Providers" {
			for _, item := range tabs.Items {
				if item.Text == name {
					tabs.Select(item)
					return
				}
			}
		}
	}
	t.Fatalf("no tab %q", name)
}

func findObject[T fyne.CanvasObject](root fyne.CanvasObject, matches func(T) bool) (found T) {
	for _, object := range test.LaidOutObjects(root) {
		if candidate, ok := object.(T); ok && object.Visible() && matches(candidate) {
			return candidate
		}
	}
	return found
}

func (t *profileTest) button(root fyne.CanvasObject, text string) *widget.Button {
	t.Helper()
	button := findObject(root, func(button *widget.Button) bool { return button.Text == text })
	if button == nil {
		t.Fatalf("no button %q", text)
	}
	return button
}

func (t *profileTest) tap(text string) {
	t.Helper()
	test.Tap(t.button(t.window().Content(), text))
	// The test driver does not run background updates on one thread.
	t.application.tasks.Wait()
}

func (t *profileTest) dialog() fyne.CanvasObject {
	t.Helper()
	overlay := t.window().Canvas().Overlays().Top()
	if overlay == nil {
		t.Fatal("no dialog is open in the settings window")
	}
	return overlay
}

// accept and dismiss answer the open dialog. Fyne translates its buttons.
func (t *profileTest) accept()  { t.Helper(); t.answer(true) }
func (t *profileTest) dismiss() { t.Helper(); t.answer(false) }

func (t *profileTest) answer(accept bool) {
	t.Helper()
	t.answerIn(t.dialog(), accept)
}

// mainDialog returns the dialog of the main window, or nil.
func (t *profileTest) mainDialog() fyne.CanvasObject {
	return t.application.window.Canvas().Overlays().Top()
}

func (t *profileTest) answerIn(dialog fyne.CanvasObject, accept bool) {
	t.Helper()
	button := findObject(dialog, func(button *widget.Button) bool {
		return button.Text != "" && (button.Importance == widget.HighImportance || button.Importance == widget.DangerImportance) == accept
	})
	if button == nil {
		t.Fatal("the dialog has no such button")
	}
	test.Tap(button)
	t.application.tasks.Wait()
}

func shows(root fyne.CanvasObject, text string) bool {
	return findObject(root, func(label *widget.Label) bool { return strings.Contains(label.Text, text) }) != nil
}

func (t *profileTest) selectProfile(name string) {
	t.Helper()
	choice := findObject(t.window().Content(), func(choice *widget.Select) bool { return slices.Contains(choice.Options, name) })
	if choice == nil {
		t.Fatalf("profile %q is not listed", name)
	}
	choice.SetSelected(name)
}

func (t *profileTest) enterName(name string) {
	t.Helper()
	findObject(t.dialog(), func(*widget.Entry) bool { return true }).SetText(name)
	t.accept()
}

func (t *profileTest) activeName() string {
	t.Helper()
	list, err := t.profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range list {
		if profile.ID == t.profiles.ActiveID() {
			return profile.Name
		}
	}
	return ""
}

func (t *profileTest) create(name string) settings.Profile {
	t.Helper()
	profile, err := t.profiles.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

// createWith adds a profile with other settings and leaves the active one as it was.
func (t *profileTest) createWith(name string, edit func(*settings.Settings)) {
	t.Helper()
	original := t.profiles.ActiveID()
	profile := t.create(name)
	if err := t.profiles.Switch(profile.ID); err != nil {
		t.Fatal(err)
	}
	options := t.application.settings.Load()
	edit(&options)
	if err := t.application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	if err := t.profiles.Switch(original); err != nil {
		t.Fatal(err)
	}
}

// matchHeat adds a file and matches it as Heat (1986).
func (t *profileTest) matchHeat() string {
	t.Helper()
	title := func(request *http.Request) string {
		if request.URL.Query().Get("language") == "fr-FR" {
			return "Heat Français"
		}
		return "Heat"
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search/movie":
			_, _ = fmt.Fprintf(writer, `{"results":[{"id":2,"title":%q,"original_title":"Heat","release_date":"1986-03-14"}]}`, title(request))
		case "/movie/2":
			_, _ = fmt.Fprintf(writer, `{"id":2,"title":%q,"original_title":"Heat","release_date":"1986-03-14"}`, title(request))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	t.application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	t.application.clientToken = "token"
	path := filepath.Join(t.TempDir(), "heat.1986.1080p.mkv")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.application.addPaths([]string{path})
	t.application.tasks.Wait()
	t.wantProposed("Heat (1986).mkv")
	return path
}

func (t *profileTest) wantProposed(name string) {
	t.Helper()
	if len(t.application.files) != 1 || t.application.files[0].Proposed != name {
		t.Fatalf("files = %#v, want the name %q", t.application.files, name)
	}
}

func TestNewProfileIsUsedAtOnceAndSwitchingRenamesMatches(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	importTestEpisodes(t, test.application, 1, "Show", tmdb.Episode{SeasonNumber: 1, EpisodeNumber: 1, Name: "Pilot"})
	wantNames := func(movie, episode string) {
		t.Helper()
		test.application.tasks.Wait()
		files := test.application.files
		if len(files) != 2 || files[0].Proposed != movie || !strings.HasPrefix(files[1].Proposed, episode) {
			t.Fatalf("files = %#v", files)
		}
	}

	test.open()
	test.tap("New…")
	test.enterName("Default")
	if !shows(test.dialog(), "already exists") {
		t.Fatal("a duplicate name was accepted")
	}
	test.dismiss()
	test.tap("New…")
	test.enterName("Laptop")
	if test.activeName() != "Laptop" || !shows(test.window().Content(), "Active profile: Laptop") {
		t.Fatalf("active profile = %q", test.activeName())
	}
	wantNames("Heat (1986).mkv", "Show - S01E01 - Pilot")

	// Save changes only the new profile.
	test.showTab("Naming")
	findObject(test.window().Content(), func(choice *widget.Select) bool {
		return slices.Contains(choice.Options, settings.PresetCompact)
	}).SetSelected(settings.PresetCompact)
	test.tap("Save")
	wantNames("Heat.1986.mkv", "Show.S01E01.Pilot")

	// Nothing is lost, so there is no question.
	test.open()
	test.selectProfile("Default")
	test.tap("Switch")
	wantNames("Heat (1986).mkv", "Show - S01E01 - Pilot")
	test.showTab("Naming")
	if !shows(test.window().Content(), "Movie: Dune Part Two (2024).mkv") {
		t.Fatal("the naming preview is not that of the active profile")
	}
	test.showTab("Profiles")
	test.selectProfile("Laptop")
	test.tap("Switch")
	wantNames("Heat.1986.mkv", "Show.S01E01.Pilot")
}

func TestSwitchingToOtherTitlesAsksAndMatchesAgain(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	importTestEpisodes(t, test.application, 1, "Show", tmdb.Episode{SeasonNumber: 1, EpisodeNumber: 1, Name: "Pilot"})
	test.createWith("French", func(options *settings.Settings) { options.Language = "fr-FR" })

	test.open()
	test.selectProfile("French")
	test.tap("Switch")
	if !shows(test.dialog(), "match") {
		t.Fatal("the prompt does not mention the matches")
	}
	test.dismiss()
	if test.activeName() != "Default" || len(test.application.files) != 2 ||
		test.application.files[0].Proposed != "Heat (1986).mkv" {
		t.Fatal("switched without confirmation")
	}
	test.tap("Switch")
	test.accept()
	test.application.tasks.Wait()
	if test.activeName() != "French" {
		t.Fatalf("active profile = %q", test.activeName())
	}
	test.wantProposed("Heat Français (1986).mkv")
}

func TestSwitchingToAnotherTVProviderMatchesAgain(t *testing.T) {
	test := newProfileTest(t)
	useTVmazeFixture(t, test.application)
	test.application.files = []media.File{{
		Path: "Firefly.S01E02.mkv", Parsed: media.Parse("Firefly.S01E02.mkv"), Status: media.Ready,
		Candidate: media.Candidate{ID: 1437, Kind: media.Episode, Title: "Firefly", Season: 1, Episode: 2, EpisodeTitle: "The Train Job"},
	}}
	test.createWith("TVmaze", func(options *settings.Settings) { options.TVProvider = media.ProviderTVmaze })

	test.open()
	test.selectProfile("TVmaze")
	test.tap("Switch")
	if !shows(test.dialog(), "TV provider") {
		t.Fatal("the prompt does not mention the TV provider")
	}
	test.accept()
	test.application.tasks.Wait()
	test.wantProposed("Firefly - S01E02 - Bushwhacked.mkv")
	if got := test.application.files[0].Candidate.Provider; got != media.ProviderTVmaze {
		t.Fatalf("provider = %q", got.Label())
	}
}

func TestMatchingAgainWaitsForPendingRecovery(t *testing.T) {
	for _, recover := range []bool{true, false} {
		t.Run(fmt.Sprintf("recover %t", recover), func(t *testing.T) {
			test := newProfileTest(t)
			test.matchHeat()
			test.createWith("French", func(options *settings.Settings) { options.Language = "fr-FR" })
			directory := t.TempDir()
			journal := filepath.Join(directory, "rename.json")
			staged, original := filepath.Join(directory, "filegot-1.tmp"), filepath.Join(directory, "old.mkv")
			if err := os.WriteFile(staged, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			content, err := json.Marshal(map[string]any{
				"version": 2, "state": "pending", "mode": "apply",
				"operations": []map[string]string{{"from": original, "temp": staged, "to": filepath.Join(directory, "new.mkv")}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(journal, content, 0o600); err != nil {
				t.Fatal(err)
			}
			test.application.renamer = rename.NewManager(journal)

			test.open()
			test.selectProfile("French")
			test.tap("Switch")
			test.accept()
			if test.mainDialog() == nil || !shows(test.mainDialog(), "interrupted rename") {
				t.Fatal("the recovery was not offered")
			}
			test.answerIn(test.mainDialog(), recover)
			test.wantProposed("Heat Français (1986).mkv")
			if test.application.renamer.HasPendingRecovery() == recover {
				t.Fatalf("pending recovery = %t", !recover)
			}
		})
	}
}

// Another window shares the preferences, so it can switch the profile too.
func TestFilesFollowAProfileSwitchedInAnotherWindow(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	library := t.TempDir()
	test.createWith("Compact", func(options *settings.Settings) {
		options.MoviePattern, options.EpisodePattern = settings.Preset(settings.PresetCompact)
		options.MovieLibrary = library
	})
	test.createWith("French", func(options *settings.Settings) { options.Language = "fr-FR" })
	list, err := test.profiles.List()
	if err != nil {
		t.Fatal(err)
	}

	for _, action := range []func(){
		test.application.confirmRename, test.application.confirmOrganize, test.application.writeMetadata,
	} {
		if err := test.profiles.Switch(list[1].ID); err != nil {
			t.Fatal(err)
		}
		test.application.files[0].MetadataPending = true
		action()
		test.application.tasks.Wait()
		if test.mainDialog() == nil || !shows(test.mainDialog(), "another window") {
			t.Fatal("the action used the names of the old profile")
		}
		test.answerIn(test.mainDialog(), false)
		test.wantProposed("Heat.1986.mkv")
		if err := test.profiles.Switch(list[0].ID); err != nil {
			t.Fatal(err)
		}
		if !test.application.profileChanged() {
			t.Fatal("the change back was not noticed")
		}
		test.application.tasks.Wait()
		test.answerIn(test.mainDialog(), false)
	}

	// Other titles need a new match, which asks first.
	if err := test.profiles.Switch(list[2].ID); err != nil {
		t.Fatal(err)
	}
	test.application.confirmRename()
	test.answerIn(test.mainDialog(), false)
	test.wantProposed("Heat (1986).mkv")
	test.application.confirmRename()
	test.answerIn(test.mainDialog(), true)
	test.wantProposed("Heat Français (1986).mkv")
	test.application.confirmRename()
	if test.mainDialog() == nil || !shows(test.mainDialog(), "Rename 1 file") {
		t.Fatal("the files are up to date, but cannot be renamed")
	}
}

func TestSwitchingComparesWithTheProfileOfTheFiles(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	french := func(options *settings.Settings) { options.Language = "fr-FR" }
	test.createWith("French", french)
	test.createWith("French too", french)
	list, err := test.profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	if err := test.profiles.Switch(list[1].ID); err != nil { // in another window
		t.Fatal(err)
	}
	test.open()
	test.selectProfile("French too")
	test.tap("Switch")
	test.accept()
	test.wantProposed("Heat Français (1986).mkv")
}

func TestTitlesDependOnProviderLanguageAndOriginalTitles(t *testing.T) {
	options := settings.Defaults()
	naming, language, original, provider := options, options, options, options
	naming.MoviePattern, naming.AutoMatch, naming.TMDBToken = "{title}", false, "other"
	language.Language = "fr-FR"
	original.PreferOriginalTitle = true
	provider.TVProvider = media.ProviderTVmaze
	if titlesDiffer(options, naming) || !titlesDiffer(options, language) || !titlesDiffer(options, original) ||
		!titlesDiffer(options, provider) {
		t.Fatal("wrong settings decide whether matches are kept")
	}
}

func TestSwitchingAsksBeforeDiscardingUnsavedChanges(t *testing.T) {
	test := newProfileTest(t)
	test.create("Laptop")
	edit := func() {
		test.showTab("Behavior")
		findObject(test.window().Content(), func(check *widget.Check) bool {
			return check.Text == "Confirm before renaming"
		}).SetChecked(false)
		test.showTab("Profiles")
	}
	test.open()
	edit()
	test.selectProfile("Laptop")
	test.tap("Switch")
	if !shows(test.dialog(), "Unsaved changes") {
		t.Fatal("the prompt does not say what is lost")
	}
	test.accept()
	if test.activeName() != "Laptop" || !test.application.settings.Load().ConfirmRename {
		t.Fatal("did not switch, or kept unsaved changes")
	}
	test.application.tasks.Wait()

	// Declining for a new profile does not create it.
	edit()
	test.tap("New…")
	test.enterName("Other")
	test.dismiss()
	if list, err := test.profiles.List(); err != nil || len(list) != 2 || test.activeName() != "Laptop" {
		t.Fatalf("profiles = %#v, %v", list, err)
	}
}

func TestSwitchingIsRefusedDuringOtherWork(t *testing.T) {
	test := newProfileTest(t)
	test.createWith("Laptop", func(options *settings.Settings) { options.Language = "fr-FR" })
	test.open()
	test.selectProfile("Laptop")

	test.application.busy = true
	test.tap("New…")
	test.enterName("Other")
	if list, err := test.profiles.List(); err != nil || len(list) != 2 || !shows(test.dialog(), "current operation") {
		t.Fatalf("created a profile during an operation: %#v, %v", list, err)
	}
	test.dismiss()
	test.tap("Switch")
	if !shows(test.dialog(), "current operation") || test.activeName() != "Default" {
		t.Fatal("switched during an operation")
	}
	test.dismiss()
	test.application.busy = false

	// A review or import dialog works on the files that switching changes.
	open := dialog.NewInformation("Review", "", test.application.window)
	open.Show()
	test.tap("Switch")
	if !shows(test.dialog(), "main window") || test.activeName() != "Default" {
		t.Fatal("switched under an open dialog")
	}
	test.dismiss()
	open.Hide()

	// An operation may start while the prompt is open.
	test.application.files = []media.File{{Path: "movie.mkv", Candidate: media.Candidate{ID: 1}, Status: media.Ready}}
	test.tap("Switch")
	test.application.busy = true
	test.accept()
	if test.activeName() != "Default" || test.application.files[0].Candidate.ID != 1 {
		t.Fatal("switched during an operation that started after the prompt")
	}
	test.application.busy = false
}

func TestOutdatedSettingsWindowCannotOverwriteAnotherProfile(t *testing.T) {
	test := newProfileTest(t)
	laptop := test.create("Laptop")
	test.open()
	if err := test.profiles.Switch(laptop.ID); err != nil {
		t.Fatal(err)
	}
	changed := test.application.settings.Load()
	changed.MoviePattern = "{title} laptop"
	if err := test.application.settings.Save(changed); err != nil {
		t.Fatal(err)
	}
	test.tap("Save")
	if got := test.application.settings.Load(); got != changed {
		t.Fatalf("the window of another profile was saved: %#v", got)
	}
	if !shows(test.window().Content(), "another profile") {
		t.Fatal("the refusal is not explained")
	}
}

func TestSwitchingKeepsHistoryAndOffersPendingRecovery(t *testing.T) {
	test := newProfileTest(t)
	directory := t.TempDir()
	journal := filepath.Join(directory, "history.json")
	test.application.renamer = rename.NewManager(journal)
	from, to := filepath.Join(directory, "a.mkv"), filepath.Join(directory, "b.mkv")
	if err := os.WriteFile(from, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := test.application.renamer.Apply([]rename.Operation{{From: from, To: to}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	test.create("Laptop")
	test.open()
	test.selectProfile("Laptop")
	test.tap("Switch")
	if after, err := os.ReadFile(journal); err != nil || string(after) != string(before) {
		t.Fatalf("switching changed the history: %s, %v", after, err)
	}
	if menu, err := test.application.historyMenu(); err != nil || len(menu.Items) != 1 {
		t.Fatalf("history = %#v, %v", menu, err)
	}

	pending, err := json.Marshal(map[string]any{
		"version": 3, "batches": []any{}, "pending": map[string]any{"batch_id": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, pending, 0o600); err != nil {
		t.Fatal(err)
	}
	test.selectProfile("Default")
	test.tap("Switch")
	if test.activeName() != "Default" {
		t.Fatal("did not switch")
	}
	overlay := test.application.window.Canvas().Overlays().Top()
	if overlay == nil || !shows(overlay, "interrupted rename") {
		t.Fatal("the pending recovery was not offered after switching")
	}
}

func TestRenamingAndDeletingProfilesFromSettings(t *testing.T) {
	test := newProfileTest(t)
	test.create("Laptop")
	test.open()
	if !test.button(test.window().Content(), "Delete").Disabled() ||
		!test.button(test.window().Content(), "Switch").Disabled() {
		t.Fatal("the active profile can be deleted or switched to")
	}
	test.tap("Rename…")
	test.enterName("Laptop")
	if !shows(test.dialog(), "already exists") {
		t.Fatal("a duplicate name was accepted")
	}
	test.dismiss()
	test.tap("Rename…")
	test.enterName("Home")
	if !shows(test.window().Content(), "Active profile: Home") {
		t.Fatal("the new name is not shown")
	}
	test.selectProfile("Laptop")
	test.tap("Delete")
	test.dismiss()
	test.selectProfile("Laptop")
	test.tap("Delete")
	test.accept()
	if list, err := test.profiles.List(); err != nil || len(list) != 1 || list[0].Name != "Home" {
		t.Fatalf("profiles = %#v, %v", list, err)
	}
}

func TestProfileFilesFromSettings(t *testing.T) {
	source := newProfileTest(t)
	options := source.application.settings.Load()
	options.TMDBToken = "secret-credential"
	options.MoviePattern = "{title} [{year}]"
	if err := source.application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	path := filepath.Join(directory, profileFileName)
	inDirectory := func(test *profileTest) {
		test.application.app.Preferences().SetString("fyne:fileDialogLastFolder", storage.NewFileURI(directory).String())
	}
	export := func() string {
		t.Helper()
		inDirectory(source)
		source.open()
		source.tap("Export…")
		source.accept()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		source.window().Close()
		return string(data)
	}
	document := export()
	if strings.Contains(document, "secret-credential") {
		t.Fatal("the export has the token")
	}

	target := newProfileTest(t)
	importFile := func(document string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
			t.Fatal(err)
		}
		inDirectory(target)
		target.tap("Import…")
		var file fyne.Tappable
		for _, object := range test.LaidOutObjects(target.dialog()) {
			if fmt.Sprintf("%T", object) == "*dialog.fileDialogItem" {
				file = object.(fyne.Tappable)
			}
		}
		if file == nil {
			t.Fatal("the dialog lists no file")
		}
		file.Tapped(&fyne.PointEvent{})
		target.accept()
	}
	target.matchHeat()
	before := target.application.settings.Load()
	target.open()
	importFile(document[:len(document)/2])
	if !shows(target.dialog(), "JSON") {
		t.Fatal("a corrupt file was refused without an explanation")
	}
	target.dismiss()
	if list, err := target.profiles.List(); err != nil || len(list) != 1 || target.application.settings.Load() != before {
		t.Fatalf("a corrupt file changed the profiles: %#v, %v", list, err)
	}

	importFile(document)
	target.tap("Switch")
	target.application.tasks.Wait()
	target.wantProposed("Heat [1986].mkv")
	target.application.startMatch()
	target.application.tasks.Wait()
	target.wantProposed("Heat [1986].mkv")

	// The file could come from someone else: its program needs consent.
	program := filepath.Join(t.TempDir(), "MediaInfo.exe")
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(program)
	if err != nil {
		t.Fatal(err)
	}
	withProgram := strings.Replace(document, `"mediainfo.executable": ""`, `"mediainfo.executable": `+string(quoted), 1)
	runs := func() string {
		t.Helper()
		list, err := target.profiles.List()
		if err != nil {
			t.Fatal(err)
		}
		options, err := target.profiles.Settings(list[len(list)-1].ID)
		if err != nil {
			t.Fatal(err)
		}
		return options.MediaInfoExecutable
	}
	importFile(withProgram)
	if !shows(target.dialog(), program) {
		t.Fatal("the question does not name the program")
	}
	target.dismiss()
	if got := runs(); got != "" {
		t.Fatalf("a refused program is used: %q", got)
	}
	target.dismiss() // the note that it is not used
	importFile(withProgram)
	target.accept()
	if got := runs(); got != program {
		t.Fatalf("the accepted program is not used: %q", got)
	}
}
