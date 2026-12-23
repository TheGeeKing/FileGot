package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

const savedToken = "saved-secret-token"

// fixture is a media folder, a configuration folder and a fake TMDB server.
type fixture struct {
	t             *testing.T
	root          string
	media         string
	movies, shows string
	env           Environment
	variables     map[string]string
	preferences   map[string]any
	stdout        bytes.Buffer
	stderr        bytes.Buffer
	// authorization is what the last TMDB request sent.
	authorization atomic.Value
	// intercept may answer a TMDB request itself.
	intercept func(http.ResponseWriter, *http.Request) bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{
		t: t, root: root, media: filepath.Join(root, "media"),
		movies: filepath.Join(root, "Movies"), shows: filepath.Join(root, "TV"),
		variables: map[string]string{}, preferences: map[string]any{"tmdb.token": savedToken},
	}
	for _, directory := range []string{f.media, f.movies, f.shows} {
		if err := os.Mkdir(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	f.env = Environment{
		Stdout: &f.stdout, Stderr: &f.stderr,
		Getenv:          func(name string) string { return f.variables[name] },
		PreferencesPath: filepath.Join(root, "config", "preferences.json"),
		HistoryPath:     filepath.Join(root, "config", "FileGot", "history.json"),
		NewClient: func(token string) *tmdb.Client {
			return tmdb.NewWithHTTPClient(token, server.URL, server.Client())
		},
		NewTVmaze: func() *tvmaze.Client { return tvmaze.NewWithHTTPClient(server.URL, server.Client()) },
	}
	return f
}

func (f *fixture) serve(writer http.ResponseWriter, request *http.Request) {
	f.authorization.Store(request.Header.Get("Authorization"))
	if f.intercept != nil && f.intercept(writer, request) {
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	body := `{"results":[]}`
	switch query := request.URL.Query().Get("query"); request.URL.Path {
	case "/search/movie":
		switch query {
		case "Dune":
			body = `{"results":[{"id":1,"title":"Dune","original_title":"Dune","release_date":"2021-09-15"}]}`
		case "Twins":
			body = `{"results":[{"id":5,"title":"Twins","release_date":"1988-12-08"},{"id":6,"title":"Twins","release_date":"1925-01-01"}]}`
		}
	case "/search/tv":
		if query == "Show" {
			body = `{"results":[{"id":2,"name":"Show","original_name":"Show","first_air_date":"2020-01-01"}]}`
		}
	case "/tv/2/season/1":
		body = `{"episodes":[{"id":3,"name":"One","season_number":1,"episode_number":1,"air_date":"2020-02-03"}]}`
	default:
		http.NotFound(writer, request)
		return
	}
	_, _ = io.WriteString(writer, body)
}

// file creates a media file whose content is its own name.
func (f *fixture) file(name string) string {
	f.t.Helper()
	path := filepath.Join(f.media, name)
	if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return path
}

// configure writes the preferences once, as the window would.
func (f *fixture) configure() {
	f.t.Helper()
	if f.preferences != nil {
		data, err := json.Marshal(f.preferences)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(f.env.PreferencesPath), 0o700); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(f.env.PreferencesPath, data, 0o600); err != nil {
			f.t.Fatal(err)
		}
		f.preferences = nil
	}
}

func (f *fixture) runContext(ctx context.Context, args ...string) int {
	f.t.Helper()
	f.configure()
	f.stdout.Reset()
	f.stderr.Reset()
	return Run(ctx, args, f.env)
}

func (f *fixture) run(args ...string) int {
	f.t.Helper()
	return f.runContext(context.Background(), args...)
}

// succeed runs a command that must exit with zero.
func (f *fixture) succeed(args ...string) {
	f.t.Helper()
	if code := f.run(args...); code != 0 {
		f.t.Fatalf("%v exited with %d\nstdout: %s\nstderr: %s", args, code, &f.stdout, &f.stderr)
	}
}

// report decodes stdout, which must hold one JSON document and nothing else.
func (f *fixture) report() report {
	f.t.Helper()
	decoder := json.NewDecoder(strings.NewReader(f.stdout.String()))
	decoder.DisallowUnknownFields()
	var result report
	if err := decoder.Decode(&result); err != nil {
		f.t.Fatalf("stdout is not a JSON report: %v\n%s", err, &f.stdout)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		f.t.Fatalf("stdout has more than one document: %s", &f.stdout)
	}
	if strings.ContainsRune(f.stdout.String(), '\x1b') {
		f.t.Fatal("JSON contains terminal formatting")
	}
	return result
}

// tree lists everything below the root with its content and modification time.
func (f *fixture) tree() map[string]string {
	f.t.Helper()
	entries := make(map[string]string)
	err := filepath.WalkDir(f.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil || entry.IsDir() {
			entries[path] = "folder"
			return err
		}
		content, err := os.ReadFile(path)
		entries[path] = info.ModTime().String() + string(content)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func (f *fixture) assertUnchanged(before map[string]string) {
	f.t.Helper()
	if after := f.tree(); !maps.Equal(before, after) {
		f.t.Fatalf("the filesystem changed\nbefore: %v\nafter: %v", before, after)
	}
}

func (f *fixture) assertContent(path, want string) {
	f.t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		f.t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func assertRows(t *testing.T, got []row, want ...row) {
	t.Helper()
	byPath := func(a, b row) int { return strings.Compare(a.From, b.From) }
	slices.SortFunc(got, byPath)
	slices.SortFunc(want, byPath)
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %+v\nwant %+v", got, want)
	}
}

func TestRenameAppliesOnlyWithApply(t *testing.T) {
	f := newFixture(t)
	movie, episode := f.file("Dune.2021.1080p.mkv"), f.file("Show.S01E01.mkv")
	named := filepath.Join(f.media, "Dune (2021).mkv")
	f.configure()
	before := f.tree()

	f.succeed("rename", "--json", f.media)
	f.assertUnchanged(before)
	want := []row{
		{From: movie, To: named, Status: "ready"},
		{From: episode, To: filepath.Join(f.media, "Show - S01E01 - One.mkv"), Status: "ready"},
	}
	result := f.report()
	if result.Command != "rename" || result.Applied {
		t.Fatalf("report = %+v", result)
	}
	assertRows(t, result.Files, want...)

	// Flags are accepted after the paths too.
	f.succeed("rename", f.media, "--json", "--apply")
	result = f.report()
	for index := range want {
		want[index].Status = "done"
	}
	if !result.Applied {
		t.Fatalf("report = %+v", result)
	}
	assertRows(t, result.Files, want...)
	f.assertContent(named, "Dune.2021.1080p.mkv")

	f.succeed("rename", "--json", "--apply", named)
	result = f.report()
	if result.Applied {
		t.Fatal("a rename without changes was applied")
	}
	assertRows(t, result.Files, row{From: named, Status: "unchanged"})
}

func TestOrganizeMovesIntoLibraries(t *testing.T) {
	f := newFixture(t)
	f.preferences["library.movie"], f.preferences["library.tv"] = f.movies, f.shows
	f.preferences["behavior.set_file_dates"] = true
	movie, episode := f.file("Dune.2021.mkv"), f.file("Show.S01E01.mkv")
	moved := filepath.Join(f.shows, "Show (2020)", "Season 01", "Show - S01E01 - One.mkv")
	f.configure()
	before := f.tree()
	f.succeed("organize", movie, episode)
	f.assertUnchanged(before)
	if !strings.Contains(f.stdout.String(), moved) {
		t.Fatalf("the destination is not shown: %s", &f.stdout)
	}

	f.succeed("organize", "--apply", movie, episode)
	f.assertContent(moved, "Show.S01E01.mkv")
	f.assertContent(filepath.Join(f.movies, "Dune (2021)", "Dune (2021).mkv"), "Dune.2021.mkv")
	info, err := os.Stat(moved)
	if want := time.Date(2020, 2, 3, 12, 0, 0, 0, time.Local); err != nil || !info.ModTime().Equal(want) {
		t.Fatalf("modified %v, want %v (%v)", info.ModTime(), want, err)
	}

	f.succeed("organize", "--apply", "--json", moved)
	assertRows(t, f.report().Files, row{From: moved, Status: "unchanged"})
}

func TestAnyUnresolvedFileBlocksEverything(t *testing.T) {
	for _, test := range []struct{ name, file, status string }{
		{"ambiguous", "Twins.mkv", "review"},
		{"unknown", "Nothing.Like.This.2001.mkv", "unmatched"},
		{"missing episode", "Show.S01E09.mkv", "error"},
		{"unsupported numbering", "Show.S01E01-S02E01.mkv", "unsupported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			f.preferences["library.movie"], f.preferences["library.tv"] = f.movies, f.shows
			f.file("Dune.2021.mkv")
			unresolved := f.file(test.file)
			f.configure()
			before := f.tree()
			for _, command := range []string{"rename", "organize"} {
				if code := f.run(command, "--json", "--apply", f.media); code != 1 {
					t.Fatalf("%s exited with %d: %s", command, code, &f.stderr)
				}
				f.assertUnchanged(before)
				result := f.report()
				index := slices.IndexFunc(result.Files, func(file row) bool { return file.From == unresolved })
				if index < 0 || result.Files[index].Status != test.status || result.Files[index].Message == "" {
					t.Fatalf("files = %+v", result.Files)
				}
				if result.Applied || result.Error == "" || f.stderr.Len() == 0 {
					t.Fatalf("report = %+v, stderr = %q", result, &f.stderr)
				}
				if code := f.run(command, f.media); code != 1 {
					t.Fatalf("the preview of %s exited with %d", command, code)
				}
			}
		})
	}
}

func TestConflictingDestinationsBlockEverything(t *testing.T) {
	t.Run("two files", func(t *testing.T) {
		f := newFixture(t)
		f.file("Dune.2021.mkv")
		f.file("Dune.2021.720p.mkv")
		f.file("Show.S01E01.mkv")
		f.assertRenameRefused("duplicate destination")
	})
	t.Run("existing file", func(t *testing.T) {
		f := newFixture(t)
		f.file("Dune.2021.mkv")
		f.file("Dune (2021).mkv")
		f.file("Show.S01E01.mkv")
		f.assertRenameRefused("already exists")
	})
}

func (f *fixture) assertRenameRefused(message string) {
	f.t.Helper()
	f.configure()
	before := f.tree()
	for _, args := range [][]string{{"rename", f.media}, {"rename", "--apply", f.media}} {
		if code := f.run(args...); code != 1 || !strings.Contains(f.stderr.String(), message) {
			f.t.Fatalf("%v exited with %d: %s", args, code, &f.stderr)
		}
		f.assertUnchanged(before)
	}
}

func TestOrganizeRefusesMediaWithoutLibrary(t *testing.T) {
	f := newFixture(t)
	f.preferences["library.movie"] = f.movies
	f.file("Dune.2021.mkv")
	episode := f.file("Show.S01E01.mkv")
	f.configure()
	before := f.tree()
	if code := f.run("organize", "--apply", "--json", f.media); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	f.assertUnchanged(before)
	for _, file := range f.report().Files {
		if file.From == episode && (file.Status != "unsupported" || !strings.Contains(file.Message, "library")) {
			t.Fatalf("episode = %+v", file)
		}
	}
}

func TestUndoRevertsTheMostRecentBatch(t *testing.T) {
	f := newFixture(t)
	f.preferences["library.movie"] = f.movies
	movie, episode := f.file("Dune.2021.mkv"), f.file("Show.S01E01.mkv")
	f.succeed("rename", "--apply", episode)
	f.succeed("organize", "--apply", movie)
	organized := filepath.Join(f.movies, "Dune (2021)", "Dune (2021).mkv")
	before := f.tree()

	f.succeed("undo", "--json")
	f.assertUnchanged(before)
	result := f.report()
	if result.Applied || result.Batch == nil || result.Batch.ID == "" {
		t.Fatalf("report = %+v", result)
	}
	assertRows(t, result.Files, row{From: organized, To: movie, Status: "ready"})

	f.succeed("undo", "--apply")
	f.assertContent(movie, "Dune.2021.mkv")
	if _, err := os.Stat(filepath.Dir(organized)); !os.IsNotExist(err) {
		t.Fatal("the created folder was left behind")
	}

	// Repeating it, as a retried script would, does not reach further back.
	f.succeed("undo", "--apply", "--json")
	if result = f.report(); result.Applied || len(result.Files) != 0 {
		t.Fatalf("a second undo reverted more: %+v", result)
	}
	f.assertContent(filepath.Join(f.media, "Show - S01E01 - One.mkv"), "Show.S01E01.mkv")
}

func TestUndoIsAllOrNothing(t *testing.T) {
	f := newFixture(t)
	f.file("Dune.2021.mkv")
	f.file("Show.S01E01.mkv")
	f.succeed("rename", "--apply", f.media)
	if err := os.Remove(filepath.Join(f.media, "Dune (2021).mkv")); err != nil {
		t.Fatal(err)
	}
	before := f.tree()
	for _, args := range [][]string{{"undo"}, {"undo", "--apply"}} {
		if code := f.run(args...); code != 1 || !strings.Contains(f.stdout.String(), "missing") {
			t.Fatalf("%v exited with %d: %s", args, code, &f.stdout)
		}
		f.assertUnchanged(before)
	}
}

// interrupt leaves a rename of path as a crash would.
func (f *fixture) interrupt(path string) (staged string) {
	f.t.Helper()
	staged = filepath.Join(f.media, "filegot-1.tmp")
	if err := os.Rename(path, staged); err != nil {
		f.t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{
		"version": 3, "batches": []any{},
		"pending": map[string]any{
			"mode": "apply", "batch_id": "1",
			"operations": []any{map[string]any{"from": path, "temp": staged, "to": filepath.Join(f.media, "new.mkv")}},
		},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.env.HistoryPath), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.env.HistoryPath, data, 0o600); err != nil {
		f.t.Fatal(err)
	}
	return staged
}

func TestRecoverPutsInterruptedFilesBack(t *testing.T) {
	f := newFixture(t)
	path := f.file("Dune.2021.mkv")
	staged := f.interrupt(path)
	f.configure()
	before := f.tree()
	f.succeed("recover", "--json")
	f.assertUnchanged(before)
	assertRows(t, f.report().Files, row{From: staged, To: path, Status: "ready"})

	for _, args := range [][]string{{"rename", "--apply", f.media}, {"undo", "--apply"}} {
		if code := f.run(args...); code != 1 || !strings.Contains(f.stderr.String(), "recover") {
			t.Fatalf("%v exited with %d: %s", args, code, &f.stderr)
		}
		f.assertUnchanged(before)
	}

	f.succeed("recover", "--apply", "--json")
	if !f.report().Applied {
		t.Fatal("not reported as applied")
	}
	f.assertContent(path, "Dune.2021.mkv")
	f.succeed("recover", "--apply", "--json")
	if result := f.report(); result.Applied || len(result.Files) != 0 {
		t.Fatalf("report = %+v", result)
	}
}

func TestTokenFromTheEnvironmentIsNotSaved(t *testing.T) {
	f := newFixture(t)
	f.file("Dune.2021.mkv")
	f.succeed("rename", f.media)
	if f.authorization.Load() != "Bearer "+savedToken {
		t.Fatalf("authorization = %q", f.authorization.Load())
	}
	f.variables["FILEGOT_TMDB_TOKEN"] = "environment-secret"
	f.succeed("rename", "--apply", f.media)
	if f.authorization.Load() != "Bearer environment-secret" {
		t.Fatalf("authorization = %q", f.authorization.Load())
	}
	for path, content := range f.tree() {
		if strings.Contains(content, "environment-secret") {
			t.Fatalf("the token was saved in %s", path)
		}
	}
	f.assertContent(f.env.PreferencesPath, `{"tmdb.token":"`+savedToken+`"}`)
}

func TestTokenIsNeverPrinted(t *testing.T) {
	f := newFixture(t)
	f.variables["FILEGOT_TMDB_TOKEN"] = "environment-secret"
	f.intercept = func(writer http.ResponseWriter, request *http.Request) bool {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(writer, `{"status_message":"bad header %s, not %s"}`,
			request.Header.Get("Authorization"), savedToken)
		return true
	}
	f.file("Dune.2021.mkv")
	f.file("environment-secret.mkv")
	for _, args := range [][]string{
		{"rename", f.media},
		{"rename", "--json", f.media},
		{"rename", "--json", "--apply", f.media},
		{"rename", "--json", filepath.Join(f.media, "environment-secret")},
		{"rename", "--json", "--environment-secret"},
		{"rename", "--environment-secret", f.media},
		{"environment-secret"},
		{"undo", "environment-secret"},
	} {
		if code := f.run(args...); code == 0 {
			t.Errorf("%v succeeded", args)
		}
		for _, output := range []string{f.stdout.String(), f.stderr.String()} {
			if strings.Contains(output, "environment-secret") || strings.Contains(output, savedToken) {
				t.Errorf("%v printed the token: %s", args, output)
			}
		}
	}
	f.run("rename", f.media)
	if !strings.Contains(f.stdout.String(), "HTTP 401") {
		t.Fatalf("the reason is not shown: %s", &f.stdout)
	}
}

func TestExitCodes(t *testing.T) {
	for _, test := range []struct {
		name    string
		prepare func(f *fixture)
		args    []string
		want    int
	}{
		{"no command", nil, nil, 2},
		{"unknown command", nil, []string{"watch"}, 2},
		{"unknown flag", nil, []string{"rename", "--force", "x"}, 2},
		{"no paths", nil, []string{"rename", "--apply"}, 2},
		{"undo with a path", nil, []string{"undo", "x"}, 2},
		{"help", nil, []string{"--help"}, 0},
		{"command help", nil, []string{"rename", "-h"}, 0},
		{"missing path", nil, []string{"rename", "missing.mkv"}, 1},
		{"no token", func(f *fixture) { f.preferences = map[string]any{} }, []string{"rename", "."}, 1},
		{"no libraries", nil, []string{"organize", "."}, 1},
		{"nothing to undo", nil, []string{"undo", "--apply"}, 0},
		{"damaged settings", func(f *fixture) {
			f.preferences = nil
			_ = os.MkdirAll(filepath.Dir(f.env.PreferencesPath), 0o700)
			_ = os.WriteFile(f.env.PreferencesPath, []byte("{"), 0o600)
		}, []string{"rename", "."}, 1},
		{"damaged history", func(f *fixture) {
			_ = os.MkdirAll(filepath.Dir(f.env.HistoryPath), 0o700)
			_ = os.WriteFile(f.env.HistoryPath, []byte("{"), 0o600)
		}, []string{"undo"}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			if test.prepare != nil {
				test.prepare(f)
			}
			if code := f.run(test.args...); code != test.want {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, test.want, &f.stderr)
			}
			if test.want != 0 && (f.stderr.Len() == 0 || f.stdout.Len() != 0) {
				t.Fatalf("stdout = %q, stderr = %q", &f.stdout, &f.stderr)
			}
			if test.want == 0 && f.stdout.Len() == 0 {
				t.Fatal("nothing on stdout")
			}
		})
	}
}

func TestFailuresAreValidJSON(t *testing.T) {
	f := newFixture(t)
	if code := f.run("rename", "--json", filepath.Join(f.media, "missing.mkv")); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	if result := f.report(); result.Error == "" || result.Files == nil {
		t.Fatalf("report = %+v", result)
	}
}

// A path after -- is never a flag.
func TestPathsMayLookLikeFlags(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.media)
	f.file("--Dune.2021.mkv")
	if f.run("rename", "--json", "--", "--Dune.2021.mkv"); len(f.report().Files) != 1 {
		t.Fatalf("stdout = %s, stderr = %s", &f.stdout, &f.stderr)
	}
}

