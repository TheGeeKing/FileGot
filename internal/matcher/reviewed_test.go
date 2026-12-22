package matcher

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func TestRematchKeepsReviewedMovie(t *testing.T) {
	var down atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		title := "Crash"
		if request.URL.Query().Get("language") == "fr-FR" {
			title = "Collision"
		}
		switch {
		case down.Load():
			http.NotFound(writer, request)
		case request.URL.Path == "/search/movie":
			_, _ = fmt.Fprintf(writer, `{"results":[
				{"id":1,"title":%[1]q,"original_title":"Crash","release_date":"1996-07-17"},
				{"id":2,"title":%[1]q,"original_title":"Crash","release_date":"2004-09-10"}
			]}`, title)
		case request.URL.Path == "/movie/1":
			_, _ = fmt.Fprintf(writer, `{"id":1,"title":%q,"original_title":"Crash","release_date":"1996-07-17"}`, title)
		case request.URL.Path == "/movie/2":
			_, _ = fmt.Fprintf(writer, `{"id":2,"title":%q,"original_title":"Crash","release_date":"2004-09-10"}`, title)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	options := settings.Defaults()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	files := engine.Match(ctx, []media.File{{Path: "Crash.mkv", Parsed: media.Parse("Crash.mkv")}}, options)
	if files[0].Status != media.Review {
		t.Fatalf("first match = %#v, want review", files[0])
	}
	candidates := files[0].Candidates
	check := func(step string, id int, proposed string) {
		t.Helper()
		if files[0].Status != media.Ready || files[0].Candidate.ID != id || files[0].Proposed != proposed {
			t.Fatalf("%s: status = %s, candidate = %d, proposed = %q; want ready, %d, %q",
				step, files[0].Status, files[0].Candidate.ID, files[0].Proposed, id, proposed)
		}
	}

	files = engine.ResolveGroup(ctx, files, []int{0}, candidates[1], options)
	files = engine.Match(ctx, files, options)
	check("rematch", 2, "Crash (2004).mkv")

	options.Language = "fr-FR"
	files = engine.Match(ctx, files, options)
	check("rematch in another language", 2, "Collision (2004).mkv")

	files = engine.ResolveGroup(ctx, files, []int{0}, candidates[0], options)
	files = engine.Match(ctx, files, options)
	check("rematch after another review", 1, "Collision (1996).mkv")

	down.Store(true)
	options.Language = "de-DE"
	files = engine.Match(ctx, files, options)
	check("rematch while TMDB fails", 1, "Collision (1996).mkv")
	if !strings.Contains(files[0].Message, "could not refresh the reviewed match") {
		t.Errorf("message = %q, want the failure", files[0].Message)
	}

	down.Store(false)
	files = engine.Match(ctx, files, options)
	check("rematch once TMDB is back", 1, "Crash (1996).mkv")
	if files[0].Message != "" {
		t.Errorf("message = %q, want none", files[0].Message)
	}
}

func TestReviewedEpisodeIsKeptAndStillHelpsRelatedFiles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/tv":
			if request.URL.Query().Get("query") == "Folder Show" {
				_, _ = writer.Write([]byte(`{"results":[{"id":2,"name":"Folder Show"}]}`))
				return
			}
			_, _ = writer.Write([]byte(`{"results":[{"id":8,"name":"Release"},{"id":9,"name":"Release"}]}`))
		case "/tv/9":
			_, _ = writer.Write([]byte(`{"id":9,"name":"Release"}`))
		case "/tv/2/season/1", "/tv/9/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[
				{"name":"One","season_number":1,"episode_number":1},
				{"name":"Two","season_number":1,"episode_number":2}
			]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	options := settings.Defaults()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	first := filepath.Join("library", "Folder Show", "Season 1", "Release.S01E01.mkv")
	files := engine.ResolveGroup(ctx, []media.File{{Path: first, Parsed: media.Parse(first)}}, []int{0},
		media.Candidate{ID: 9, Kind: media.Episode, Title: "Release"}, options)
	// Only the folder of the reviewed file identifies the show of this one.
	files = append(files, media.File{Path: "Release.S01E02.mkv", Parsed: media.Parse("Release.S01E02.mkv")})

	files = engine.Match(ctx, files, options)

	if files[0].Status != media.Ready || files[0].Candidate.ID != 9 || files[0].Parsed.Query != "Release" {
		t.Errorf("reviewed episode = %#v, want the chosen series", files[0])
	}
	if files[1].Status != media.Ready || files[1].Candidate.ID != 2 {
		t.Errorf("related episode = %#v, want the series named by the reviewed file's folder", files[1])
	}
}

