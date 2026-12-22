package matcher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func TestMatchMovieAndGroupedEpisodes(t *testing.T) {
	var tvSearches atomic.Int32
	var seasonLoads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case request.URL.Path == "/search/movie":
			_, _ = writer.Write([]byte(`{"results":[{"id":1,"title":"Dune Part Two","original_title":"Dune: Part Two","release_date":"2024-02-27"}]}`))
		case request.URL.Path == "/search/tv":
			tvSearches.Add(1)
			_, _ = writer.Write([]byte(`{"results":[{"id":2,"name":"The Last of Us","original_name":"The Last of Us","first_air_date":"2023-01-15"}]}`))
		case request.URL.Path == "/tv/2/season/1":
			seasonLoads.Add(1)
			_, _ = writer.Write([]byte(`{"episodes":[
				{"id":3,"name":"Episode one","season_number":1,"episode_number":1},
				{"id":4,"name":"Episode two","season_number":1,"episode_number":2}
			]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	client := tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	engine := New(client)
	options := settings.Defaults()
	options.TMDBToken = "token"
	options.NamingMode = settings.NamingAdvanced
	options.MovieTemplate = `{n.upper()}`
	options.EpisodeTemplate = `{n}.{s00e00}.{t}`
	files := []media.File{
		{Path: "Dune.Part.Two.2024.mkv", Parsed: media.Parse("Dune.Part.Two.2024.mkv")},
		{Path: "The.Last.of.Us.S01E01.mkv", Parsed: media.Parse("The.Last.of.Us.S01E01.mkv")},
		{Path: "The.Last.of.Us.S01E02.mkv", Parsed: media.Parse("The.Last.of.Us.S01E02.mkv")},
	}

	got := engine.Match(context.Background(), files, options)
	for _, file := range got {
		if file.Status != media.Ready {
			t.Fatalf("%s status = %s (%s)", file.Path, file.Status, file.Message)
		}
	}
	if searches := tvSearches.Load(); searches != 1 {
		t.Fatalf("TV searched %d times, want 1", searches)
	}
	if loads := seasonLoads.Load(); loads != 1 {
		t.Fatalf("season loaded %d times, want 1", loads)
	}
	if got[0].Proposed != "DUNE PART TWO.mkv" || got[1].Proposed != "The Last of Us.S01E01.Episode one.mkv" {
		t.Fatalf("advanced names = %q and %q", got[0].Proposed, got[1].Proposed)
	}

	got = engine.Match(context.Background(), got, options)
	if tvSearches.Load() != 1 || seasonLoads.Load() != 1 {
		t.Fatalf("cached rematch made HTTP calls: searches=%d seasons=%d", tvSearches.Load(), seasonLoads.Load())
	}
}

func TestMatchFallsBackToShowFolder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/tv":
			if request.URL.Query().Get("query") == "Folder Show" {
				_, _ = writer.Write([]byte(`{"results":[{"id":2,"name":"Folder Show","original_name":"Folder Show"}]}`))
				return
			}
			_, _ = writer.Write([]byte(`{"results":[{"id":1,"name":"Release","original_name":"Release"}]}`))
		case "/tv/2/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	path := filepath.Join("library", "Folder Show", "Season 1", "Release.S01E01.mkv")

	got := engine.Match(context.Background(), []media.File{{Path: path, Parsed: media.Parse(path)}}, options)
	if got[0].Status != media.Ready || got[0].Parsed.Query != "Folder Show" {
		t.Fatalf("folder fallback result = %#v", got[0])
	}
}

func TestMatchMapsShowWideEpisodeToCanonicalPlacement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/tv":
			_, _ = writer.Write([]byte(`{"results":[{"id":2,"name":"Show","original_name":"Show"}]}`))
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"seasons":[
				{"season_number":0,"episode_count":1},
				{"season_number":1,"episode_count":65},
				{"season_number":2,"episode_count":1}
			]}`))
		case "/tv/2/season/1":
			episodes := make([]tmdb.Episode, 65)
			for index := range episodes {
				episodes[index] = tmdb.Episode{ID: index + 1, Name: "Earlier", SeasonNumber: 1, EpisodeNumber: index + 1}
			}
			_ = json.NewEncoder(writer).Encode(map[string]any{"episodes": episodes})
		case "/tv/2/season/2":
			_, _ = writer.Write([]byte(`{"episodes":[
				{"id":21,"name":"Three","season_number":2,"episode_number":1}
			]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	path := "Show.E66.mkv"

	got := engine.Match(context.Background(), []media.File{{Path: path, Parsed: media.Parse(path)}}, options)
	if got[0].Status != media.Ready || got[0].Candidate.Season != 2 || got[0].Candidate.Episode != 1 {
		t.Fatalf("show-wide match = %#v", got[0])
	}
	if got[0].Proposed != "Show - S02E01 - Three.mkv" {
		t.Fatalf("proposal = %q, want canonical season and episode", got[0].Proposed)
	}
}

func TestMatchUsesFilenameAndParentIDs(t *testing.T) {
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/movie/123":
			_, _ = writer.Write([]byte(`{"id":123,"title":"Filename Movie","release_date":"2024-01-01"}`))
		case "/tv/456":
			_, _ = writer.Write([]byte(`{"id":456,"name":"Parent Show","first_air_date":"2020-01-01"}`))
		case "/tv/456/season/2":
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Exact Episode","season_number":2,"episode_number":3}]}`))
		case "/find/789":
			if request.URL.Query().Get("external_source") != "tvdb_id" {
				t.Fatalf("external source = %q", request.URL.Query().Get("external_source"))
			}
			_, _ = writer.Write([]byte(`{"tv_results":[{"id":456,"name":"Parent Show","first_air_date":"2020-01-01"}]}`))
		case "/find/tt7654321":
			if request.URL.Query().Get("external_source") != "imdb_id" {
				t.Fatalf("external source = %q", request.URL.Query().Get("external_source"))
			}
			_, _ = writer.Write([]byte(`{"movie_results":[{"id":321,"title":"IMDb Movie","release_date":"2022-01-01"}]}`))
		case "/search/movie":
			searches.Add(1)
			_, _ = writer.Write([]byte(`{"results":[{"id":7,"title":"Fallback","release_date":"2024-01-01"}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	files := []media.File{
		{Path: filepath.Join("Parent [tmdb-999]", "Movie [tmdb-123].mkv"), Parsed: media.Parsed{Kind: media.Movie}},
		{Path: filepath.Join("Show {tvdb-789}", "Season 2", "Episode.S02E03.mkv"), Parsed: media.Parsed{Kind: media.Episode, Season: 2, Episode: 3}},
		{Path: "Movie (tt7654321).mkv", Parsed: media.Parsed{Kind: media.Movie}},
		{Path: "Fallback [tmdb-nope].mkv", Parsed: media.Parsed{Kind: media.Movie, Query: "Fallback", Year: 2024}},
	}

	got := engine.Match(context.Background(), files, options)
	if got[0].Status != media.Ready || got[0].Candidate.ID != 123 {
		t.Fatalf("filename TMDB match = %#v", got[0])
	}
	if got[1].Status != media.Ready || got[1].Candidate.ID != 456 ||
		got[1].Candidate.Season != 2 || got[1].Candidate.Episode != 3 {
		t.Fatalf("parent TVDB match = %#v", got[1])
	}
	if got[2].Status != media.Ready || got[2].Candidate.ID != 321 {
		t.Fatalf("IMDb match = %#v", got[2])
	}
	if got[3].Status != media.Ready || searches.Load() != 1 {
		t.Fatalf("malformed fallback = %#v, searches=%d", got[3], searches.Load())
	}
}

func TestFailedRematchForgetsThePreviousMatch(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))

	got := engine.Match(context.Background(), []media.File{{
		Path: "Dune.mkv", Parsed: media.Parse("Dune.mkv"), Status: media.Ready,
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Dune"}, Proposed: "Dune (2021).mkv",
	}}, options)

	if got[0].Status != media.Error || got[0].Candidate.ID != 0 {
		t.Fatalf("failed rematch = %s with candidate %d, want an error without one", got[0].Status, got[0].Candidate.ID)
	}
}

func TestAmbiguousMovieRequiresReview(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"results":[
			{"id":1,"title":"Crash","original_title":"Crash","release_date":"1996-07-17"},
			{"id":2,"title":"Crash","original_title":"Crash","release_date":"2004-09-10"}
		]}`))
	}))
	defer server.Close()

	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	files := []media.File{{Path: "Crash.mkv", Parsed: media.Parse("Crash.mkv")}}
	got := engine.Match(context.Background(), files, options)
	if got[0].Status != media.Review || len(got[0].Candidates) != 2 {
		t.Fatalf("ambiguous result = %#v", got[0])
	}
}