func TestHumanOutputHidesControlCharacters(t *testing.T) {
	f := newFixture(t)
	f.intercept = func(writer http.ResponseWriter, _ *http.Request) bool {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(writer, `{"status_message":"\u001b[31mred"}`)
		return true
	}
	f.file("Dune.2021.mkv")
	f.run("rename", f.media)
	if !strings.Contains(f.stdout.String(), "red") || strings.ContainsRune(f.stdout.String()+f.stderr.String(), '\x1b') {
		t.Fatalf("stdout = %q", &f.stdout)
	}
}

func TestInterruptCancelsTMDBRequests(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.intercept = func(_ http.ResponseWriter, request *http.Request) bool {
		cancel()
		<-request.Context().Done()
		return true
	}
	f.file("Dune.2021.mkv")
	f.configure()
	before := f.tree()
	if code := f.runContext(ctx, "rename", "--apply", f.media); code != 130 {
		t.Fatalf("exit code = %d: %s", code, &f.stderr)
	}
	f.assertUnchanged(before)
	if !strings.Contains(f.stderr.String(), "cancelled") || f.stdout.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", &f.stdout, &f.stderr)
	}
}

// stagedContext is cancelled once the first file has been moved.
type stagedContext struct {
	context.Context
	directory string
}

func (ctx stagedContext) Err() error {
	if staged, _ := filepath.Glob(filepath.Join(ctx.directory, "filegot-*.tmp")); len(staged) > 0 {
		return context.Canceled
	}
	return nil
}