func TestReviewedEpisodeIsKeptWhenRelatedFilesNeedReview(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/tv":
			_, _ = writer.Write([]byte(`{"results":[{"id":8,"name":"Show"},{"id":9,"name":"Show"}]}`))
		case "/tv/9":
			_, _ = writer.Write([]byte(`{"id":9,"name":"Show"}`))
		case "/tv/9/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"One","season_number":1,"episode_number":1}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	options := settings.Defaults()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	files := engine.ResolveGroup(ctx, []media.File{{Path: "Show.S01E01.mkv", Parsed: media.Parse("Show.S01E01.mkv")}}, []int{0},
		media.Candidate{ID: 9, Kind: media.Episode, Title: "Show"}, options)
	files = append(files, media.File{Path: "Show.S01E02.mkv", Parsed: media.Parse("Show.S01E02.mkv")})

	files = engine.Match(ctx, files, options)

	if files[0].Status != media.Ready || files[0].Candidate.ID != 9 {
		t.Errorf("reviewed episode = %#v, want the chosen series", files[0])
	}
	if files[1].Status != media.Review || len(files[1].Candidates) != 2 {
		t.Errorf("related episode = %#v, want review", files[1])
	}
}

// newGhostsMatcher serves three series named Ghosts, each with two episodes.
// A search is ambiguous, and season requests fail while down is set.
func newGhostsMatcher(t *testing.T, down *atomic.Bool) *Matcher {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		var id int
		if request.URL.Path == "/search/tv" {
			_, _ = writer.Write([]byte(`{"results":[{"id":5,"name":"Ghosts"},{"id":8,"name":"Ghosts"},{"id":9,"name":"Ghosts"}]}`))
		} else if down.Load() {
			http.NotFound(writer, request)
		} else if strings.HasSuffix(request.URL.Path, "/season/1") {
			_, _ = writer.Write([]byte(`{"episodes":[
				{"name":"One","season_number":1,"episode_number":1},
				{"name":"Two","season_number":1,"episode_number":2}
			]}`))
		} else if _, err := fmt.Sscanf(request.URL.Path, "/tv/%d", &id); err == nil {
			_, _ = fmt.Fprintf(writer, `{"id":%d,"name":"Ghosts"}`, id)
		} else {
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	return New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
}

func mediaFiles(paths ...string) []media.File {
	files := make([]media.File, len(paths))
	for index, path := range paths {
		files[index] = media.File{Path: path, Parsed: media.Parse(path)}
	}
	return files
}

// review chooses the series id for the file at index, as the Review dialog does.
func review(engine *Matcher, files []media.File, index, id int) []media.File {
	candidate := media.Candidate{ID: id, Kind: media.Episode, Title: "Ghosts"}
	return engine.ResolveGroup(context.Background(), files,
		EpisodeGroupIndices(files, index, candidate), candidate, settings.Defaults())
}

func checkSeries(t *testing.T, step string, files []media.File, ids ...int) {
	t.Helper()
	for index, id := range ids {
		if files[index].Status != media.Ready || files[index].Candidate.ID != id {
			t.Errorf("%s: %s is %s with series %d (%s), want ready with %d", step, files[index].Path,
				files[index].Status, files[index].Candidate.ID, files[index].Message, id)
		}
	}
}

func TestMatchFollowsTheOwnIDOfARelatedEpisode(t *testing.T) {
	engine := newGhostsMatcher(t, new(atomic.Bool))
	for range 20 {
		files := engine.Match(context.Background(), mediaFiles(
			filepath.Join("a", "Ghosts.S01E01.mkv"), filepath.Join("b {tmdb-5}", "Ghosts.S01E02.mkv"),
		), settings.Defaults())
		if files[0].Status != media.Review {
			t.Fatalf("ambiguous episode = %s, want review", files[0].Status)
		}
		checkSeries(t, "match", files[1:], 5)
	}
}

func TestReviewLeavesRelatedFilesWithTheirOwnID(t *testing.T) {
	ctx, options := context.Background(), settings.Defaults()
	engine := newGhostsMatcher(t, new(atomic.Bool))
	files := engine.Match(ctx, mediaFiles(
		filepath.Join("a", "Ghosts.S01E01.mkv"), filepath.Join("b {tmdb-5}", "Ghosts.S01E02.mkv"),
	), options)

	files = review(engine, files, 0, 9)
	checkSeries(t, "review", files, 9, 5)
	files = engine.Match(ctx, files, options)
	checkSeries(t, "rematch", files, 9, 5)
	files = review(engine, files, 1, 8)
	if files[1].Candidate.ID != 8 {
		t.Errorf("reviewed file with an ID has series %d, want 8", files[1].Candidate.ID)
	}
}

func TestReviewReplacesASharedWrongID(t *testing.T) {
	ctx, options := context.Background(), settings.Defaults()
	engine := newGhostsMatcher(t, new(atomic.Bool))
	folder := "Ghosts {tmdb-5}"
	files := engine.Match(ctx, mediaFiles(
		filepath.Join(folder, "Ghosts.S01E01.mkv"), filepath.Join(folder, "Ghosts.S01E02.mkv"),
	), options)

	files = engine.Match(ctx, review(engine, files, 0, 9), options)
	checkSeries(t, "rematch", files, 9, 9)
}

func TestFailedReviewKeepsTheChosenSeries(t *testing.T) {
	var down atomic.Bool
	ctx, options := context.Background(), settings.Defaults()
	engine := newGhostsMatcher(t, &down)
	files := engine.Match(ctx, mediaFiles("Ghosts.S01E01.mkv", "Ghosts.S01E02.mkv", "Ghosts.S01E03.mkv"), options)

	down.Store(true)
	files = review(engine, files, 0, 9)
	for _, file := range files {
		if file.Status != media.Error || file.Candidate.ID != 0 {
			t.Fatalf("review while TMDB fails = %#v, want an error without a match", file)
		}
	}
	files = engine.Match(ctx, files, options)
	if files[0].Status != media.Error {
		t.Errorf("rematch while TMDB fails: status = %s, want error", files[0].Status)
	}
	down.Store(false)
	files = engine.Match(ctx, files, options)
	checkSeries(t, "rematch", files, 9, 9)
	if files[2].Status != media.Error || !strings.Contains(files[2].Message, "no episode 3") {
		t.Errorf("missing episode = %s (%s), want its current error", files[2].Status, files[2].Message)
	}
}

func TestReviewLeavesOtherReviewedChoices(t *testing.T) {
	ctx, options := context.Background(), settings.Defaults()
	engine := newGhostsMatcher(t, new(atomic.Bool))
	files := engine.Match(ctx, mediaFiles("Ghosts.S01E01.mkv", "Ghosts.S01E02.mkv"), options)
	files = review(engine, files, 0, 9)
	files = append(files, mediaFiles(filepath.Join("new", "Ghosts.S01E01.mkv"))...)

	files = review(engine, files, 2, 8)
	checkSeries(t, "review of a later file", files, 9, 9, 8)

	files = review(engine, files, 0, 5)
	checkSeries(t, "another review of the first files", files, 5, 5, 8)
}