func TestReviewGroupUsesParentHintAndKeepsPartialEpisodeFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/tv/42/season/1" {
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1}]}`))
			return
		}
		if request.URL.Path == "/tv/42/season/2" {
			_, _ = writer.Write([]byte(`{"episodes":[]}`))
			return
		}
		http.NotFound(writer, request)
	}))
	defer server.Close()

	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	files := []media.File{
		{Path: filepath.Join("Show Name (2019)", "Season 01", "Release.A.S01E01.mkv"), Parsed: media.Parsed{Kind: media.Episode, Query: "Release A", Season: 1, Episode: 1}},
		{Path: filepath.Join("Show Name (2019)", "Season 02", "Release.B.S02E02.mkv"), Parsed: media.Parsed{Kind: media.Episode, Query: "Release B", Season: 2, Episode: 2}},
		{Path: filepath.Join("Other Show", "Release.C.S01E01.mkv"), Parsed: media.Parsed{Kind: media.Episode, Query: "Release C", Season: 1, Episode: 1}},
	}

	show := media.Candidate{ID: 42, Kind: media.Episode, Title: "Show Name", SeriesYear: 2019}
	indices := EpisodeGroupIndices(files, 0, show)
	if len(indices) != 2 {
		t.Fatalf("episode group = %v, want both files", indices)
	}
	got := engine.ResolveGroup(context.Background(), files, indices, show, options)
	if got[0].Status != media.Ready || got[0].Candidate.Season != 1 || got[0].Candidate.Episode != 1 {
		t.Fatalf("resolved episode = %#v", got[0])
	}
	if got[1].Status != media.Error || got[1].Message != "TMDB season 2 has no episode 2" {
		t.Fatalf("unresolved episode = %#v", got[1])
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if cancelled := engine.ResolveGroup(ctx, files, indices, media.Candidate{ID: 42, Kind: media.Episode}, options); cancelled[0].Status != "" {
		t.Fatalf("cancelled group changed files: %#v", cancelled)
	}
}

func TestResolveEmbeddedMetadataEnrichmentIsBestEffort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/movie/1":
			_, _ = writer.Write([]byte(`{"id":1,"title":"Movie","genres":[{"id":1,"name":"Action"}]}`))
		case "/movie/1/release_dates":
			_, _ = writer.Write([]byte(`{"results":[]}`))
		case "/movie/1/credits":
			http.Error(writer, `{"status_message":"credits unavailable"}`, http.StatusBadGateway)
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"id":2,"name":"Series","genres":[{"id":2,"name":"Drama"}]}`))
		case "/tv/2/content_ratings":
			http.Error(writer, `{"status_message":"ratings unavailable"}`, http.StatusBadGateway)
		case "/tv/2/credits":
			http.Error(writer, `{"status_message":"show credits unavailable"}`, http.StatusBadGateway)
		case "/tv/2/season/3":
			_, _ = writer.Write([]byte(`{"episodes":[{
				"id":24,"name":"Pilot","original_name":"",
				"season_number":3,"episode_number":4,"air_date":"2025-01-06","overview":"Story"
			}]}`))
		case "/tv/2/season/3/episode/4":
			http.Error(writer, `{"status_message":"original title unavailable"}`, http.StatusBadGateway)
		case "/tv/2/season/3/episode/4/credits":
			http.Error(writer, `{"status_message":"episode credits unavailable"}`, http.StatusBadGateway)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true
	options.Language = "fr-FR"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))

	movie := engine.Resolve(context.Background(), media.File{
		Path: "movie.mkv", Parsed: media.Parsed{Kind: media.Movie},
	}, media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Movie", ReleaseDate: "2024-05-01", OriginalLanguage: "en",
	}, options)
	if movie.Status != media.Ready || movie.Proposed == "" {
		t.Fatalf("movie should stay ready when credits fail: %#v", movie)
	}
	if movie.Candidate.Genre != "Action" || len(movie.Candidate.Directors) != 0 {
		t.Fatalf("movie should keep genre and skip failed credits: %#v", movie.Candidate)
	}

	episode := engine.Resolve(context.Background(), media.File{
		Path: "episode.mkv", Parsed: media.Parsed{Kind: media.Episode, Season: 3, Episode: 4},
	}, media.Candidate{
		ID: 2, Kind: media.Episode, Title: "Series", OriginalLanguage: "en",
	}, options)
	if episode.Status != media.Ready || episode.Candidate.EpisodeTitle != "Pilot" {
		t.Fatalf("episode should stay ready when enrich calls fail: %#v", episode)
	}
	if episode.Candidate.Genre != "Drama" || episode.Candidate.LawRating != "" ||
		len(episode.Candidate.Directors) != 0 || len(episode.Candidate.Actors) != 0 ||
		episode.Candidate.OriginalEpisodeTitle != "" {
		t.Fatalf("episode should keep core fields and skip failed enrichments: %#v", episode.Candidate)
	}
}

