package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/cli"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

func TestCommandLineProposesTheSameNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body := `{"results":[]}`
		switch request.URL.Path {
		case "/search/movie":
			body = `{"results":[{"id":1,"title":"Dune","original_title":"Dune","release_date":"2021-09-15"}]}`
		case "/search/tv":
			body = `{"results":[{"id":2,"name":"Show","original_name":"Show","first_air_date":"2020-01-01"}]}`
		case "/tv/2/season/1":
			body = `{"episodes":[{"id":3,"name":"One","season_number":1,"episode_number":1},
				{"id":4,"name":"Two","season_number":1,"episode_number":2}]}`
		}
		_, _ = io.WriteString(writer, body)
	}))
	defer server.Close()

	root := t.TempDir()
	folder := filepath.Join(root, "Show", "Season 1")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	single := filepath.Join(t.TempDir(), "Dune.2021.1080p.mkv")
	for _, path := range []string{
		single, filepath.Join(folder, "Show.S01E01.mkv"), filepath.Join(folder, "02.mkv"),
		filepath.Join(root, "Unknown.Movie.1999.avi"), filepath.Join(root, "notes.txt"),
	} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	application := newTestApplication(t)
	options := application.settings.Load()
	options.MoviePattern = "{title}.{year}"
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.clientToken = "token"
	application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	application.addPathsNow([]string{single, root})
	application.tasks.Wait()
	window := make(map[string]string)
	for _, file := range application.files {
		window[file.Path] = ""
		if file.Proposed != "" {
			window[file.Path] = filepath.Join(filepath.Dir(file.Path), file.Proposed)
		}
	}

	preferences := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(preferences, []byte(`{"tmdb.token":"token","naming.movie":"{title}.{year}"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	propose := func(paths ...string) map[string]string {
		var stdout bytes.Buffer
		cli.Run(context.Background(), append([]string{"rename", "--json"}, paths...), cli.Environment{
			Stdout: &stdout, Stderr: io.Discard, Getenv: func(string) string { return "" },
			PreferencesPath: preferences, HistoryPath: filepath.Join(t.TempDir(), "history.json"),
			NewTVmaze: tvmaze.New,
			NewClient: func(token string) *tmdb.Client {
				return tmdb.NewWithHTTPClient(token, server.URL, server.Client())
			},
		})
		var report struct {
			Files []struct{ From, To string }
		}
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		names := make(map[string]string)
		for _, file := range report.Files {
			names[file.From] = file.To
		}
		return names
	}
	if got := propose(single, root); len(window) != 4 || !maps.Equal(got, window) {
		t.Fatalf("command line: %v\nwindow: %v", got, window)
	}
}