func TestInterruptRollsBackMovesThatBegan(t *testing.T) {
	f := newFixture(t)
	movie, episode := f.file("Dune.2021.mkv"), f.file("Show.S01E01.mkv")
	ctx := stagedContext{context.Background(), f.media}
	if code := f.runContext(ctx, "rename", "--apply", "--json", f.media); code != 130 {
		t.Fatalf("exit code = %d: %s", code, &f.stderr)
	}
	if result := f.report(); result.Applied {
		t.Fatalf("report = %+v", result)
	}
	f.assertContent(movie, "Dune.2021.mkv")
	f.assertContent(episode, "Show.S01E01.mkv")

	f.succeed("rename", "--apply", f.media)
	before := f.tree()
	if code := f.runContext(ctx, "undo", "--apply"); code != 130 {
		t.Fatalf("undo exited with %d: %s", code, &f.stderr)
	}
	after := f.tree()
	for path := range before {
		if _, found := after[path]; !found {
			t.Errorf("%s is gone after a cancelled undo", path)
		}
	}
	if rename.NewManager(f.env.HistoryPath).HasPendingRecovery() {
		t.Fatal("the cancelled undo was left pending")
	}
}

// Metadata is written after the rename, which stays when that fails.
func TestMetadataFailureIsReportedAfterTheRename(t *testing.T) {
	f := newFixture(t)
	t.Setenv("PATH", t.TempDir())
	f.preferences["behavior.write_embedded_metadata"] = true
	f.file("Dune.2021.mkv")
	if code := f.run("rename", "--apply", "--json", f.media); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	result := f.report()
	if !result.Applied || result.Error == "" || len(result.Files) != 1 || result.Files[0].Message == "" {
		t.Fatalf("report = %+v", result)
	}
	f.assertContent(filepath.Join(f.media, "Dune (2021).mkv"), "Dune.2021.mkv")
}

