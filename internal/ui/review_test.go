package ui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

// openManualReview opens Review on file, which has no candidates, with a fake
// TMDB that knows one show. The returned count is the number of TMDB requests.
func openManualReview(t *testing.T, file media.File) (*Application, *int) {
	t.Helper()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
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