func TestResolveUsesOriginalNameForEpisodeOriginalTitle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"id":2,"name":"Series","genres":[]}`))
		case "/tv/2/content_ratings":
			_, _ = writer.Write([]byte(`{"results":[]}`))
		case "/tv/2/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[]}`))
		case "/tv/2/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{
				"id":9,"name":"Localized","original_name":"",
				"season_number":1,"episode_number":1,"air_date":"2020-01-01","overview":""
			}]}`))
		case "/tv/2/season/1/episode/1":
			_, _ = writer.Write([]byte(`{
				"id":9,"name":"Still Localized","original_name":"本当のタイトル",
				"season_number":1,"episode_number":1
			}`))
		case "/tv/2/season/1/episode/1/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true
	options.Language = "en-US"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	episode := engine.Resolve(context.Background(), media.File{
		Path: "episode.mkv", Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
	}, media.Candidate{
		ID: 2, Kind: media.Episode, Title: "Series", OriginalLanguage: "ja",
	}, options)
	if episode.Status != media.Ready {
		t.Fatalf("status = %q message = %q", episode.Status, episode.Message)
	}
	if episode.Candidate.OriginalEpisodeTitle != "本当のタイトル" {
		t.Fatalf("original title = %q, want original_name not localized name", episode.Candidate.OriginalEpisodeTitle)
	}
}

func TestResolveLeavesEpisodeOriginalTitleEmptyWithoutOriginalName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"id":2,"name":"Series","genres":[]}`))
		case "/tv/2/content_ratings":
			_, _ = writer.Write([]byte(`{"results":[]}`))
		case "/tv/2/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[]}`))
		case "/tv/2/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{
				"id":9,"name":"Localized","original_name":"",
				"season_number":1,"episode_number":1,"air_date":"2020-01-01","overview":""
			}]}`))
		case "/tv/2/season/1/episode/1":
			_, _ = writer.Write([]byte(`{
				"id":9,"name":"Still Localized","original_name":"",
				"season_number":1,"episode_number":1
			}`))
		case "/tv/2/season/1/episode/1/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	episode := engine.Resolve(context.Background(), media.File{
		Path: "episode.mkv", Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
	}, media.Candidate{
		ID: 2, Kind: media.Episode, Title: "Series", OriginalLanguage: "ja",
	}, options)
	if episode.Status != media.Ready {
		t.Fatalf("status = %q message = %q", episode.Status, episode.Message)
	}
	if episode.Candidate.OriginalEpisodeTitle != "" {
		t.Fatalf("original title = %q, want empty when original_name missing", episode.Candidate.OriginalEpisodeTitle)
	}
}

func TestResolveMovieEnrichPrefersTheatricalDateWithoutChangingYear(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/movie/1":
			_, _ = writer.Write([]byte(`{"id":1,"title":"Dune","genres":[{"id":1,"name":"Sci-Fi"}]}`))
		case "/movie/1/release_dates":
			_, _ = writer.Write([]byte(`{"results":[{
				"iso_3166_1":"US","release_dates":[
					{"release_date":"2023-12-15T00:00:00.000Z","type":1,"certification":""},
					{"release_date":"2024-03-01T00:00:00.000Z","type":3,"certification":"PG-13"},
					{"release_date":"2024-03-15T00:00:00.000Z","type":4,"certification":""}
				]
			}]}`))
		case "/movie/1/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	movie := engine.Resolve(context.Background(), media.File{
		Path: "dune.mkv", Parsed: media.Parsed{Kind: media.Movie},
	}, media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Dune", Year: 2024, ReleaseDate: "2024-01-01",
	}, options)
	if movie.Status != media.Ready {
		t.Fatalf("status = %q message = %q", movie.Status, movie.Message)
	}
	if movie.Candidate.Year != 2024 {
		t.Fatalf("year = %d, enrich must not change naming year", movie.Candidate.Year)
	}
	if movie.Candidate.ReleaseDate != "2024-03-01" {
		t.Fatalf("release date = %q, want theatrical primary", movie.Candidate.ReleaseDate)
	}
	if !strings.Contains(movie.Proposed, "2024") || strings.Contains(movie.Proposed, "2023") {
		t.Fatalf("proposed name = %q, want naming year 2024", movie.Proposed)
	}
}

func TestFileDatesUseOnlyTheatricalRegionalDates(t *testing.T) {
	for _, test := range []struct{ name, dates, primary, want string }{
		{"theatrical", `{"release_date":"1960-09-10T00:00:00.000Z","type":3}`, "1960-06-16", "1960-09-10"},
		{"later disc", `{"release_date":"2010-05-04T00:00:00.000Z","type":5}`, "1960-06-16", "1960-06-16"},
		{"disc without primary date", `{"release_date":"2010-05-04T00:00:00.000Z","type":5}`, "", "2010-05-04"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path != "/movie/1/release_dates" {
				t.Errorf("%s: unneeded request %s", test.name, request.URL.Path)
			}
			_, _ = writer.Write([]byte(`{"results":[{"iso_3166_1":"US","release_dates":[` + test.dates + `]}]}`))
		}))
		options := settings.Defaults()
		options.SetFileDates = true
		engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
		file := engine.Resolve(context.Background(), media.File{Path: "movie.mkv"}, media.Candidate{
			ID: 1, Kind: media.Movie, Title: "Movie", Year: 1960, ReleaseDate: test.primary,
		}, options)
		server.Close()
		if file.Candidate.ReleaseDate != test.want {
			t.Errorf("%s: release date = %q, want %q", test.name, file.Candidate.ReleaseDate, test.want)
		}
	}
}

func TestResolveLoadsEmbeddedMetadataDatesAndEpisodeDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/movie/1":
			_, _ = writer.Write([]byte(`{"id":1,"title":"Movie","genres":[{"id":1,"name":"Action"}]}`))
		case "/movie/1/release_dates":
			_, _ = writer.Write([]byte(`{"results":[{
				"iso_3166_1":"US","release_dates":[
					{"release_date":"2024-03-02T00:00:00.000Z","type":3,"certification":"PG-13"},
					{"release_date":"2024-02-01T00:00:00.000Z","type":1,"certification":"PG-13"}
				]
			}]}`))
		case "/movie/1/credits":
			_, _ = writer.Write([]byte(`{"cast":[{"name":"Actor One","order":0}],"crew":[
				{"name":"Dir","job":"Director"},{"name":"Write","job":"Writer"}
			]}`))
		case "/tv/2":
			_, _ = writer.Write([]byte(`{"id":2,"name":"Series","genres":[{"id":2,"name":"Drama"}]}`))
		case "/tv/2/content_ratings":
			_, _ = writer.Write([]byte(`{"results":[{"iso_3166_1":"US","rating":"TV-14"}]}`))
		case "/tv/2/credits":
			_, _ = writer.Write([]byte(`{"cast":[{"name":"Star","order":0}],"crew":[]}`))
		case "/tv/2/season/3":
			_, _ = writer.Write([]byte(`{"episodes":[{
				"id":24,"name":"Localized episode","original_name":"Original episode",
				"season_number":3,"episode_number":4,"air_date":"2025-01-06","overview":"Episode overview"
			}]}`))
		case "/tv/2/season/3/episode/4/credits":
			_, _ = writer.Write([]byte(`{"cast":[],"crew":[{"name":"Ep Dir","job":"Director"}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	movie := engine.Resolve(context.Background(), media.File{
		Path: "movie.mkv", Parsed: media.Parsed{Kind: media.Movie},
	}, media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie", Year: 2024, ReleaseDate: "2024-05-01"}, options)
	if movie.Status != media.Ready || movie.Candidate.ReleaseDate != "2024-03-02" ||
		movie.Candidate.Year != 2024 ||
		movie.Candidate.Genre != "Action" || movie.Candidate.LawRating != "PG-13" ||
		len(movie.Candidate.Directors) != 1 || movie.Candidate.Directors[0] != "Dir" ||
		len(movie.Candidate.Actors) != 1 || movie.Candidate.Actors[0] != "Actor One" {
		t.Fatalf("movie metadata = %#v", movie.Candidate)
	}
	episode := engine.Resolve(context.Background(), media.File{
		Path: "episode.mkv", Parsed: media.Parsed{Kind: media.Episode, Season: 3, Episode: 4},
	}, media.Candidate{ID: 2, Kind: media.Episode, Title: "Series"}, options)
	if episode.Status != media.Ready || episode.Candidate.AirDate != "2025-01-06" ||
		episode.Candidate.Overview != "Episode overview" ||
		episode.Candidate.OriginalEpisodeTitle != "Original episode" ||
		episode.Candidate.Genre != "Drama" || episode.Candidate.LawRating != "TV-14" ||
		len(episode.Candidate.Directors) != 1 || episode.Candidate.Directors[0] != "Ep Dir" ||
		len(episode.Candidate.Actors) != 1 || episode.Candidate.Actors[0] != "Star" {
		t.Fatalf("episode metadata = %#v", episode.Candidate)
	}
}

func TestReviewGroupLeavesOtherShowsInTheFolder(t *testing.T) {
	var files []media.File
	for _, name := range []string{"The.Office.S01E01.mkv", "Breaking.Bad.S01E01.mkv", "The.Office.S01E02.mkv"} {
		path := filepath.Join("home", "Downloads", name)
		files = append(files, media.File{Path: path, Parsed: media.Parse(path)})
	}

	// The chosen series need not be spelled like the filename.
	got := EpisodeGroupIndices(files, 0, media.Candidate{ID: 2, Kind: media.Episode, Title: "The Office (US)"})

	if !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("review group = %v, want only the files named The Office", got)
	}
}

// sharedFolderServer knows two shows, each with two episodes in season 1.
func sharedFolderServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		body := `{"results":[]}`
		switch request.URL.Path {
		case "/search/tv":
			switch request.URL.Query().Get("query") {
			case "Breaking Bad":
				body = `{"results":[{"id":1,"name":"Breaking Bad"}]}`
			case "The Office":
				body = `{"results":[{"id":2,"name":"The Office"}]}`
			case "Ambiguous":
				body = `{"results":[{"id":3,"name":"Ambiguous"},{"id":4,"name":"Ambiguous"}]}`
			}
		case "/tv/1/season/1":
			body = `{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1},{"name":"Cat","season_number":1,"episode_number":2}]}`
		case "/tv/2/season/1":
			body = `{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1},{"name":"Diversity Day","season_number":1,"episode_number":2}]}`
		default:
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestMatchKeepsDifferentShowsInOneFolderApart(t *testing.T) {
	server := sharedFolderServer(t)
	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	var files []media.File
	for _, name := range []string{
		"Breaking.Bad.S01E01.mkv", "The.Office.S01E02.mkv", "Ambiguous.S01E01.mkv", "Unknown.S01E01.mkv", "Breaking.Bad.S01E02.mkv",
	} {
		path := filepath.Join("home", "Downloads", name)
		files = append(files, media.File{Path: path, Parsed: media.Parse(path)})
	}

	got := engine.Match(context.Background(), files, options)

	for index, want := range map[int]string{
		0: "Breaking Bad - S01E01 - Pilot.mkv",
		1: "The Office - S01E02 - Diversity Day.mkv",
		4: "Breaking Bad - S01E02 - Cat.mkv",
	} {
		if got[index].Status != media.Ready || got[index].Proposed != want {
			t.Errorf("%s = %s %q, want %q", got[index].Path, got[index].Status, got[index].Proposed, want)
		}
	}
	if got[2].Status != media.Review || len(got[2].Candidates) != 2 {
		t.Errorf("ambiguous show = %s with %d candidates, want review with its own 2", got[2].Status, len(got[2].Candidates))
	}
	if got[3].Status != media.Unmatched || len(got[3].Candidates) != 0 {
		t.Errorf("unknown show = %s with %d candidates, want unmatched", got[3].Status, len(got[3].Candidates))
	}
}

func TestMatchDoesNotLetAFolderOverrideTheFilenameTitle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		body := `{"results":[]}`
		switch request.URL.Path {
		case "/search/tv":
			switch request.URL.Query().Get("query") {
			case "Downloads":
				body = `{"results":[{"id":1,"name":"Downloads"}]}`
			case "Breaking Bad":
				body = `{"results":[{"id":2,"name":"Breaking Bad"}]}`
			case "Office US":
				body = `{"results":[{"id":3,"name":"The Office"}]}`
			case "Bad":
				body = `{"results":[{"id":4,"name":"Bad Show"},{"id":2,"name":"Breaking Bad"}]}`
			}
		case "/tv/1/season/1", "/tv/2/season/1", "/tv/3/season/1":
			body = `{"episodes":[{"name":"Pilot","season_number":1,"episode_number":1}]}`
		default:
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write([]byte(body))
	}))
	defer server.Close()
	options := settings.Defaults()
	options.TMDBToken = "token"

	type result struct {
		path     string
		status   media.Status
		proposed string
	}
	for name, want := range map[string][]result{
		"filename names another show": {
			{filepath.Join("Downloads", "Breaking.Bad.S01E01.mkv"), media.Ready, "Breaking Bad - S01E01 - Pilot.mkv"},
		},
		"filename only resembles another show": {
			{filepath.Join("Downloads", "Office.US.S01E01.mkv"), media.Review, ""},
		},
		"filename without results uses the folder": {
			{filepath.Join("Breaking Bad", "xyz.S01E01.mkv"), media.Ready, "Breaking Bad - S01E01 - Pilot.mkv"},
		},
		"filename results include the folder's show": {
			{filepath.Join("Breaking Bad", "Bad.S01E01.mkv"), media.Ready, "Breaking Bad - S01E01 - Pilot.mkv"},
		},
		"folder match does not spread to another show": {
			{filepath.Join("Downloads", "Downloads.S01E01.mkv"), media.Ready, "Downloads - S01E01 - Pilot.mkv"},
			{filepath.Join("Downloads", "Breaking.Bad.S01E01.mkv"), media.Ready, "Breaking Bad - S01E01 - Pilot.mkv"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
			var files []media.File
			for _, file := range want {
				files = append(files, media.File{Path: file.path, Parsed: media.Parse(file.path)})
			}
			for index, got := range engine.Match(context.Background(), files, options) {
				if got.Status != want[index].status || got.Proposed != want[index].proposed {
					t.Errorf("%s = %s %q (%s), want %s %q", got.Path, got.Status, got.Proposed, got.Message, want[index].status, want[index].proposed)
				}
				if got.Status == media.Review && len(got.Candidates) != 2 {
					t.Errorf("%s has %d candidates, want the folder's and the filename's", got.Path, len(got.Candidates))
				}
			}
		})
	}
}

