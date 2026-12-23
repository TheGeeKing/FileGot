package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

var (
	journey = tmdb.Episode{ID: 20, Name: "The Journey", SeasonNumber: 0, EpisodeNumber: 1}
	answers = tmdb.Episode{ID: 21, Name: "Answers", SeasonNumber: 0, EpisodeNumber: 2}
	pilot   = tmdb.Episode{ID: 30, Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1}
	tabula  = tmdb.Episode{ID: 31, Name: "Tabula Rasa", SeasonNumber: 1, EpisodeNumber: 2}
)

func TestImportShowPairsSpecials(t *testing.T) {
	for path, want := range map[string]string{
		"Lost.S00E01.mkv":                                "Lost - S00E01 - The Journey.mkv",
		"Lost.0x02.mkv":                                  "Lost - S00E02 - Answers.mkv",
		"Lost.Specials.S00E02.mkv":                       "Lost - S00E02 - Answers.mkv",
		"Lost - Special 1.mkv":                           "Lost - S00E01 - The Journey.mkv",
		filepath.Join("Lost", "Specials", "E01.mkv"):     "Lost - S00E01 - The Journey.mkv",
		filepath.Join("Lost", "Season 0", "02.mkv"):      "Lost - S00E02 - Answers.mkv",
		filepath.Join("Lost", "Specials", "l.0x01.mkv"):  "Lost - S00E01 - The Journey.mkv",
		filepath.Join("Lost", "Specials", "Answers.mkv"): "Lost - S00E02 - Answers.mkv",
		filepath.Join("Lost - Specials", "E01.mkv"):      "Lost - S00E01 - The Journey.mkv",
		// The leading number of a special never means a regular episode.
		filepath.Join("Lost", "Specials", "01 - Bonus.mkv"): "Lost - S00E01 - The Journey.mkv",
	} {
		t.Run(path, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{localFile(path)}

			importTestEpisodes(t, application, 42, "Lost", journey, answers, pilot, tabula)

			if len(application.files) != 4 {
				t.Fatalf("%d rows, want 4", len(application.files))
			}
			file := application.files[0]
			if !file.IsEpisodePairing() || file.Proposed != want || file.Status != media.Ready {
				t.Fatalf("file = %s %q (%s), want %q", file.Status, file.Proposed, file.Message, want)
			}
		})
	}
}

func TestSpecialsAreNotPairedWithRegularEpisodes(t *testing.T) {
	zero := tmdb.Episode{Name: "Recap", SeasonNumber: 0, EpisodeNumber: 0}
	for _, path := range []string{
		filepath.Join("Lost", "Specials", "01 - Bonus.mkv"),
		filepath.Join("Lost", "Specials", "01.mkv"),
		filepath.Join("Lost", "Specials", "E01.mkv"),
		filepath.Join("Lost", "Specials", "001 - Bonus.mkv"),
		filepath.Join("Lost", "Specials", "Making of the Pilot.mkv"),
		filepath.Join("Lost", "Specials", "Bonus.mkv"),
	} {
		t.Run(path, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{localFile(path)}

			importTestEpisodes(t, application, 42, "Lost", zero, pilot, tabula)

			if application.files[0].IsEpisodePairing() {
				t.Fatalf("paired with %q", application.files[0].Proposed)
			}
		})
	}
}

func TestUnnumberedSpecialDoesNotBlockARegularEpisode(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		localFile("Lost", "Season 1", "01-Something.mkv"),
		localFile("Lost", "Specials", "01-Bonus.mkv"),
	}

	importTestEpisodes(t, application, 42, "Lost", pilot, tabula)

	if !application.files[0].IsEpisodePairing() || application.files[1].IsEpisodePairing() {
		t.Fatalf("paired = %t and %t, want only the regular episode",
			application.files[0].IsEpisodePairing(), application.files[1].IsEpisodePairing())
	}
}

func TestSpecialWithoutANumberCanBePairedByHandAndUnpaired(t *testing.T) {
	application := newTestApplication(t)
	local := localFile("Lost", "Specials", "Bonus.mkv")
	application.files = []media.File{local}
	importTestEpisodes(t, application, 42, "Lost", journey, answers)

	if err := application.pairExpected(0, 2); err != nil {
		t.Fatal(err)
	}
	if file := application.files[0]; file.Proposed != "Lost - S00E02 - Answers.mkv" || file.Parsed.UnnumberedSpecial() {
		t.Fatalf("paired file = %#v", file)
	}
	if err := application.unpairExpected(0); err != nil {
		t.Fatal(err)
	}
	if !application.files[0].Parsed.UnnumberedSpecial() || len(application.files) != 3 {
		t.Fatalf("files = %#v", application.files)
	}
}

