package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

// useTVmaze selects TVmaze, without any TMDB token.
func (f *fixture) useTVmaze() {
	f.t.Helper()
	show := `{"id":180,"name":"Firefly","premiered":"2002-09-20"}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search/shows":
			_, _ = io.WriteString(writer, `[{"show":`+show+`}]`)
		case "/shows/180/akas":
			_, _ = io.WriteString(writer, `[]`)
		case "/shows/180":
			_, _ = io.WriteString(writer, show)
		case "/shows/180/episodes":
			_, _ = io.WriteString(writer, `[{"id":1,"name":"The Train Job","season":1,"number":1,"airdate":"2002-09-20"}]`)
		default:
			http.NotFound(writer, request)
		}
	}))
	f.t.Cleanup(server.Close)
	f.env.NewTVmaze = func() *tvmaze.Client { return tvmaze.NewWithHTTPClient(server.URL, server.Client()) }
	f.preferences["tv.provider"] = "tvmaze"
	delete(f.preferences, "tmdb.token")
}

func TestTVmazeNeedsNoToken(t *testing.T) {
	f := newFixture(t)
	f.useTVmaze()
	episode := f.file("Firefly.S01E01.mkv")
	f.succeed("rename", "--apply", "--json", f.media)
	want := filepath.Join(f.media, "Firefly - S01E01 - The Train Job.mkv")
	assertRows(t, f.report().Files, row{From: episode, To: want, Status: "done"})

	batches, err := rename.NewManager(f.env.HistoryPath).History()
	if err != nil || len(batches) != 1 {
		t.Fatalf("History() = %v, %v", batches, err)
	}
	if file := batches[0].Files[0]; file.Provider != "tvmaze" || file.ProviderID != 180 {
		t.Fatalf("the history names %s %d, want tvmaze 180", file.Provider, file.ProviderID)
	}
}

func TestMoviesStillNeedATokenWithTVmaze(t *testing.T) {
	f := newFixture(t)
	f.useTVmaze()
	f.file("Firefly.S01E01.mkv")
	f.file("Dune.2021.mkv")
	f.configure()
	before := f.tree()
	if code := f.run("rename", "--apply", "--json", f.media); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	f.assertUnchanged(before)
	if !slices.ContainsFunc(f.report().Files, func(file row) bool {
		return strings.HasSuffix(file.From, "Dune.2021.mkv") && strings.Contains(file.Message, "TMDB")
	}) {
		t.Fatalf("no file explains the missing token: %s", &f.stdout)
	}
}

func TestOrganizeUsesTheFoldersOfAMediaCenter(t *testing.T) {
	f := newFixture(t)
	f.useTVmaze()
	f.preferences["library.tv"] = f.shows
	f.preferences["naming.mode"] = "Advanced"
	f.preferences["naming.advanced.episode"] = "{emby.id}"
	episode := f.file("Firefly.S01E01.mkv")
	f.succeed("organize", "--json", f.media)
	assertRows(t, f.report().Files, row{From: episode, Status: "ready",
		To: filepath.Join(f.shows, "Firefly (2002) [tvmazeid=180]", "Season 1", "Firefly - S01E01 - The Train Job.mkv")})
}