// showSearchEngine answers TV searches from results by query. Every show has an
// episode 1 called Pilot in seasons 0 and 1.
func showSearchEngine(t *testing.T, results map[string]string) *Matcher {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/search/tv" {
			_, _ = writer.Write([]byte(`{"results":[` + results[request.URL.Query().Get("query")] + `]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"seasons":[{"season_number":1,"episode_count":1}],"episodes":[{"name":"Pilot","episode_number":1}]}`))
	}))
	t.Cleanup(server.Close)
	return New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
}

func parsedFile(elements ...string) media.File {
	path := filepath.Join(elements...)
	return media.File{Path: path, Parsed: media.Parse(path)}
}

func TestMatchIgnoresASubfolderNameWhenTheFilenameHasNoTitle(t *testing.T) {
	engine := showSearchEngine(t, map[string]string{
		"Breaking Bad": `{"id":1,"name":"Breaking Bad"}`,
		"Specials":     `{"id":2,"name":"The Specials"}`,
		"Disc 1":       `{"id":3,"name":"Disc"}`,
		"Staffel 1":    `{"id":4,"name":"Die Staffel"}`,
	})
	for _, file := range []media.File{
		parsedFile("Breaking Bad", "Specials", "S00E01.mkv"),
		parsedFile("Breaking Bad", "Disc 1", "S01E01.mkv"),
		parsedFile("Breaking Bad", "Staffel 1", "S01E01.mkv"),
		parsedFile("Breaking Bad", "Disc 1", "1.mkv"),
	} {
		got := engine.Match(context.Background(), []media.File{file}, settings.Defaults())[0]
		if got.Status != media.Ready || got.Candidate.ID != 1 {
			t.Errorf("%s = %s %q (%s), want Breaking Bad", got.Path, got.Status, got.Proposed, got.Message)
		}
	}
}

