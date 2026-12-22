package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/tv"
	"time"
)

func TestClientSearchAndAuthorization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := request.URL.Query().Get("year"); got != "2024" {
			t.Fatalf("year = %q", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"results":[{"id":1,"title":"Dune: Part Two","original_title":"Dune: Part Two","release_date":"2024-02-27"}]}`))
	}))
	defer server.Close()

	client := NewWithHTTPClient("secret", server.URL, server.Client())
	results, err := client.SearchMovies(context.Background(), "Dune Part Two", 2024, "en-US", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != 1 {
		t.Fatalf("unexpected results: %#v", results)
	}
}

func TestClientLoadsShowSeasonsAndEpisodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.URL.Query().Get("language"); got != "fr-FR" {
			t.Fatalf("language = %q", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/tv/42":
			_, _ = writer.Write([]byte(`{"seasons":[{"id":1,"name":"Specials","season_number":0,"episode_count":2},{"id":2,"name":"Season 1","season_number":1,"episode_count":3}]}`))
		case "/tv/42/season/1":
			_, _ = writer.Write([]byte(`{"episodes":[{"id":3,"name":"Pilot","season_number":1,"episode_number":1}]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	client := NewWithHTTPClient("secret", server.URL, server.Client())
	seasons, err := client.ShowSeasons(context.Background(), 42, "fr-FR")
	if err != nil {
		t.Fatal(err)
	}
	episodes, err := client.SeasonEpisodes(context.Background(), 42, 1, "fr-FR")
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 2 || seasons[0].SeasonNumber != 0 || len(episodes) != 1 || episodes[0].Name != "Pilot" {
		t.Fatalf("seasons=%#v episodes=%#v", seasons, episodes)
	}
}

func TestClientErrorAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = writer.Write([]byte(`{"status_message":"Invalid token"}`))
	}))
	defer server.Close()

	client := NewWithHTTPClient("bad", server.URL, server.Client())
	_, err := client.Translations(context.Background())
	apiErr, ok := err.(*Error)
	if !ok || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Translations() error = %#v", err)
	}

	blocked := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
	}))
	defer blocked.Close()
	client = NewWithHTTPClient("token", blocked.URL, &http.Client{Timeout: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Translations(ctx); err != context.Canceled {
		t.Fatalf("canceled request error = %v", err)
	}
}

func TestClientRetriesTransientFailure(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) < 2 {
			writer.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = writer.Write([]byte(`["en-US","fr-FR"]`))
	}))
	defer server.Close()

	client := NewWithHTTPClient("token", server.URL, server.Client())
	languages, err := client.Translations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(languages) != 2 || requests.Load() != 2 {
		t.Fatalf("translations=%v requests=%d", languages, requests.Load())
	}
}

func TestClientLoadsExternalIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/tv/1396/external_ids" {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write([]byte(`{"id":1396,"imdb_id":"tt0903747","tvdb_id":81189}`))
	}))
	defer server.Close()
	got, err := NewWithHTTPClient("token", server.URL, server.Client()).ShowExternalIDs(context.Background(), 1396)
	if want := (tv.ExternalIDs{IMDB: "tt0903747", TVDB: 81189}); err != nil || got != want {
		t.Errorf("external IDs = %#v, %v; want %#v", got, err, want)
	}
	if _, err := New("").ShowExternalIDs(context.Background(), 1); !errors.Is(err, ErrNoToken) {
		t.Errorf("error without a token = %v", err)
	}
}
