package matcher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

// specialsEngine knows one show, Lost, with specials and one regular episode, and
// a movie and a show named after the titles that a careless parser would search.
func specialsEngine(t *testing.T) *Matcher {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		results := map[string]string{
			"/search/tv?Lost":                  `{"results":[{"id":2,"name":"Lost","first_air_date":"2004-09-22"}]}`,
			"/search/tv?TV":                    `{"results":[{"id":2,"name":"TV"}]}`,
			"/search/tv?Ambiguous":             `{"results":[{"id":7,"name":"Ambiguous"},{"id":8,"name":"Ambiguous"}]}`,
			"/search/tv?Doctor Who":            `{"results":[{"id":5,"name":"Doctor Who"}]}`,
			"/search/tv?Beat Holiday Specials": `{"results":[{"id":6,"name":"Beat Holiday Specials"}]}`,
			"/search/tv?Specials":              `{"results":[{"id":3,"name":"Specials"}]}`,
			"/search/movie?The Title":          `{"results":[{"id":4,"title":"The Title"}]}`,
		}
		switch request.URL.Path {
		case "/search/tv", "/search/movie":
			body := results[request.URL.Path+"?"+request.URL.Query().Get("query")]
			if body == "" {
				body = `{"results":[]}`
			}
			_, _ = writer.Write([]byte(body))
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"id":2,"name":"Lost","seasons":[
				{"season_number":0,"episode_count":3},{"season_number":1,"episode_count":1}]}`))
		case "/tv/2/season/0", "/tv/5/season/0", "/tv/6/season/0":
			_, _ = writer.Write([]byte(`{"episodes":[
				{"id":20,"name":"The Journey","season_number":0,"episode_number":1},
				{"id":21,"name":"","season_number":0,"episode_number":2},
				{"id":22,"name":"Answers","season_number":0,"episode_number":3}]}`))
		case "/tv/2/season/1", "/tv/5/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{"id":30,"name":"Pilot","season_number":1,"episode_number":1}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	return New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
}

func TestMatchNamesSpecialsWithTheEpisodePresets(t *testing.T) {
	engine := specialsEngine(t)
	advanced := settings.Defaults()
	advanced.NamingMode = settings.NamingAdvanced
	advanced.EpisodeTemplate = `{n} {s00e00} {sxe} {t}`
	for _, test := range []struct {
		file           media.File
		simple, custom string
	}{
		{parsedFile("Lost.S00E01.mkv"), "Lost - S00E01 - The Journey.mkv", "Lost S00E01 0x01 The Journey.mkv"},
		{parsedFile("Lost.0x02.mkv"), "Lost - S00E02 - Episode 02.mkv", "Lost S00E02 0x02 Episode 02.mkv"},
		{parsedFile("Lost.Special.01.mkv"), "Lost - S00E01 - The Journey.mkv", "Lost S00E01 0x01 The Journey.mkv"},
		{parsedFile("Lost", "Specials", "E03.mkv"), "Lost - S00E03 - Answers.mkv", "Lost S00E03 0x03 Answers.mkv"},
		{parsedFile("Lost", "Season 0", "03.mkv"), "Lost - S00E03 - Answers.mkv", "Lost S00E03 0x03 Answers.mkv"},
		{parsedFile("Lost", "Specials", "rip.S00E03.mkv"), "Lost - S00E03 - Answers.mkv", "Lost S00E03 0x03 Answers.mkv"},
	} {
		for want, options := range map[string]settings.Settings{test.simple: settings.Defaults(), test.custom: advanced} {
			got := engine.Match(context.Background(), []media.File{test.file}, options)[0]
			if got.Status != media.Ready || got.Proposed != want || got.Candidate.Season != 0 {
				t.Errorf("%s = %s %q (%s), want %q", got.Path, got.Status, got.Proposed, got.Message, want)
			}
		}
	}
}

func TestMatchSendsSpecialsWithoutANumberToReview(t *testing.T) {
	engine := specialsEngine(t)
	files := []media.File{
		parsedFile("Lost", "Specials", "The Title.mkv"),
		parsedFile("Lost - Special - The Title.mkv"),
		parsedFile("Lost.S00E00.mkv"),
		parsedFile("Lost", "Season 1", "S01E01.mkv"),
		parsedFile("Lost", "Specials", "{tmdb-2}", "Specials", "The Title.mkv"),
	}

	got := engine.Match(context.Background(), files, settings.Defaults())

	for _, file := range slices.Delete(slices.Clone(got), 3, 4) {
		if file.Status != media.Review || file.Proposed != "" || !strings.Contains(file.Message, "episode number") {
			t.Errorf("%s = %s %q (%s), want Review", file.Path, file.Status, file.Proposed, file.Message)
		}
		// Review only offers to enter the numbers when there are no candidates.
		if len(file.Candidates) != 0 {
			t.Errorf("%s has candidates %#v", file.Path, file.Candidates)
		}
	}
	if got[3].Status != media.Ready {
		t.Errorf("%s = %s (%s), want ready", got[3].Path, got[3].Status, got[3].Message)
	}
}

func TestReviewedShowDoesNotGuessTheNumberOfASpecial(t *testing.T) {
	engine := specialsEngine(t)
	files := []media.File{parsedFile("Lost", "Specials", "S00E01.mkv"), parsedFile("Lost", "Specials", "The Title.mkv")}
	show := media.Candidate{ID: 2, Kind: media.Episode, Title: "Lost", SeriesYear: 2004}

	got := engine.ResolveGroup(context.Background(), files, EpisodeGroupIndices(files, 0, show), show, settings.Defaults())

	if got[0].Status != media.Ready || got[1].Status != media.Review {
		t.Fatalf("statuses = %s and %s (%s), want ready and review", got[0].Status, got[1].Status, got[1].Message)
	}
}

func TestSpecialsFolderDoesNotOutrankTheShowInTheFilename(t *testing.T) {
	engine := specialsEngine(t)
	for _, name := range []string{"Doctor Who.S00E01.mkv", "Doctor Who.S01E01.mkv", "Doctor Who - Special 1.mkv"} {
		got := engine.Match(context.Background(), []media.File{parsedFile("TV", "Specials", name)}, settings.Defaults())[0]
		if got.Status != media.Ready || got.Candidate.Title != "Doctor Who" {
			t.Errorf("%s = %s %q (%s), want Doctor Who", got.Path, got.Status, got.Proposed, got.Message)
		}
	}
}

func TestMatchKeepsAShowTitleThatEndsInSpecials(t *testing.T) {
	engine := specialsEngine(t)
	for name, want := range map[string]string{
		"Beat Holiday Specials S00E01.mkv": "Beat Holiday Specials - S00E01 - The Journey.mkv",
		"Lost Specials S00E01.mkv":         "Lost - S00E01 - The Journey.mkv",
	} {
		got := engine.Match(context.Background(), []media.File{parsedFile(name)}, settings.Defaults())[0]
		if got.Status != media.Ready || got.Proposed != want {
			t.Errorf("%s = %s %q (%s), want %q", name, got.Status, got.Proposed, got.Message, want)
		}
	}
}

func TestRematchingAReviewedSpecialAsksForItsNumber(t *testing.T) {
	engine := specialsEngine(t)
	file := parsedFile("Lost", "Specials", "The Title.mkv")
	file.Status, file.Reviewed = media.Review, media.TitleID{ID: 2, Kind: media.Episode}

	got := engine.Match(context.Background(), []media.File{file}, settings.Defaults())[0]

	if got.Status != media.Review || !strings.HasPrefix(got.Message, "special without an episode number") {
		t.Fatalf("file = %s (%s)", got.Status, got.Message)
	}
}

func TestUnnumberedSpecialIsReviewedWhateverItsShowSearchFinds(t *testing.T) {
	engine := specialsEngine(t)
	for _, folder := range []string{"Movies", "Ambiguous"} { // no show, and two of them
		file := parsedFile(folder, "Specials", "The Title (1999).mkv")
		got := engine.Match(context.Background(), []media.File{file}, settings.Defaults())[0]
		// Without candidates, Review lets the user choose Movie or TV series.
		if got.Status != media.Review || len(got.Candidates) != 0 || !strings.Contains(got.Message, "episode number") {
			t.Errorf("%s = %s (%s) with %d candidates, want Review without any",
				got.Path, got.Status, got.Message, len(got.Candidates))
		}
	}
}