func TestReviewAsksForTheNumberOfASpecial(t *testing.T) {
	file := localFile("Show", "Specials", "Bonus.mkv")
	file.Status = media.Review
	application, requests := openManualReview(t, file)

	test.Tap(overlayButton(t, application, "Search"))
	application.tasks.Wait()
	if *requests != 0 || !dialogShows(application, "episode must be") {
		t.Fatalf("requests = %d, want none before an episode number is entered", *requests)
	}
	if season := reviewEntry(t, application, "Season").Text; season != "0" {
		t.Errorf("season = %q, want 0", season)
	}
	reviewEntry(t, application, "Episode").SetText("1")

	if got := searchAndSelect(t, application); got.Status != media.Ready || got.Proposed != "Show - S00E01 - Special.mkv" {
		t.Fatalf("file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
}

func TestOrganizeSpecialsAndRevert(t *testing.T) {
	for _, folder := range media.SpecialsFolders() {
		t.Run(folder, func(t *testing.T) {
			application, _, tvRoot := organizeFixture(t, false, true)
			options := application.settings.Load()
			options.SpecialsFolder = folder
			if err := application.settings.Save(options); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(filepath.Dir(tvRoot), "Lost.S00E01.mkv")
			if err := os.WriteFile(source, []byte("special"), 0o644); err != nil {
				t.Fatal(err)
			}
			application.files = []media.File{localFile(source)}
			if _, err := application.importEpisodes(
				tmdb.Show{ID: 42, Name: "Lost", FirstAirDate: "2004-09-22"}, []tmdb.Episode{journey},
			); err != nil {
				t.Fatal(err)
			}
			application.refresh()

			application.confirmOrganize()
			confirmDialog(t, application)
			application.tasks.Wait()

			destination := filepath.Join(tvRoot, "Lost (2004)", folder, "Lost - S00E01 - The Journey.mkv")
			if content, err := os.ReadFile(destination); err != nil || string(content) != "special" {
				t.Fatalf("destination = %q, %v", content, err)
			}
			assertRevertRestores(t, application, source)
			if left, err := os.ReadDir(tvRoot); err != nil || len(left) != 0 {
				t.Errorf("the library still holds %v, %v", left, err)
			}
		})
	}
}

func TestSpecialsFolderIsChosenInSettings(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := settings.NewStore(app.Preferences())
	value := settings.Defaults()
	value.TMDBToken, value.SpecialsFolder = "token", "Season 0"
	if err := store.Save(value); err != nil {
		t.Fatal(err)
	}
	open := func() (*widget.Select, func(string)) {
		t.Helper()
		ShowSettings(app, store, nil)
		windows := app.Driver().AllWindows()
		content := windows[len(windows)-1].Content()
		for _, object := range test.LaidOutObjects(content) {
			if tabs, ok := object.(*container.AppTabs); ok && tabs.Items[0].Text == "Providers" {
				tabs.SelectIndex(3)
			}
		}
		tap := func(text string) {
			t.Helper()
			for _, object := range test.LaidOutObjects(content) {
				if button, ok := object.(*widget.Button); ok && button.Text == text {
					test.Tap(button)
					return
				}
			}
			t.Fatalf("no button %q", text)
		}
		for _, object := range test.LaidOutObjects(content) {
			if choice, ok := object.(*widget.Select); ok && slices.Equal(choice.Options, media.SpecialsFolders()) {
				return choice, tap
			}
		}
		t.Fatal("the Library tab has no specials folder choice")
		return nil, nil
	}

	choice, tap := open()
	if choice.Selected != "Season 0" {
		t.Errorf("selected = %q, want the saved Season 0", choice.Selected)
	}
	choice.SetSelected("Specials")
	tap("Save")
	if got := store.Load().SpecialsFolder; got != "Specials" {
		t.Fatalf("saved %q, want Specials", got)
	}

	choice, tap = open()
	tap("Restore Defaults")
	if choice.Selected != media.DefaultSpecialsFolder {
		t.Errorf("restored %q, want %q", choice.Selected, media.DefaultSpecialsFolder)
	}
}

func TestRenamedSpecialCanBeReverted(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	source := filepath.Join(t.TempDir(), "Lost.0x01.mkv")
	if err := os.WriteFile(source, []byte("special"), 0o644); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{localFile(source)}
	importTestEpisodes(t, application, 42, "Lost", journey)

	application.applyRename()
	application.tasks.Wait()

	if _, err := os.Stat(filepath.Join(filepath.Dir(source), "Lost - S00E01 - The Journey.mkv")); err != nil {
		t.Fatal(err)
	}
	assertRevertRestores(t, application, source)
}

// assertRevertRestores reverts the only batch in the history.
func assertRevertRestores(t *testing.T, application *Application, source string) {
	t.Helper()
	batches, err := application.renamer.History()
	if err != nil || len(batches) != 1 {
		t.Fatalf("history = %#v, %v", batches, err)
	}
	application.showBatch(batches[0].ID)
	test.Tap(overlayButton(t, application, "Revert All"))
	confirmDialog(t, application)
	application.tasks.Wait()
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownNumberIsNotEpisodeZero(t *testing.T) {
	zero := tmdb.Episode{Name: "Recap", SeasonNumber: 0, EpisodeNumber: 0}
	twentyFourth := tmdb.Episode{Name: "Extra", SeasonNumber: 0, EpisodeNumber: 24}
	for path, want := range map[string]string{
		"24.E02.mkv":                 "24 - S01E02 - Tabula Rasa.mkv", // a show-wide number has no season yet
		"24.S00E00.mkv":              "",
		"24 - Special - Unknown.mkv": "",
	} {
		t.Run(path, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{localFile(path)}

			importTestEpisodes(t, application, 42, "24", zero, twentyFourth, pilot, tabula)

			if got := application.files[0]; got.Proposed != want {
				t.Fatalf("proposed %q, want %q", got.Proposed, want)
			}
		})
	}
}

func TestSeasonsDoNotMixWhenPairingByTitleOrNumber(t *testing.T) {
	unaired := tmdb.Episode{Name: "Unaired Pilot", SeasonNumber: 0, EpisodeNumber: 1}
	for _, test := range []struct {
		path     string
		episodes []tmdb.Episode
		want     string
	}{
		{"Lost.S00E09.Making.of.the.Pilot.mkv", []tmdb.Episode{pilot}, ""},
		{filepath.Join("Lost", "Specials", "E09 - Making of the Pilot.mkv"), []tmdb.Episode{pilot}, ""},
		{"Lost - Special 9 - Making of the Pilot.mkv", []tmdb.Episode{pilot}, ""},
		{"Lost.S01E05.Unaired.Pilot.mkv", []tmdb.Episode{unaired}, ""},
		{filepath.Join("Lost", "Season 1", "01 - Something.mkv"), []tmdb.Episode{journey}, ""},
		// Other sources list such episodes in a regular season.
		{filepath.Join("Lost", "Season 1", "Unaired Pilot.mkv"), []tmdb.Episode{unaired}, "Lost - S00E01 - Unaired Pilot.mkv"},
		{"Lost.S01E00.Unaired.Pilot.mkv", []tmdb.Episode{unaired}, "Lost - S00E01 - Unaired Pilot.mkv"},
	} {
		t.Run(test.path, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{localFile(test.path)}

			importTestEpisodes(t, application, 42, "Lost", test.episodes...)

			if got := application.files[0].Proposed; got != test.want {
				t.Fatalf("proposed %q, want %q", got, test.want)
			}
		})
	}
}

func TestImportPairsNamedSpecialsByTitle(t *testing.T) {
	for _, name := range []string{"Christmas Special 2.mkv", "Doctor Who - Christmas Special 2.mkv"} {
		application := newTestApplication(t)
		application.files = []media.File{localFile("Doctor Who", "Specials", name)}

		importTestEpisodes(t, application, 42, "Doctor Who",
			tmdb.Episode{Name: "Tardisodes", SeasonNumber: 0, EpisodeNumber: 2},
			tmdb.Episode{Name: "Christmas Special 2", SeasonNumber: 0, EpisodeNumber: 5},
		)

		if got := application.files[0].Proposed; got != "Doctor Who - S00E05 - Christmas Special 2.mkv" {
			t.Errorf("%s: proposed %q", name, got)
		}
	}
}

func TestImportPairsAShowTitleThatEndsInSpecials(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{localFile("Beat Holiday Specials S00E01.mkv")}

	importTestEpisodes(t, application, 42, "Beat Holiday Specials", journey)

	if !application.files[0].IsEpisodePairing() {
		t.Fatal("the file was not paired")
	}
}

func TestReviewCanTurnAnUnnumberedSpecialIntoAMovie(t *testing.T) {
	file := localFile("Movies", "Specials", "Show finale (2021).mkv")
	file.Status = media.Review
	application, _ := openManualReview(t, file)
	chooseReviewType(t, application, "Movie")

	if got := searchAndSelect(t, application); got.Status != media.Ready || got.Candidate.Kind != media.Movie ||
		got.Proposed != "Show finale (2021).mkv" {
		t.Fatalf("file = %s %q (%s)", got.Status, got.Proposed, got.Message)
	}
}
