package ui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

// openManualReview opens Review on file, which has no candidates, with a fake
// TMDB that knows one show and one movie. The returned count is the number of TMDB requests.
func openManualReview(t *testing.T, file media.File) (*Application, *int) {
	t.Helper()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/movie":
			_, _ = writer.Write([]byte(`{"results":[{"id":7,"title":"Show finale","release_date":"2021-01-01"}]}`))
		case "/search/tv":
			_, _ = writer.Write([]byte(`{"results":[{"id":42,"name":"Show","first_air_date":"2024-01-01"}]}`))
		case "/tv/42":
			_, _ = writer.Write([]byte(`{"id":42,"name":"Show","seasons":[
				{"season_number":1,"episode_count":1},{"season_number":2,"episode_count":3}]}`))
		case "/tv/42/season/0":
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Special","season_number":0,"episode_number":1}]}`))
		case "/tv/42/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1}]}`))
		case "/tv/42/season/2":
			_, _ = writer.Write([]byte(`{"episodes":[
				{"name":"One","season_number":2,"episode_number":1},
				{"name":"Two","season_number":2,"episode_number":2},
				{"name":"Three","season_number":2,"episode_number":3}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)

	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	application.clientToken = "token"
	application.files = []media.File{file}
	application.selected = 0
	application.selectedRows = map[int]bool{0: true}
	application.reviewSelected()
	return application, &requests
}

// reviewEntry returns the dialog entry that follows the given label.
func reviewEntry(t *testing.T, application *Application, name string) *widget.Entry {
	t.Helper()
	found := false
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		if label, ok := object.(*widget.Label); ok && label.Text == name {
			found = true
		}
		if entry, ok := object.(*widget.Entry); ok && found {
			return entry
		}
	}
	t.Errorf("Review has no %s entry", name)
	return widget.NewEntry()
}

func chooseReviewType(t *testing.T, application *Application, kind string) {
	t.Helper()
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		if choice, ok := object.(*widget.Select); ok {
			choice.SetSelected(kind)
			return
		}
	}
	t.Fatal("Review has no type choice")
}

func searchAndSelect(t *testing.T, application *Application) media.File {
	t.Helper()
	test.Tap(overlayButton(t, application, "Search"))
	application.tasks.Wait()
	test.Tap(overlayButton(t, application, "Select"))
	application.tasks.Wait()
	return application.files[0]
}

func TestReviewResolvesMovieFileAsEpisode(t *testing.T) {
	application, _ := openManualReview(t, media.File{
		Path: filepath.Join("media", "Show finale.mkv"), Status: media.Unmatched,
		Parsed: media.Parsed{Kind: media.Movie, Query: "Show finale"},
	})
	chooseReviewType(t, application, "TV series")
	reviewEntry(t, application, "Season").SetText("2")
	reviewEntry(t, application, "Episode").SetText("3")

	file := searchAndSelect(t, application)

	if file.Status != media.Ready || file.Candidate.Season != 2 || file.Candidate.Episode != 3 ||
		file.Candidate.EpisodeTitle != "Three" || file.Proposed == "" {
		t.Fatalf("file = %s %q, message %q, candidate %#v", file.Status, file.Proposed, file.Message, file.Candidate)
	}
	if file.Parsed.Kind != media.Episode || file.Parsed.Season != 2 || file.Parsed.Episode != 3 {
		t.Fatalf("parsed = %#v", file.Parsed)
	}
}

func TestReviewRequiresEpisodeNumbersBeforeSearching(t *testing.T) {
	for _, tt := range []struct{ name, season, episode, message string }{
		{"no numbers", "", "", "season must be"},
		{"no season", "", "3", "season must be"},
		{"no episode", "2", "", "episode must be"},
		{"episode zero", "2", "0", "episode must be"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			application, requests := openManualReview(t, media.File{
				Path: "Show finale.mkv", Status: media.Unmatched,
				Parsed: media.Parsed{Kind: media.Movie, Query: "Show finale"},
			})
			chooseReviewType(t, application, "TV series")
			reviewEntry(t, application, "Season").SetText(tt.season)
			reviewEntry(t, application, "Episode").SetText(tt.episode)

			test.Tap(overlayButton(t, application, "Search"))
			application.tasks.Wait()

			if *requests != 0 || !dialogShows(application, tt.message) {
				t.Fatalf("requests = %d, want none and a message containing %q", *requests, tt.message)
			}
		})
	}
}

func TestReviewKeepsParsedEpisodeNumbers(t *testing.T) {
	for _, tt := range []struct {
		name   string
		parsed media.Parsed
		title  string
	}{
		{"episode", media.Parsed{Season: 2, Episode: 2}, "Two"},
		{"special", media.Parsed{Season: 0, Episode: 1}, "Special"},
		{"several episodes", media.Parsed{Season: 2, Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true}, "One + Two"},
		{"show-wide number", media.Parsed{ShowEpisode: 4}, "Three"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.parsed.Kind, tt.parsed.Query = media.Episode, "Show"
			application, _ := openManualReview(t, media.File{Path: "Show.mkv", Status: media.Unmatched, Parsed: tt.parsed})

			file := searchAndSelect(t, application)

			if file.Status != media.Ready || file.Candidate.EpisodeTitle != tt.title {
				t.Fatalf("file = %s, message %q, candidate %#v", file.Status, file.Message, file.Candidate)
			}
		})
	}
}

func TestReviewReplacesParsedEpisodeNumbers(t *testing.T) {
	for name, parsed := range map[string]media.Parsed{
		"several episodes": {Season: 2, Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true},
		"show-wide number": {ShowEpisode: 1},
	} {
		t.Run(name, func(t *testing.T) {
			parsed.Kind, parsed.Query = media.Episode, "Show"
			application, _ := openManualReview(t, media.File{Path: "Show.mkv", Status: media.Unmatched, Parsed: parsed})
			reviewEntry(t, application, "Season").SetText("2")
			reviewEntry(t, application, "Episode").SetText("3")

			file := searchAndSelect(t, application)

			if file.Status != media.Ready || file.Candidate.EpisodeTitle != "Three" {
				t.Fatalf("file = %s, message %q, candidate %#v", file.Status, file.Message, file.Candidate)
			}
		})
	}
}

func TestReviewAsMovieDropsEpisodeNumbers(t *testing.T) {
	movie := media.Parsed{Kind: media.Movie, Query: "Show finale", Year: 2021}
	application, _ := openManualReview(t, media.File{
		Path: "Show finale 2021.mkv", Status: media.Unmatched, Parsed: movie,
	})
	chooseReviewType(t, application, "TV series")
	reviewEntry(t, application, "Season").SetText("2")
	reviewEntry(t, application, "Episode").SetText("3")
	if file := searchAndSelect(t, application); file.Status != media.Ready || file.Candidate.Kind != media.Episode {
		t.Fatalf("TV choice = %#v", file)
	}

	application.reviewSelected()
	chooseReviewType(t, application, "Movie")
	file := searchAndSelect(t, application)

	if file.Status != media.Ready || file.Candidate.Kind != media.Movie || !reflect.DeepEqual(file.Parsed, movie) {
		t.Fatalf("movie choice = %#v, want parsed %#v", file, movie)
	}
	application.startMatch()
	application.tasks.Wait()
	if file := application.files[0]; file.Status != media.Ready || file.Candidate.Kind != media.Movie {
		t.Fatalf("Match changed the movie: %#v", file)
	}
}

func TestReviewAsMovieDropsMultiEpisodeNumbers(t *testing.T) {
	for name, parsed := range map[string]media.Parsed{
		"several episodes": {Season: 2, Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true},
		"show-wide number": {ShowEpisode: 4},
	} {
		t.Run(name, func(t *testing.T) {
			parsed.Kind, parsed.Query = media.Episode, "Show finale"
			application, _ := openManualReview(t, media.File{Path: "Show.mkv", Status: media.Unmatched, Parsed: parsed})
			chooseReviewType(t, application, "Movie")

			file := searchAndSelect(t, application)

			want := media.Parsed{Kind: media.Movie, Query: "Show finale"}
			if file.Status != media.Ready || !reflect.DeepEqual(file.Parsed, want) {
				t.Fatalf("file = %s, parsed %#v, want %#v", file.Status, file.Parsed, want)
			}
		})
	}
}

func TestReviewFailureKeepsParsedFile(t *testing.T) {
	movie := media.Parsed{Kind: media.Movie, Query: "Show finale", Year: 2021}
	application, _ := openManualReview(t, media.File{
		Path: "Show finale 2021.mkv", Status: media.Unmatched, Parsed: movie,
	})
	chooseReviewType(t, application, "TV series")
	reviewEntry(t, application, "Season").SetText("2")
	reviewEntry(t, application, "Episode").SetText("9")

	file := searchAndSelect(t, application)

	if file.Status != media.Error || !reflect.DeepEqual(file.Parsed, movie) {
		t.Fatalf("file = %s, parsed %#v, want an error and %#v", file.Status, file.Parsed, movie)
	}
}

func TestReviewPrefillsNumbersOfPairedMovieFile(t *testing.T) {
	application, _ := openManualReview(t, media.File{
		Path: "Show finale.mkv", Imported: true, Status: media.Ready,
		Parsed: media.Parsed{Kind: media.Movie, Query: "Show finale", Season: 2, Episode: 3},
	})
	chooseReviewType(t, application, "TV series")

	season, episode := reviewEntry(t, application, "Season").Text, reviewEntry(t, application, "Episode").Text

	if season != "2" || episode != "3" {
		t.Fatalf("season %q, episode %q, want 2 and 3", season, episode)
	}
}

func TestReviewShowsAndReducesSeveralEpisodes(t *testing.T) {
	for _, tt := range []struct{ episode, title string }{
		{"1+2", "One + Two"},
		{"1", "One"},
	} {
		application, _ := openManualReview(t, media.File{
			Path: "Show.mkv", Status: media.Unmatched,
			Parsed: media.Parsed{
				Kind: media.Episode, Query: "Show", Season: 2, Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true,
			},
		})
		entry := reviewEntry(t, application, "Episode")
		if entry.Text != "1+2" {
			t.Errorf("episode = %q, want 1+2", entry.Text)
		}
		entry.SetText(tt.episode)

		file := searchAndSelect(t, application)

		if file.Status != media.Ready || file.Candidate.EpisodeTitle != tt.title {
			t.Errorf("episode %s = %s, message %q, title %q", tt.episode, file.Status, file.Message, file.Candidate.EpisodeTitle)
		}
	}
}