func TestNotesGoToStandardError(t *testing.T) {
	f := newFixture(t)
	f.preferences["behavior.set_file_dates"] = true
	f.succeed("rename", "--json", f.media)
	if len(f.report().Files) != 0 || !strings.Contains(f.stderr.String(), "no video files") {
		t.Fatalf("stdout = %s, stderr = %s", &f.stdout, &f.stderr)
	}
	f.file("Dune.mkv")
	f.intercept = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path != "/search/movie" {
			return false
		}
		_, _ = io.WriteString(writer, `{"results":[{"id":1,"title":"Dune: Part One","original_title":"Dune"}]}`)
		return true
	}
	f.succeed("rename", "--apply", "--json", filepath.Join(f.media, "Dune.mkv"))
	if !f.report().Applied || !strings.Contains(f.stderr.String(), "1 file(s) without a usable date") {
		t.Fatalf("stdout = %s, stderr = %s", &f.stdout, &f.stderr)
	}
}

func TestOtherProcessesWaitForMetadataAndDates(t *testing.T) {
	f := newFixture(t)
	installFakeFFmpeg(t, f.env.HistoryPath)
	f.preferences["behavior.write_embedded_metadata"] = true
	f.preferences["behavior.set_file_dates"] = true
	f.file("Dune.2021.mp4")
	f.succeed("rename", "--apply", f.media)
	if tags := f.tags(filepath.Join(f.media, "Dune (2021).mp4")); tags["title"] != "Dune" {
		t.Fatalf("tags = %v", tags)
	}
}

