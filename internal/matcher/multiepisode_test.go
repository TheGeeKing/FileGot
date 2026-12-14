package matcher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func multiEpisodeServer(t *testing.T, shows string, seasonLoads *atomic.Int32) *Matcher {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/tv":
			_, _ = writer.Write([]byte(shows))
		case "/tv/2/season/1":
			seasonLoads.Add(1)
			_, _ = writer.Write([]byte(`{"episodes":[
				{"id":1,"name":"Pilot","season_number":1,"episode_number":1},
				{"id":2,"name":"Second Episode","season_number":1,"episode_number":2},
				{"id":3,"name":"Third Episode","season_number":1,"episode_number":3}
			]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	return New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
}

// multiFile is a discovered file holding the given season 1 episodes.
func multiFile(path string, episodes ...int) media.File {
	return media.File{Path: path, Parsed: media.Parsed{
		Kind: media.Episode, Query: "Show", Season: 1, Episode: episodes[0],
		Episodes: episodes, MultiEpisode: true,
	}}
}

const oneShow = `{"results":[{"id":2,"name":"Show","first_air_date":"2023-01-15"}]}`

func TestMatchCombinesEveryEpisodeOfAFile(t *testing.T) {
	var loads atomic.Int32
	engine := multiEpisodeServer(t, oneShow, &loads)
	files := []media.File{multiFile("Show.S01E01-E03.mkv", 1, 2, 3), multiFile("Show.S01E01E03.mp4", 1, 3)}

	got := engine.Match(context.Background(), files, settings.Defaults())
	for index, want := range []string{
		"Show - S01E01-E03 - Pilot + Second Episode + Third Episode.mkv",
		"Show - S01E01E03 - Pilot + Third Episode.mp4",
	} {
		if got[index].Status != media.Ready || got[index].Proposed != want {
			t.Errorf("file %d = %s %q (%s), want %q", index, got[index].Status, got[index].Proposed, got[index].Message, want)
		}
	}
}

func TestMatchLeavesIncompleteMultiEpisodeUnresolved(t *testing.T) {
	var loads atomic.Int32
	engine := multiEpisodeServer(t, oneShow, &loads)
	files := []media.File{multiFile("Show.S01E02-E04.mkv", 2, 3, 4)}

	got := engine.Match(context.Background(), files, settings.Defaults())
	if got[0].Status != media.Error || got[0].Proposed != "" || got[0].Message != "TMDB season 1 has no episode 4" {
		t.Fatalf("file = %s %q (%s)", got[0].Status, got[0].Proposed, got[0].Message)
	}
}

func TestMatchAmbiguousMultiEpisodeRequiresReview(t *testing.T) {
	var loads atomic.Int32
	engine := multiEpisodeServer(t, `{"results":[
		{"id":2,"name":"Show","first_air_date":"2023-01-15"},
		{"id":9,"name":"Show","first_air_date":"1999-01-15"}
	]}`, &loads)
	files := []media.File{multiFile("Show.S01E01E02.mkv", 1, 2)}

	got := engine.Match(context.Background(), files, settings.Defaults())
	if got[0].Status != media.Review || got[0].Proposed != "" || loads.Load() != 0 {
		t.Fatalf("file = %s %q, season loads = %d", got[0].Status, got[0].Proposed, loads.Load())
	}

	resolved := engine.ResolveGroup(context.Background(), got, []int{0}, got[0].Candidates[0], settings.Defaults())
	if want := "Show - S01E01-E02 - Pilot + Second Episode.mkv"; resolved[0].Proposed != want {
		t.Fatalf("reviewed name = %q (%s), want %q", resolved[0].Proposed, resolved[0].Message, want)
	}
}

func TestResolveRejectsAFileWithoutAnEpisodeNumber(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"episodes":[{"id":1,"name":"Special","episode_number":0}]}`))
	}))
	defer server.Close()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))

	got := engine.Resolve(context.Background(), media.File{Path: "Show.mkv"},
		media.Candidate{ID: 2, Kind: media.Episode, Title: "Show"}, settings.Defaults())
	if got.Status != media.Error || got.Proposed != "" {
		t.Fatalf("file = %s %q", got.Status, got.Proposed)
	}
}

func TestResolveCombinesEmbeddedMetadataOfEveryEpisode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/tv/2/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[
				{"id":1,"name":"One","episode_number":1,"overview":"First."},
				{"id":2,"name":"Two","episode_number":2,"overview":"Second."}
			]}`))
		case "/tv/2/season/1/episode/1/credits":
			_, _ = writer.Write([]byte(`{"crew":[{"name":"Ann","job":"Director"}]}`))
		case "/tv/2/season/1/episode/2/credits":
			_, _ = writer.Write([]byte(`{"crew":[{"name":"Ann","job":"Director"},{"name":"Bob","job":"Director"}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	engine := New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	options := settings.Defaults()
	options.WriteEmbeddedMetadata = true

	got := engine.Resolve(context.Background(), multiFile("Show.S01E01E02.mkv", 1, 2),
		media.Candidate{ID: 2, Kind: media.Episode, Title: "Show"}, options).Candidate
	if got.Overview != "First. Second." || !slices.Equal(got.Directors, []string{"Ann", "Bob"}) || got.EpisodeTMDBID != 0 {
		t.Fatalf("candidate = %+v", got)
	}
}