func TestMatchTrustsTheShowFolderAboveATaggedSeasonFolder(t *testing.T) {
	engine := showSearchEngine(t, map[string]string{
		"Breaking Bad": `{"id":1,"name":"Breaking Bad"}`,
		"Pilot":        `{"id":2,"name":"Pilot"}`,
	})
	for _, folder := range []string{"Season 1", "Season.01.1080p.BluRay", "Season 1 [1080p]", "S01 {x265}", "Season 1 Web"} {
		file := parsedFile("Breaking Bad", folder, "Pilot.S01E01.mkv")
		got := engine.Match(context.Background(), []media.File{file}, settings.Defaults())[0]
		if got.Status != media.Ready || got.Candidate.ID != 1 {
			t.Errorf("%s = %s %q (%s), want Breaking Bad", got.Path, got.Status, got.Proposed, got.Message)
		}
	}
}

func TestReviewGroupKeepsReadyFilesWithAnotherTitle(t *testing.T) {
	ready := func(file media.File) media.File {
		file.Status = media.Ready
		return file
	}
	reviewed := func(file media.File) media.File {
		file.Reviewed = media.TitleID{ID: 9, Kind: media.Episode}
		return ready(file)
	}
	downloads := media.Candidate{ID: 1, Kind: media.Episode, Title: "Downloads"}
	show := media.Candidate{ID: 2, Kind: media.Episode, Title: "Show"}
	for name, test := range map[string]struct {
		files     []media.File
		candidate media.Candidate
		want      []int
	}{
		"ready file of another show": {
			[]media.File{
				parsedFile("Downloads", "Office.US.S01E01.mkv"),
				ready(parsedFile("Downloads", "Breaking.Bad.S01E01.mkv")),
			}, downloads, []int{0},
		},
		"ready file sharing its title with an unresolved one": {
			[]media.File{
				parsedFile("Downloads", "Office.US.S01E01.mkv"),
				ready(parsedFile("Downloads", "Breaking.Bad.S01E01.mkv")),
				parsedFile("Downloads", "Breaking.Bad.S01E09.mkv"),
			}, downloads, []int{0, 2},
		},
		"unresolved files in a show folder": {
			[]media.File{
				parsedFile("Show", "One.S01E01.mkv"),
				parsedFile("Show", "Two.S01E02.mkv"),
			}, show, []int{0, 1},
		},
		"ready files that belong to the show": {
			[]media.File{
				parsedFile("Show", "Season 1", "One.S01E01.mkv"),
				ready(parsedFile("Show", "Season 1", "Two.S01E02.mkv")),
				ready(parsedFile("Show", "Show.S01E03.mkv")),
				ready(parsedFile("Show", "S01E04.mkv")),
			}, show, []int{0, 1, 2, 3},
		},
		"ready files sharing a reviewed choice": {
			[]media.File{
				reviewed(parsedFile("Show", "One.S01E01.mkv")),
				reviewed(parsedFile("Show", "Two.S01E02.mkv")),
			}, show, []int{0, 1},
		},
		"ready files sharing an ID": {
			[]media.File{
				ready(parsedFile("Show {tmdb-5}", "One.S01E01.mkv")),
				ready(parsedFile("Show {tmdb-5}", "Two.S01E02.mkv")),
			}, show, []int{0, 1},
		},
		"ready file with the selected title": {
			[]media.File{
				parsedFile("Downloads", "Office.US.S01E01.mkv"),
				ready(parsedFile("Downloads", "Office.US.S01E02.mkv")),
			}, downloads, []int{0, 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := EpisodeGroupIndices(test.files, 0, test.candidate)
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				t.Errorf("group = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReviewListsTheFilenameCandidatesFirst(t *testing.T) {
	var many []string
	for id := 100; id < 120; id++ {
		many = append(many, fmt.Sprintf(`{"id":%d,"name":"Result %d"}`, id, id))
	}
	inexact := strings.Join(many, ",")
	engine := showSearchEngine(t, map[string]string{
		"Downloads": `{"id":1,"name":"Downloads"}`,
		"Incoming":  inexact,
		"Office US": `{"id":3,"name":"The Office"}`,
		"Twins":     `{"id":4,"name":"Twins"},{"id":5,"name":"Twins"}`,
		"One":       inexact,
	})
	for _, test := range []struct {
		name    string
		file    media.File
		first   int
		visible []int
	}{
		{"overruled folder", parsedFile("Downloads", "Office.US.S01E01.mkv"), 3, []int{3, 1}},
		{"folder with many results", parsedFile("Incoming", "Office.US.S01E01.mkv"), 3, []int{3, 100}},
		{"ambiguous show folder", parsedFile("Twins", "One.S01E01.mkv"), 100, []int{4, 5}},
		{"ambiguous show with a season folder", parsedFile("Twins", "Season 1", "One.S01E01.mkv"), 4, []int{4, 5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := engine.Match(context.Background(), []media.File{test.file}, settings.Defaults())[0]
			if got.Status != media.Review || len(got.Candidates) == 0 || got.Candidates[0].ID != test.first {
				t.Fatalf("%s = %s with %+v, want review starting with %d", got.Path, got.Status, got.Candidates, test.first)
			}
			// The review window shows ten candidates.
			shown := got.Candidates[:min(10, len(got.Candidates))]
			for _, id := range test.visible {
				if !slices.ContainsFunc(shown, func(candidate media.Candidate) bool { return candidate.ID == id }) {
					t.Errorf("candidate %d is not among the first ten", id)
				}
			}
		})
	}
}

func TestMatchSearchesAFailingFilenameTitleOnce(t *testing.T) {
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Query().Get("query") == "Downloads" {
			_, _ = writer.Write([]byte(`{"results":[{"id":1,"name":"Downloads"}]}`))
			return
		}
		searches.Add(1)
		http.Error(writer, `{"status_message":"bad request"}`, http.StatusBadRequest)
	}))
	defer server.Close()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	file := parsedFile("Downloads", "Breaking.Bad.S01E01.mkv")

	got := engine.Match(context.Background(), []media.File{file}, settings.Defaults())[0]

	if got.Status != media.Review || len(got.Candidates) != 1 {
		t.Errorf("status = %s with %d candidates, want review with the folder's", got.Status, len(got.Candidates))
	}
	if searches.Load() != 1 {
		t.Errorf("filename title searched %d times, want 1", searches.Load())
	}
}

func TestMatchKeepsShowsInFoldersNamedAfterAReleaseTagApart(t *testing.T) {
	server := sharedFolderServer(t)
	options := settings.Defaults()
	options.TMDBToken = "token"
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	var files []media.File
	for _, path := range []string{
		filepath.Join("Breaking Bad", "Multi", "S01E01.mkv"),
		filepath.Join("The Office", "Multi", "S01E02.mkv"),
	} {
		files = append(files, media.File{Path: path, Parsed: media.Parse(path)})
	}

	got := engine.Match(context.Background(), files, options)

	for index, want := range []string{
		"Breaking Bad - S01E01 - Pilot.mkv",
		"The Office - S01E02 - Diversity Day.mkv",
	} {
		if got[index].Status != media.Ready || got[index].Proposed != want {
			t.Errorf("%s = %s %q, want %q", got[index].Path, got[index].Status, got[index].Proposed, want)
		}
	}
}