// A remux in progress, or one that was killed, leaves a file that is no video.
func TestUnfinishedRemuxIsIgnored(t *testing.T) {
	f := newFixture(t)
	movie := f.file("Dune.2021.mp4")
	f.file("Dune.2021.mp4.filegot-tmp.mp4")
	f.succeed("rename", "--json", f.media)
	assertRows(t, f.report().Files,
		row{From: movie, To: filepath.Join(f.media, "Dune (2021).mp4"), Status: "ready"})
}

type pendingFile struct {
	from, temp, to string
	placed, dated  bool
}

// pend writes the journal of an interrupted operation.
func (f *fixture) pend(mode string, files ...pendingFile) {
	f.t.Helper()
	f.configure()
	var operations, recorded []any
	for _, file := range files {
		operation := map[string]any{"from": file.from, "temp": file.temp, "to": file.to, "placed": file.placed}
		if file.dated {
			operation["dates"] = map[string]any{"set": "2020-01-02T00:00:00Z", "previous_modified": "2021-01-02T00:00:00Z"}
		}
		operations = append(operations, operation)
		recorded = append(recorded, map[string]any{"from": file.to, "to": file.from})
	}
	data, err := json.Marshal(map[string]any{
		"version": 3, "batches": []any{map[string]any{"id": "1", "files": recorded}},
		"pending": map[string]any{"mode": mode, "batch_id": "1", "operations": operations},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.env.HistoryPath), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.env.HistoryPath, data, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) path(name string) string { return filepath.Join(f.media, name) }

func TestRecoverReportsFilesThatDoNotMove(t *testing.T) {
	f := newFixture(t)
	home := f.file("home.mkv")
	f.pend("apply",
		pendingFile{from: home, temp: f.path("1.tmp"), to: f.path("x.mkv")},
		pendingFile{from: f.path("deleted.mkv"), temp: f.path("2.tmp"), to: f.path("y.mkv")},
	)
	for _, args := range [][]string{{"recover", "--json"}, {"recover", "--json", "--apply"}} {
		f.succeed(args...)
		rows := f.report().Files
		if len(rows) != 2 || rows[0] != (row{From: home, Status: "unchanged"}) ||
			rows[1].From != f.path("deleted.mkv") || rows[1].Status != "missing" || rows[1].Message == "" {
			t.Fatalf("%v: rows = %+v", args, rows)
		}
		if f.report().Applied {
			t.Fatalf("%v: nothing moved, but it is reported as applied", args)
		}
	}
	// The journal is cleared all the same.
	f.succeed("recover", "--json")
	if rows := f.report().Files; len(rows) != 0 {
		t.Fatalf("still recorded: %+v", rows)
	}
}

func TestInterruptWhileAnotherProcessWorks(t *testing.T) {
	f := newFixture(t)
	f.file("Dune.2021.mkv")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := rename.NewManager(f.env.HistoryPath).Exclusive(func(*rename.Manager) error {
		time.AfterFunc(500*time.Millisecond, cancel)
		if code := f.runContext(ctx, "rename", "--apply", f.media); code != 130 ||
			!strings.Contains(f.stderr.String(), "no file was changed") {
			t.Errorf("exit code = %d: %s", code, &f.stderr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverReportsWhatItCouldNotPutBack(t *testing.T) {
	f := newFixture(t)
	free, taken := f.path("free.mkv"), f.file("taken.mkv")
	first, second := f.file("1.tmp"), f.file("2.tmp")
	gone := filepath.Join(f.root, "unplugged", "z.mkv")
	f.pend("apply",
		pendingFile{from: free, temp: first, to: f.path("x.mkv")},
		pendingFile{from: taken, temp: second, to: f.path("y.mkv")},
		pendingFile{from: gone, temp: gone + ".tmp", to: gone + ".new"},
	)
	before := f.tree()
	if code := f.run("recover", "--json"); code != 1 {
		t.Fatalf("the preview exited with %d", code)
	}
	f.assertUnchanged(before)
	check := func(status string) {
		t.Helper()
		rows := f.report().Files
		if len(rows) != 3 || rows[0].Status != status || rows[1].Status != "blocked" ||
			rows[1].From != second || rows[1].Message == "" || rows[2].Status != "blocked" || rows[2].Message == "" {
			t.Fatalf("rows = %+v", rows)
		}
	}
	check("ready")
	if code := f.run("recover", "--json", "--apply"); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	check("done")
	if !f.report().Applied {
		t.Fatal("a file was moved, but nothing is reported as applied")
	}
	f.assertContent(free, "1.tmp")
	f.assertContent(taken, "taken.mkv")
}

// Names handed from one file to the next are not taken.
func TestRecoverShiftedNames(t *testing.T) {
	f := newFixture(t)
	one, two, three := f.path("1.mkv"), f.file("2.mkv"), f.file("3.mkv")
	f.pend("apply",
		pendingFile{from: one, temp: f.path("1.tmp"), to: two, placed: true},
		pendingFile{from: two, temp: f.path("2.tmp"), to: three, placed: true},
	)
	f.succeed("recover", "--json", "--apply")
	assertRows(t, f.report().Files, row{From: two, To: one, Status: "done"}, row{From: three, To: two, Status: "done"})
	f.assertContent(one, "2.mkv")
	f.assertContent(two, "3.mkv")
}

func TestRecoverWithoutEveryDateIsApplied(t *testing.T) {
	f := newFixture(t)
	staged := f.file("1.tmp")
	f.pend("revert",
		pendingFile{from: f.path("a.mkv"), temp: staged, to: f.path("x.mkv"), dated: true},
		pendingFile{from: f.path("deleted.mkv"), temp: f.path("2.tmp"), to: f.path("y.mkv"), dated: true},
	)
	if code := f.run("recover", "--json", "--apply"); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	result := f.report()
	if !result.Applied || result.Files[0].Status != "done" || result.Files[1].Status != "missing" ||
		!strings.Contains(result.Error, "dates") {
		t.Fatalf("report = %+v", result)
	}
	f.assertContent(f.path("a.mkv"), "1.tmp")
}

func TestUsageErrorsAreJSONToo(t *testing.T) {
	f := newFixture(t)
	for _, args := range [][]string{
		{"rename", "--json"}, {"undo", "--json", "x"}, {"rename", "--json", "--bad", "x"},
		{"rename", "--bad", "-json=true", "x"}, {"watch", "--json"},
	} {
		if code := f.run(args...); code != 2 {
			t.Fatalf("%v exited with %d", args, code)
		}
		if result := f.report(); result.Error == "" || result.Files == nil || f.stderr.Len() == 0 {
			t.Fatalf("%v: report = %+v", args, result)
		}
	}
	// This one is a path.
	if code := f.run("undo", "--", "--json"); code != 2 || f.stdout.Len() != 0 {
		t.Fatalf("exit code = %d, stdout = %s", code, &f.stdout)
	}
}

func TestSetupFailureIsReported(t *testing.T) {
	f := newFixture(t)
	f.env.SetupErr = errors.New("no home folder")
	if code := f.run("undo", "--json"); code != 1 || f.report().Error != "no home folder" {
		t.Fatalf("exit code = %d, stdout = %s", code, &f.stdout)
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestUnwrittenResultIsAFailure(t *testing.T) {
	f := newFixture(t)
	f.env.Stdout = fullDisk{}
	for _, args := range [][]string{{"recover"}, {"recover", "--json"}, {"help"}} {
		if code := f.run(args...); code != 1 || !strings.Contains(f.stderr.String(), "no space left") {
			t.Errorf("%v exited with %d: %s", args, code, &f.stderr)
		}
	}
}

func TestOrganizeUsesTheChosenSpecialsFolder(t *testing.T) {
	f := newFixture(t)
	f.preferences["library.tv"], f.preferences["library.specials_folder"] = f.shows, "Specials"
	f.intercept = func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path != "/tv/2/season/0" {
			return false
		}
		_, _ = io.WriteString(writer, `{"episodes":[{"id":4,"name":"Extra","season_number":0,"episode_number":1}]}`)
		return true
	}
	f.succeed("organize", "--apply", f.file("Show.S00E01.mkv"))
	f.assertContent(filepath.Join(f.shows, "Show (2020)", "Specials", "Show - S00E01 - Extra.mkv"), "Show.S00E01.mkv")
}

func TestUnreadableSubfolderIsSkippedWithANote(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("cannot make a folder unreadable here")
	}
	f := newFixture(t)
	f.file("Dune.2021.mkv")
	closed := filepath.Join(f.media, "closed")
	if err := os.Mkdir(closed, 0); err != nil {
		t.Fatal(err)
	}
	f.succeed("rename", "--json", f.media)
	if len(f.report().Files) != 1 || !strings.Contains(f.stderr.String(), closed) {
		t.Fatalf("stdout = %s, stderr = %s", &f.stdout, &f.stderr)
	}
}

func TestUnreadablePathBlocksEverything(t *testing.T) {
	f := newFixture(t)
	f.file("Dune.2021.mkv")
	f.configure()
	before := f.tree()
	missing := filepath.Join(f.media, "missing.mkv")
	if code := f.run("rename", "--apply", "--json", f.media, missing); code != 1 || !strings.Contains(f.report().Error, missing) {
		t.Fatalf("code = %d, stdout = %s", code, &f.stdout)
	}
	f.assertUnchanged(before)
}
