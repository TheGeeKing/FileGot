package ui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func (t *profileTest) edit(change func(*settings.Settings)) {
	t.Helper()
	options := t.application.settings.Load()
	change(&options)
	if err := t.application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
}

// profileID returns the ID of the profile with this name.
func (t *profileTest) profileID(name string) string {
	t.Helper()
	list, err := t.profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range list {
		if profile.Name == name {
			return profile.ID
		}
	}
	t.Fatalf("no profile %q", name)
	return ""
}

// useTVmazeWithoutToken lists a TVmaze match next to a profile that needs the
// missing TMDB token.
func (t *profileTest) useTVmazeWithoutToken() {
	t.Helper()
	useTVmazeFixture(t.T, t.application)
	t.createWith("TMDB", func(*settings.Settings) {})
	t.edit(func(options *settings.Settings) { options.TVProvider, options.TMDBToken = media.ProviderTVmaze, "" })
	t.application.UseProfiles(t.profiles)
	t.application.files = []media.File{{
		Path: "Firefly.S01E02.mkv", Parsed: media.Parse("Firefly.S01E02.mkv"), Status: media.Ready, Proposed: "kept.mkv",
		Candidate: media.Candidate{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode, Title: "Firefly", Season: 1, Episode: 2},
	}}
}

func TestSwitchingKeepsMatchesThatCannotBeMadeAgain(t *testing.T) {
	test := newProfileTest(t)
	test.useTVmazeWithoutToken()
	test.open()
	test.selectProfile("TMDB")
	test.tap("Switch")
	if !shows(test.dialog(), "Token is required") {
		t.Error("the missing token is not mentioned")
	}
	if test.activeName() != "Default" {
		t.Error("switched to a profile that cannot match the files again")
	}
	test.wantProposed("kept.mkv")
}

func TestProfileSwitchedElsewhereKeepsMatchesThatCannotBeMadeAgain(t *testing.T) {
	test := newProfileTest(t)
	test.useTVmazeWithoutToken()
	if err := test.profiles.Switch(test.profileID("TMDB")); err != nil {
		t.Fatal(err)
	}
	if !test.application.profileChanged() {
		t.Fatal("the change was not noticed")
	}
	if !shows(test.mainDialog(), "Token is required") {
		t.Error("the missing token is not mentioned")
	}
	test.wantProposed("kept.mkv")
}

func TestSavingAnotherLanguageDoesNotTranslateTheMatches(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	french := func(options *settings.Settings) { options.Language = "fr-FR" }
	test.createWith("French", french)
	test.open()
	test.showTab("Providers")
	findObject(test.window().Content(), func(choice *widget.Select) bool {
		return choice.Selected == "en-US"
	}).SetSelected("fr-FR")
	test.tap("Save")
	test.wantProposed("Heat (1986).mkv")

	test.open()
	test.selectProfile("French")
	test.tap("Switch")
	if !shows(test.dialog(), "match the files again") {
		t.Fatal("English titles were taken for French ones")
	}
	test.accept()
	test.wantProposed("Heat Français (1986).mkv")
}

func TestSwitchingWarnsAboutMatchesMadeDuringThePrompt(t *testing.T) {
	test := newProfileTest(t)
	test.createWith("French", func(options *settings.Settings) { options.Language = "fr-FR" })
	test.open()
	test.showTab("Behavior")
	check := findObject(test.window().Content(), func(*widget.Check) bool { return true })
	check.SetChecked(!check.Checked)
	test.showTab("Profiles")
	test.selectProfile("French")
	test.tap("Switch")
	importTestEpisodes(t, test.application, 1, "Show", tmdb.Episode{SeasonNumber: 1, EpisodeNumber: 1, Name: "Pilot"})
	test.accept()
	if len(test.application.files) != 1 || test.activeName() != "Default" {
		t.Fatal("the imported episode was lost without a warning")
	}
	if !shows(test.dialog(), "match the files again") {
		t.Fatal("the new match is not mentioned")
	}
	test.accept()
	if test.activeName() != "French" {
		t.Fatal("did not switch once accepted")
	}
}

func TestSettingsReopenAfterTheRecoveryAnswer(t *testing.T) {
	test := newProfileTest(t)
	journal := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(journal, []byte(`{"version":3,"batches":[],"pending":{"batch_id":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	test.application.renamer = rename.NewManager(journal)
	test.create("Laptop")
	test.open()
	test.selectProfile("Laptop")
	test.tap("Switch")
	test.answerIn(test.mainDialog(), false)
	if test.window() == nil || !shows(test.window().Content(), "Active profile: Laptop") {
		t.Fatal("the settings stay closed after the answer")
	}
}

func TestActionsStayAvailableForNamesOfAnotherProfile(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	library := t.TempDir()
	test.edit(func(options *settings.Settings) { options.MovieLibrary = library })
	test.createWith("Compact", func(options *settings.Settings) {
		options.MoviePattern, options.EpisodePattern = settings.Preset(settings.PresetCompact)
	})
	// The file is in place under the names of the first profile.
	file := &test.application.files[0]
	file.Path, file.MetadataPending = filepath.Join(library, "Heat (1986)", file.Proposed), false
	if test.application.canRename() || test.application.canOrganize() {
		t.Fatal("nothing is left to do, but an action is available")
	}
	if err := test.profiles.Switch(test.profileID("Compact")); err != nil {
		t.Fatal(err)
	}
	if !test.application.canRename() || !test.application.canOrganize() {
		t.Error("the names of the new profile cannot be applied")
	}
	test.application.confirmRename()
	test.application.tasks.Wait()
	test.wantProposed("Heat.1986.mkv")
}

// A reviewed match that could not be refreshed still has its old titles.
func TestFailedRefreshOfAReviewedMatchIsNotUpToDate(t *testing.T) {
	test := newProfileTest(t)
	test.matchHeat()
	file := &test.application.files[0]
	file.Reviewed = file.Candidate.TitleID()
	test.createWith("French", func(options *settings.Settings) { options.Language = "fr-FR" })
	if err := test.profiles.Switch(test.profileID("French")); err != nil {
		t.Fatal(err)
	}
	broken := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(broken.Close)
	test.application.client = tmdb.NewWithHTTPClient("token", broken.URL, broken.Client())
	test.application.startMatch()
	test.application.tasks.Wait()
	test.wantProposed("Heat (1986).mkv")
	if !test.application.profileChanged() {
		t.Fatal("the English name counts as a French one")
	}
}
