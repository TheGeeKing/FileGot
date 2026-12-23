package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	xwidget "fyne.io/x/fyne/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/plan"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

// newTVmazeApplication selects TVmaze without a TMDB token. TVmaze knows
// Firefly, and TMDB fails the test if anything calls it.
func newTVmazeApplication(t *testing.T) *Application {
	t.Helper()
	application := newTestApplication(t)
	options := settings.Defaults()
	options.TVProvider = media.ProviderTVmaze
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	useTVmazeFixture(t, application)
	refusing := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		t.Errorf("TMDB received %s", request.URL.Path)
	}))
	t.Cleanup(refusing.Close)
	application.client = tmdb.NewWithHTTPClient("", refusing.URL, refusing.Client())
	application.window.Show()
	t.Cleanup(application.window.Close)
	return application
}

func useTVmazeFixture(t *testing.T, application *Application) {
	t.Helper()
	show := `{"id":180,"name":"Firefly","premiered":"2002-09-20"}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search/shows":
			_, _ = io.WriteString(writer, `[{"show":`+show+`}]`)
		case "/shows/180/akas":
			_, _ = io.WriteString(writer, `[{"name":"Lucciola"}]`)
		case "/shows/180":
			_, _ = io.WriteString(writer, show)
		case "/shows/180/episodes":
			_, _ = io.WriteString(writer, `[
				{"id":1,"name":"The Train Job","season":1,"number":1,"airdate":"2002-09-20"},
				{"id":2,"name":"Bushwhacked","season":1,"number":2,"airdate":"2002-09-27"}]`)
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	application.tvmaze = tvmaze.NewWithHTTPClient(server.URL, server.Client())
}

// overlaySelect returns the choice in the top dialog that offers option.
func overlaySelect(t *testing.T, application *Application, option string) *widget.Select {
	t.Helper()
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		choice, ok := object.(*widget.Select)
		if !ok {
			continue
		}
		for _, offered := range choice.Options {
			if strings.HasPrefix(offered, option) {
				return choice
			}
		}
	}
	t.Fatalf("no choice offers %q", option)
	return nil
}

func TestAddedFilesMatchWithTVmazeWithoutAToken(t *testing.T) {
	application := newTVmazeApplication(t)
	path := filepath.Join(t.TempDir(), "Firefly.S01E02.mkv")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application.addPaths([]string{path})
	application.tasks.Wait()
	if got := application.files[0]; got.Status != media.Ready || got.Proposed != "Firefly - S01E02 - Bushwhacked.mkv" ||
		got.Candidate.Provider != media.ProviderTVmaze {
		t.Errorf("file = %s %q (%s), status %q", got.Status, got.Proposed, got.Message, application.status.Text)
	}
}

func TestImportShowUsesTheSelectedProvider(t *testing.T) {
	application := newTVmazeApplication(t)
	application.importShow()
	var title *xwidget.CompletionEntry
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		if entry, ok := object.(*xwidget.CompletionEntry); ok {
			title = entry
		}
	}
	if title == nil {
		t.Fatal("Import Show has no title entry")
	}
	importShowSearch(t, application, title, "firefly")

	overlaySelect(t, application, "All seasons").SetSelectedIndex(0)
	application.tasks.Wait()
	test.Tap(overlayButton(t, application, "Import"))

	if len(application.files) != 2 {
		t.Fatalf("imported %d episodes, want 2", len(application.files))
	}
	got := application.files[1]
	want := media.TitleID{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode}
	if got.Candidate.TitleID() != want || got.Proposed != "Firefly - S01E02 - Bushwhacked" || got.Candidate.EpisodeTMDBID != 0 {
		t.Errorf("expected episode = %q, %#v", got.Proposed, got.Candidate)
	}
}

func TestReviewCanSwitchProviderBeforeSearchingAgain(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	useTVmazeFixture(t, application)
	application.window.Resize(fyne.NewSize(1100, 650))
	application.files = []media.File{{
		Path: "Firefly.S01E02.mkv", Status: media.Review, Parsed: media.Parse("Firefly.S01E02.mkv"),
		Candidates: []media.Candidate{
			{ID: 1, Kind: media.Episode, Title: "Firefly"}, {ID: 2, Kind: media.Episode, Title: "Firefly"},
		},
	}}
	application.selected, application.selectedRows = 0, map[int]bool{0: true}
	application.reviewSelected()

	test.Tap(overlayButton(t, application, "Search Again"))
	provider := overlaySelect(t, application, "TVmaze")
	if size := provider.Size(); size.Width < provider.MinSize().Width || size.Height < provider.MinSize().Height {
		t.Errorf("the search is shown without room for it: %v", size)
	}
	provider.SetSelected("TVmaze")
	got := searchAndSelect(t, application)

	want := media.TitleID{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode}
	if got.Status != media.Ready || got.Candidate.TitleID() != want || got.Reviewed != want ||
		got.Proposed != "Firefly - S01E02 - Bushwhacked.mkv" {
		t.Errorf("reviewed file = %s %q (%s), %#v", got.Status, got.Proposed, got.Message, got.Reviewed)
	}
	if application.settings.Load().TVProvider != media.ProviderTMDB {
		t.Error("Review changed the saved provider")
	}
}

func TestReviewLooksUpAnIDOfTheChosenProvider(t *testing.T) {
	application := newTVmazeApplication(t)
	application.files = []media.File{{
		Path: "Unknown.S01E01.mkv", Status: media.Unmatched, Parsed: media.Parse("Unknown.S01E01.mkv"),
	}}
	application.selected, application.selectedRows = 0, map[int]bool{0: true}
	application.reviewSelected()
	reviewEntry(t, application, "TVmaze ID").SetText("180")
	if got := searchAndSelect(t, application); got.Proposed != "Firefly - S01E01 - The Train Job.mkv" {
		t.Errorf("reviewed file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
}

// The earlier results stay on offer, so they keep the numbers they were found with.
func TestReviewFailedSearchKeepsTheEpisodeOfEarlierResults(t *testing.T) {
	application := newTVmazeApplication(t)
	application.files = []media.File{{
		Path: "Firefly.S01E01.mkv", Status: media.Review, Parsed: media.Parse("Firefly.S01E01.mkv"),
		Candidates: []media.Candidate{{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode, Title: "Firefly"}},
	}}
	application.selected, application.selectedRows = 0, map[int]bool{0: true}
	application.reviewSelected()

	test.Tap(overlayButton(t, application, "Search Again"))
	reviewEntry(t, application, "Episode").SetText("2")
	reviewEntry(t, application, "TVmaze ID").SetText("999")
	test.Tap(overlayButton(t, application, "Search"))
	application.tasks.Wait()
	test.Tap(overlayButton(t, application, "Select"))
	application.tasks.Wait()

	if got := application.files[0]; got.Proposed != "Firefly - S01E01 - The Train Job.mkv" {
		t.Errorf("reviewed file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
}

func TestReviewAppliesToFilesNamedByAnAliasOfTheChoice(t *testing.T) {
	application := newTVmazeApplication(t)
	application.files = []media.File{localFile("a", "Unknown S01E01.mkv"), localFile("a", "Lucciola S01E02.mkv")}
	for index := range application.files {
		file := &application.files[index]
		file.Parsed, file.Status = media.Parse(file.Path), media.Unmatched
	}
	application.selected, application.selectedRows = 0, map[int]bool{0: true}
	application.reviewSelected()
	if got := searchAndSelect(t, application); got.Proposed != "Firefly - S01E01 - The Train Job.mkv" {
		t.Errorf("reviewed file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
	if got := application.files[1]; got.Proposed != "Firefly - S01E02 - Bushwhacked.mkv" {
		t.Errorf("related file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
}

func importFrom(t *testing.T, application *Application, provider media.Provider, name string, episodes int) {
	t.Helper()
	var list []tmdb.Episode
	for number := range episodes {
		list = append(list, tmdb.Episode{
			ID: number + 1, Name: fmt.Sprintf("Part %d", number+1), SeasonNumber: 1, EpisodeNumber: number + 1,
		})
	}
	show := tmdb.Show{Provider: provider, ID: 180, Name: name, FirstAirDate: "2002-09-20"}
	if _, err := application.importEpisodes(show, list); err != nil {
		t.Fatal(err)
	}
}

func TestExpectedEpisodesOfTwoProvidersAreNotDuplicates(t *testing.T) {
	application := newTestApplication(t)
	importFrom(t, application, media.ProviderTMDB, "First", 2)
	importFrom(t, application, media.ProviderTVmaze, "Second", 2)
	importFrom(t, application, media.ProviderTVmaze, "Second", 2)
	if len(application.files) != 4 {
		t.Fatalf("list has %d expected episodes, want 2 for each provider", len(application.files))
	}
}

func TestAlignmentStaysWithinOneProvider(t *testing.T) {
	application := newTestApplication(t)
	importFrom(t, application, media.ProviderTMDB, "First", 2)
	importFrom(t, application, media.ProviderTVmaze, "Second", 2)
	application.files = append(application.files,
		localFile("a", "Other S05E01.mkv"), localFile("a", "Other S05E02.mkv"))
	if err := application.alignExpectedEpisodes([]int{4, 5}, 2); err != nil {
		t.Fatal(err)
	}
	for _, file := range application.files {
		if file.IsEpisodePairing() != (file.Candidate.Provider == media.ProviderTVmaze) {
			t.Errorf("%s: paired = %t with %s", file.Path, file.IsEpisodePairing(), file.Candidate.Provider.Label())
		}
	}
}

func TestPairingComparesTitlesAcrossProviders(t *testing.T) {
	for _, tt := range []struct {
		name  string
		match media.Candidate
		want  bool
	}{
		{"same ID, other show", media.Candidate{ID: 180, Title: "Another"}, false},
		{"other ID, same show", media.Candidate{ID: 7, Title: "Firefly", SeriesYear: 2002}, true},
		{"same title, other year", media.Candidate{ID: 180, Title: "Firefly", SeriesYear: 1990}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			application := newTestApplication(t)
			local := localFile("a", "S01E01.mkv")
			local.Parsed = media.Parsed{Kind: media.Episode, Season: 1, Episode: 1}
			local.Candidate, local.Status = tt.match, media.Ready
			local.Candidate.Kind = media.Episode
			application.files = []media.File{local}
			importFrom(t, application, media.ProviderTVmaze, "Firefly", 1)
			if got := application.files[0].IsEpisodePairing(); got != tt.want {
				t.Errorf("paired = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestImportRefusesATMDBPatternForTVmaze(t *testing.T) {
	application := newTVmazeApplication(t)
	options := application.settings.Load()
	options.EpisodePattern = "{series} {episode} [tmdb-{tmdb_id}]"
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	_, err := application.importEpisodes(
		tmdb.Show{Provider: media.ProviderTVmaze, ID: 180, Name: "Firefly"},
		[]tmdb.Episode{{Name: "One", SeasonNumber: 1, EpisodeNumber: 1}},
	)
	if err == nil || !strings.Contains(err.Error(), "{tmdb_id} is only available for TMDB") || len(application.files) != 0 {
		t.Errorf("import error = %v, %d rows", err, len(application.files))
	}
}

func TestTVmazeIDsAreNotWrittenAsTMDBIDs(t *testing.T) {
	application := newTestApplication(t)
	importFrom(t, application, media.ProviderTVmaze, "Firefly", 1)
	if values := plan.EmbeddedMetadata(application.files[0], metadata.AllWriteFields()); values.TMDBID != 0 {
		t.Errorf("embedded TMDB ID = %d from a TVmaze episode", values.TMDBID)
	}
}

func TestTVmazeMatchClearsWhatOnlyTMDBHas(t *testing.T) {
	want := metadata.WriteFields{
		OriginalTitle: true, LawRating: true, Directors: true, Writers: true, Actors: true, TMDBID: true,
	}
	for provider, want := range map[media.Provider]metadata.WriteFields{
		media.ProviderTVmaze: want, media.ProviderTMDB: {},
	} {
		file := media.File{Candidate: media.Candidate{Provider: provider, ID: 180, Kind: media.Episode, Title: "Firefly"}}
		if got := plan.EmbeddedMetadata(file, metadata.AllWriteFields()).Cleared; got != want {
			t.Errorf("%s clears %+v, want %+v", provider.Label(), got, want)
		}
	}
}

func TestOperationsRecordTheProvider(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.TVLibrary = t.TempDir()
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{{
		Path: filepath.Join(t.TempDir(), "a.mkv"), Proposed: "b.mkv", Status: media.Ready,
		Candidate: media.Candidate{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode, Title: "Firefly", Episode: 1},
	}}
	organized, _, err := application.organizeOperations()
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range append(application.renameOperations(), organized...) {
		if operation.Provider != "tvmaze" || operation.ProviderID != 180 {
			t.Errorf("operation = %#v, want tvmaze 180", operation)
		}
	}
}

func TestPosterURL(t *testing.T) {
	for path, want := range map[string]string{
		"/a.jpg":                            "https://image.tmdb.org/t/p/w154/a.jpg",
		"https://static.tvmaze.com/m/1.jpg": "https://static.tvmaze.com/m/1.jpg",
	} {
		if got := posterURL(path); got != want {
			t.Errorf("posterURL(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestSettingsSelectTheTVProvider(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := settings.NewStore(app.Preferences())
	ShowSettings(app, store, nil)
	windows := app.Driver().AllWindows()
	window := windows[len(windows)-1]
	var provider *widget.Select
	var save *widget.Button
	for _, object := range test.LaidOutObjects(window.Content()) {
		switch current := object.(type) {
		case *widget.Select:
			if len(current.Options) > 0 && current.Options[0] == "TMDB" {
				provider = current
			}
		case *widget.Button:
			if current.Text == "Save" {
				save = current
			}
		}
	}
	if provider == nil || provider.Selected != "TMDB" || !save.Disabled() {
		t.Fatalf("provider choice = %#v; want TMDB, which needs a token", provider)
	}
	provider.SetSelected("TVmaze")
	if save.Disabled() {
		t.Fatal("TVmaze cannot be saved without a TMDB token")
	}
	test.Tap(save)
	if got := store.Load().TVProvider; got != media.ProviderTVmaze {
		t.Errorf("saved provider = %s", got.Label())
	}
}

func TestAboutCreditsTVmaze(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	ShowAbout(application.app, application.window)
	links := map[string]bool{}
	text := ""
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		switch current := object.(type) {
		case *widget.Hyperlink:
			links[current.URL.String()] = true
		case *widget.Label:
			text += current.Text + "\n"
		}
	}
	for _, link := range []string{"https://www.tvmaze.com", "https://creativecommons.org/licenses/by-sa/4.0/"} {
		if !links[link] {
			t.Errorf("About has no link to %s", link)
		}
	}
	if !strings.Contains(text, "TVmaze") || !strings.Contains(text, "CC BY-SA 4.0") {
		t.Errorf("About does not credit TVmaze: %q", text)
	}
}

// importShowSearch searches for query in Import Show and picks the first show,
// which loads its seasons.
func importShowSearch(t *testing.T, application *Application, title *xwidget.CompletionEntry, query string) {
	t.Helper()
	title.Text = query // without the search that waits for a pause in typing
	title.OnSubmitted(query)
	application.tasks.Wait()
	if len(title.Options) == 0 {
		t.Fatal("Import Show found nothing")
	}
	title.SetText(title.Options[0])
	application.tasks.Wait()
}
