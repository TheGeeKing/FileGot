package matcher

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

// providerFixture is a matcher whose TMDB and TVmaze both use ID 180, for
// different shows. The counters hold the requests each one received.
type providerFixture struct {
	engine       *Matcher
	tmdb, tvmaze atomic.Int32
}

func newProviderFixture(t *testing.T, token string) *providerFixture {
	t.Helper()
	fixture := &providerFixture{}
	serve := func(count *atomic.Int32, bodies map[string]string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			count.Add(1)
			key := request.URL.Path
			if query := request.URL.Query().Get("q") + request.URL.Query().Get("query"); query != "" {
				key += "?" + strings.ToLower(query)
			}
			if request.URL.Path == "/lookup/shows" {
				key += "?" + request.URL.RawQuery
			}
			body, found := bodies[key]
			if target, redirect := strings.CutPrefix(body, "redirect "); redirect {
				http.Redirect(writer, request, target, http.StatusMovedPermanently)
				return
			}
			if body == "unavailable" {
				writer.WriteHeader(http.StatusBadGateway)
				return
			}
			if !found && strings.HasPrefix(key, "/search") {
				body, found = `[]`, true
				if request.Header.Get("Authorization") != "" {
					body = `{"results":[]}`
				}
			}
			if !found {
				http.NotFound(writer, request)
				return
			}
			_, _ = io.WriteString(writer, body)
		}))
		t.Cleanup(server.Close)
		return server
	}
	first := serve(&fixture.tmdb, map[string]string{
		"/search/movie?dune":       `{"results":[{"id":1,"title":"Dune","release_date":"2021-09-15"}]}`,
		"/search/tv?firefly":       `{"results":[{"id":180,"name":"Firefly","first_air_date":"2002-09-20"}]}`,
		"/search/tv?tmdb only":     `{"results":[{"id":5,"name":"TMDB Only"}]}`,
		"/tv/180":                  `{"id":180,"name":"Another Show","first_air_date":"1999-01-01"}`,
		"/tv/77/external_ids":      `{"id":77,"imdb_id":"tt0303461","tvdb_id":null}`,
		"/tv/78/external_ids":      `{"id":78,"imdb_id":"tt0000001","tvdb_id":78874}`,
		"/tv/79/external_ids":      `{"id":79,"imdb_id":null,"tvdb_id":null}`,
		"/tv/80/external_ids":      "unavailable",
		"/find/tt0303461":          `{"tv_results":[{"id":180,"name":"Linked Show"}]}`,
		"/find/500":                "unavailable",
		"/search/movie?some movie": `{"results":[{"id":3,"title":"Some Movie"}]}`,
		"/tv/180/season/1":         `{"episodes":[{"id":77,"name":"TMDB Pilot","season_number":1,"episode_number":1}]}`,
	})
	firefly := `{"id":180,"name":"Firefly","premiered":"2002-09-20","genres":["Drama"],
		"externals":{"tvrage":3548,"thetvdb":78874,"imdb":"tt0303461"}}`
	second := serve(&fixture.tvmaze, map[string]string{
		"/search/shows?firefly":        `[{"show":` + firefly + `},{"show":{"id":9,"name":"Firefly Lane","premiered":"2021-02-03"}}]`,
		"/shows/180":                   firefly,
		"/lookup/shows?imdb=tt0303461": "redirect /shows/180",
		"/lookup/shows?thetvdb=78874":  "redirect /shows/180",
		"/lookup/shows?imdb=tt0000502": "unavailable",
		"/shows/181":                   `{"id":181,"name":"X","externals":{"thetvdb":500,"imdb":null}}`,
		"/shows/182":                   "unavailable",
		"/shows/180/episodes": `[
			{"id":1,"name":"The Train Job","season":1,"number":1,"airdate":"2002-09-20"},
			{"id":2,"name":"Bushwhacked","season":1,"number":2,"airdate":"2002-09-27"},
			{"id":3,"name":"Return","season":2,"number":1,"airdate":"2003-09-27"}]`,
		"/search/shows?the office": `[{"show":{"id":21,"name":"The Office","premiered":"2005-03-24"}},
			{"show":{"id":22,"name":"The Office","premiered":"2001-07-09"}}]`,
		"/shows/22/episodes":        `[{"id":5,"name":"Downsize","season":1,"number":1}]`,
		"/search/shows?firefli":     `[{"show":` + firefly + `}]`,
		"/shows/180/akas":           `[{"name":"Светлячок","country":null}]`,
		"/search/shows?светлячок":   `[{"show":` + firefly + `},{"show":{"id":9,"name":"Firefly Lane"}}]`,
		"/shows/9/akas":             `[{"name":"Shared Name"},{"name":"Two Years"}]`,
		"/search/shows?shared name": `[{"show":{"id":9,"name":"Firefly Lane"}},{"show":{"id":10,"name":"Other"}}]`,
		"/shows/10/akas":            `[{"name":"Shared name"},{"name":"Two Years"}]`,
		"/search/shows?half known":  `[{"show":{"id":11,"name":"One"}},{"show":{"id":12,"name":"Two"}}]`,
		"/shows/11/akas":            `[{"name":"Half Known"}]`,
		"/search/shows?two years": `[{"show":{"id":9,"name":"Firefly Lane","premiered":"2021-02-03"}},
			{"show":{"id":10,"name":"Other","premiered":"2021-05-06"}},{"show":{"id":13,"name":"Old","premiered":"1990-01-01"}}]`,
	})
	fixture.engine = New(
		tmdb.NewWithHTTPClient(token, first.URL, first.Client()),
		tvmaze.NewWithHTTPClient(second.URL, second.Client()),
	)
	return fixture
}

func tvmazeOptions() settings.Settings {
	options := settings.Defaults()
	options.TVProvider = media.ProviderTVmaze
	return options
}

func matchPath(fixture *providerFixture, options settings.Settings, elements ...string) media.File {
	return fixture.engine.Match(context.Background(), []media.File{parsedFile(elements...)}, options)[0]
}

func TestMatchUsesTVmazeWithoutATMDBToken(t *testing.T) {
	fixture := newProviderFixture(t, "")
	options := tvmazeOptions()
	options.EpisodePattern = "{series} - S{season}E{episode} - {episode_title} [{provider}-{provider_id}]"
	for name, want := range map[string]string{
		"Firefly.S01E02.mkv":      "Firefly - S01E02 - Bushwhacked [tvmaze-180].mkv",
		"Firefly.2002.S02E01.mkv": "Firefly - S02E01 - Return [tvmaze-180].mkv",
		"Firefly.E03.mkv":         "Firefly - S02E01 - Return [tvmaze-180].mkv",
	} {
		got := matchPath(fixture, options, name)
		if got.Status != media.Ready || got.Proposed != want {
			t.Errorf("%s: %s %q (%s), want %q", name, got.Status, got.Proposed, got.Message, want)
		}
		if got.Candidate.TitleID() != (media.TitleID{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode}) {
			t.Errorf("%s: candidate = %#v, want TVmaze 180", name, got.Candidate.TitleID())
		}
		if got.Candidate.EpisodeTMDBID != 0 {
			t.Errorf("%s: a TVmaze episode ID passes for the TMDB ID %d", name, got.Candidate.EpisodeTMDBID)
		}
	}
	if calls := fixture.tmdb.Load(); calls != 0 {
		t.Errorf("TMDB received %d requests", calls)
	}
}

func TestTMDBStaysTheDefaultForSeries(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	got := matchPath(fixture, settings.Defaults(), "Firefly.S01E01.mkv")
	if got.Status != media.Ready || got.Candidate.Provider != media.ProviderTMDB || got.Candidate.EpisodeTitle != "TMDB Pilot" {
		t.Errorf("match = %s, %#v (%s)", got.Status, got.Candidate, got.Message)
	}
	if calls := fixture.tvmaze.Load(); calls != 0 {
		t.Errorf("TVmaze received %d requests", calls)
	}
}

func TestMoviesUseTMDBWhateverTheTVProvider(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	got := matchPath(fixture, tvmazeOptions(), "Dune.2021.mkv")
	if got.Status != media.Ready || got.Candidate.Provider != media.ProviderTMDB || got.Candidate.ID != 1 {
		t.Errorf("match = %s, %#v (%s)", got.Status, got.Candidate, got.Message)
	}
	if calls := fixture.tvmaze.Load(); calls != 0 {
		t.Errorf("TVmaze received %d requests", calls)
	}
}

func TestUncertainTVmazeResultsNeedReview(t *testing.T) {
	for _, tt := range []struct{ name, file string }{
		{"two shows of that name", "The.Office.S01E01.mkv"},
		{"another year", "Firefly.1990.S01E01.mkv"},
		{"approximate title", "Firefli.S01E01.mkv"},
		{"alias of two shows", "Shared.Name.S01E01.mkv"},
		{"aliases partly unavailable", "Half.Known.S01E01.mkv"},
		{"alias of two shows of that year", "Two.Years.2021.S01E01.mkv"},
		{"alias of a show of another year", "Светлячок.1990.S01E01.mkv"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newProviderFixture(t, "token")
			got := matchPath(fixture, tvmazeOptions(), tt.file)
			if got.Status != media.Review || got.Proposed != "" || len(got.Candidates) == 0 ||
				!strings.Contains(got.Message, "TVmaze") {
				t.Fatalf("match = %s %q (%s), want review", got.Status, got.Proposed, got.Message)
			}
			for _, candidate := range got.Candidates {
				if candidate.Provider != media.ProviderTVmaze {
					t.Errorf("candidate %q is from %s", candidate.Title, candidate.Provider.Label())
				}
			}
		})
	}
}

func TestReviewSettlesAnAmbiguousTVmazeShow(t *testing.T) {
	fixture := newProviderFixture(t, "")
	ctx, options := context.Background(), tvmazeOptions()
	files := []media.File{matchPath(fixture, options, "The.Office.S01E01.mkv")}
	files = fixture.engine.ResolveGroup(ctx, files, []int{0}, files[0].Candidates[1], options)
	if want := "The Office - S01E01 - Downsize.mkv"; files[0].Proposed != want {
		t.Errorf("name = %q (%s), want %q", files[0].Proposed, files[0].Message, want)
	}
}

func TestTVmazeAliasIsAnExactTitle(t *testing.T) {
	fixture := newProviderFixture(t, "")
	got := matchPath(fixture, tvmazeOptions(), "Светлячок.S01E01.mkv")
	if want := "Firefly - S01E01 - The Train Job.mkv"; got.Status != media.Ready || got.Proposed != want {
		t.Errorf("match = %s %q (%s), want %q", got.Status, got.Proposed, got.Message, want)
	}
}

func TestAliasesOfAnotherYearAreNotLoaded(t *testing.T) {
	fixture := newProviderFixture(t, "")
	got := matchPath(fixture, tvmazeOptions(), "Светлячок.2002.S01E01.mkv")
	if want := "Firefly - S01E01 - The Train Job.mkv"; got.Status != media.Ready || got.Proposed != want {
		t.Errorf("match = %s %q (%s), want %q", got.Status, got.Proposed, got.Message, want)
	}
	// The search, the aliases of one of its two shows, and the episodes.
	if calls := fixture.tvmaze.Load(); calls != 3 {
		t.Errorf("TVmaze received %d requests, want 3", calls)
	}
}

func TestManualSearchLoadsAliasesOnlyForTheChoice(t *testing.T) {
	fixture := newProviderFixture(t, "")
	ctx := context.Background()
	parsed := media.Parsed{Kind: media.Episode, Query: "Светлячок"}
	found, err := fixture.engine.Search(ctx, parsed, tvmazeOptions())
	if err != nil || len(found) != 2 || fixture.tvmaze.Load() != 1 {
		t.Fatalf("found %d shows, %v with %d requests; want 2 with 1", len(found), err, fixture.tvmaze.Load())
	}
	choice := fixture.engine.WithAliases(ctx, found[0], found, []media.Parsed{parsed})
	if fixture.tvmaze.Load() != 2 {
		t.Errorf("the choice took %d requests, want 1", fixture.tvmaze.Load()-1)
	}
	files := []media.File{
		parsedFile("Show", "Unknown S01E01.mkv"), parsedFile("Show", "Светлячок S01E02.mkv"),
		parsedFile("Show", "Another S01E03.mkv"),
	}
	if got := EpisodeGroupIndices(files, 0, choice); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("the choice applies to %v, want 0 and 1", got)
	}

	for name, tt := range map[string]struct {
		choice   media.Candidate
		searched []media.Parsed
	}{
		"exact title among the results": {found[1], []media.Parsed{{Kind: media.Episode, Query: "Firefly"}}},
		"looked up by ID":               {found[1], nil},
		"already loaded":                {choice, []media.Parsed{parsed}},
		"another provider":              {media.Candidate{ID: 5, Kind: media.Episode}, []media.Parsed{parsed}},
	} {
		if got := fixture.engine.WithAliases(ctx, tt.choice, found, tt.searched); !slices.Equal(got.Aliases, tt.choice.Aliases) {
			t.Errorf("%s: aliases = %q", name, got.Aliases)
		}
	}
	if fixture.tvmaze.Load() != 2 || fixture.tmdb.Load() != 0 {
		t.Error("a choice that needs no aliases makes requests")
	}
}

func TestMissingTVmazeEpisodeStaysUnresolved(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	for _, name := range []string{"Firefly.S01E09.mkv", "Firefly.S07E01.mkv", "Firefly.S00E01.mkv", "Firefly.E40.mkv"} {
		got := matchPath(fixture, tvmazeOptions(), name)
		if got.Status != media.Error || got.Proposed != "" || !strings.Contains(got.Message, "TVmaze") {
			t.Errorf("%s: %s %q (%s), want an error from TVmaze", name, got.Status, got.Proposed, got.Message)
		}
	}
}

func TestProvidersNeverFallBack(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	got := matchPath(fixture, tvmazeOptions(), "TMDB.Only.S01E01.mkv")
	if got.Status != media.Unmatched || got.Message != "no TVmaze results" {
		t.Errorf("match = %s (%s), want no TVmaze results", got.Status, got.Message)
	}
	if calls := fixture.tmdb.Load(); calls != 0 {
		t.Errorf("TMDB received %d requests", calls)
	}
}

func TestExplicitIDsOnlyApplyToTheirProvider(t *testing.T) {
	for _, tt := range []struct {
		name, folder, message string
		provider              media.Provider
	}{
		{"TVmaze ID with TVmaze", "Any [tvmaze-180]", "", media.ProviderTVmaze},
		{"TMDB ID with TMDB", "Any [tmdb-180]", "", media.ProviderTMDB},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newProviderFixture(t, "token")
			options := settings.Defaults()
			options.TVProvider = tt.provider
			got := matchPath(fixture, options, tt.folder, "S01E01.mkv")
			if tt.message == "" {
				if got.Status != media.Ready || got.Candidate.ID != 180 || got.Candidate.Provider != tt.provider {
					t.Fatalf("match = %s, %#v (%s)", got.Status, got.Candidate, got.Message)
				}
				return
			}
			if got.Status != media.Error || got.Proposed != "" ||
				!strings.Contains(got.Message, tt.message) || !strings.Contains(got.Message, tt.provider.Label()) {
				t.Fatalf("match = %s %q (%s), want an error about the %s", got.Status, got.Proposed, got.Message, tt.message)
			}
			if calls := fixture.tmdb.Load() + fixture.tvmaze.Load(); calls != 0 {
				t.Errorf("made %d requests for an ID it cannot use", calls)
			}
		})
	}
}

func TestReviewedChoiceKeepsItsProvider(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	ctx, options := context.Background(), tvmazeOptions()
	files := []media.File{matchPath(fixture, options, "Firefly.S01E01.mkv")}
	files = fixture.engine.ResolveGroup(ctx, files, []int{0}, files[0].Candidate, options)

	// TMDB has another show under the same ID.
	options.TVProvider = media.ProviderTMDB
	got := fixture.engine.Match(ctx, files, options)[0]
	if got.Candidate.Provider != media.ProviderTVmaze || got.Candidate.Title != "Firefly" || got.Message != "" {
		t.Errorf("rematch = %#v (%s), want the reviewed TVmaze show", got.Candidate, got.Message)
	}
	if calls := fixture.tmdb.Load(); calls != 0 {
		t.Errorf("TMDB received %d requests", calls)
	}
}

func TestEmbeddedMetadataOfTVmazeEpisodesAvoidsTMDB(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	options := tvmazeOptions()
	options.WriteEmbeddedMetadata = true
	got := matchPath(fixture, options, "Firefly.S01E01.mkv")
	if got.Status != media.Ready || got.Candidate.Genre != "Drama" || got.Candidate.AirDate != "2002-09-20" {
		t.Errorf("match = %s, %#v (%s)", got.Status, got.Candidate, got.Message)
	}
	if calls := fixture.tmdb.Load(); calls != 0 {
		t.Errorf("TMDB received %d requests with a TVmaze ID", calls)
	}
}

func TestSameIDOfTwoProvidersIsNotOneShow(t *testing.T) {
	selected := parsedFile("Firefly", "Firefly S01E01.mkv")
	other := parsedFile("Firefly", "Firefly S01E02.mkv")
	other.Reviewed = media.TitleID{ID: 180, Kind: media.Episode}
	selected.Reviewed = media.TitleID{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode}
	candidate := media.Candidate{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode, Title: "Firefly"}
	if got := EpisodeGroupIndices([]media.File{selected, other}, 0, candidate); len(got) != 1 {
		t.Errorf("group = %v, want only the selected file", got)
	}
}

func TestPathIDsOfOtherDatabasesLinkToTVmaze(t *testing.T) {
	const linked = "Firefly - S01E01 - The Train Job.mkv"
	for _, tt := range []struct {
		name, token, folder, want string
		status                    media.Status
	}{
		{"TMDB ID through IMDb", "token", "Wrong Title {tmdb-77}", linked, media.Ready},
		{"TMDB ID through TheTVDB", "token", "Wrong Title {tmdb-78}", linked, media.Ready},
		{"IMDb ID without a token", "", "Wrong Title {imdb-tt0303461}", linked, media.Ready},
		{"TheTVDB ID without a token", "", "Wrong Title {tvdb-78874}", linked, media.Ready},

		{"no token, exact title", "", "Firefly {tmdb-77}", linked, media.Ready},
		{"no external ID, exact title", "token", "Firefly {tmdb-79}", linked, media.Ready},
		{"unknown to TMDB, exact title", "token", "Firefly {tmdb-404}", linked, media.Ready},
		{"unknown to TVmaze, exact title", "", "Firefly {imdb-tt0000001}", linked, media.Ready},
		{"TMDB fails, exact title", "token", "Firefly {tmdb-80}", linked, media.Ready},
		{"TVmaze fails, exact title", "", "Firefly {imdb-tt0000502}", linked, media.Ready},
		{"unknown to TVmaze, two titles", "", "The Office {tvdb-5}", "", media.Review},
		{"unknown to TVmaze, no title", "", "Wrong Title {tvdb-5}", "", media.Unmatched},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newProviderFixture(t, tt.token)
			got := matchPath(fixture, tvmazeOptions(), tt.folder, "S01E01.mkv")
			if got.Status != tt.status || got.Proposed != tt.want {
				t.Fatalf("match = %s %q (%s), want %s %q", got.Status, got.Proposed, got.Message, tt.status, tt.want)
			}
			want := media.TitleID{Provider: media.ProviderTVmaze, ID: 180, Kind: media.Episode}
			if tt.status == media.Ready && got.Candidate.TitleID() != want {
				t.Errorf("candidate = %#v, want TVmaze 180", got.Candidate.TitleID())
			}
		})
	}
}

func TestLinkedIDIsLookedUpOnceForAFolder(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	files := []media.File{
		parsedFile("Wrong {tmdb-77}", "S01E01.mkv"), parsedFile("Wrong {tmdb-77}", "S01E02.mkv"),
		parsedFile("Firefly {tmdb-404}", "S01E01.mkv"), parsedFile("Firefly {tmdb-404}", "S01E02.mkv"),
	}
	for _, file := range fixture.engine.Match(context.Background(), files, tvmazeOptions()) {
		if file.Status != media.Ready {
			t.Errorf("%s: %s (%s)", file.Path, file.Status, file.Message)
		}
	}
	if calls := fixture.tmdb.Load(); calls != 2 {
		t.Errorf("TMDB received %d requests, want one for each ID", calls)
	}
}

func TestMoviesWithATMDBIDIgnoreTheTVProvider(t *testing.T) {
	fixture := newProviderFixture(t, "token")
	got := matchPath(fixture, tvmazeOptions(), "Dune {tmdb-1}.mkv")
	if fixture.tvmaze.Load() != 0 || fixture.tmdb.Load() == 0 {
		t.Errorf("match = %s (%s), with %d TVmaze requests", got.Status, got.Message, fixture.tvmaze.Load())
	}
}

func TestTVmazeIDsLinkToTMDB(t *testing.T) {
	for _, tt := range []struct{ name, folder, want string }{
		{"through IMDb", "Wrong Title {tvmaze-180}", "Linked Show - S01E01 - TMDB Pilot.mkv"},
		{"unknown to TVmaze", "Firefly {tvmaze-404}", "Firefly - S01E01 - TMDB Pilot.mkv"},
		{"TVmaze fails", "Firefly {tvmaze-182}", "Firefly - S01E01 - TMDB Pilot.mkv"},
		{"TMDB lookup fails", "Firefly {tvmaze-181}", "Firefly - S01E01 - TMDB Pilot.mkv"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := matchPath(newProviderFixture(t, "token"), settings.Defaults(), tt.folder, "S01E01.mkv")
			if got.Status != media.Ready || got.Proposed != tt.want || got.Candidate.Provider != media.ProviderTMDB {
				t.Fatalf("match = %s %q (%s), want %q", got.Status, got.Proposed, got.Message, tt.want)
			}
		})
	}
}

func TestMoviesIgnoreATVmazeID(t *testing.T) {
	for _, options := range []settings.Settings{settings.Defaults(), tvmazeOptions()} {
		fixture := newProviderFixture(t, "token")
		got := matchPath(fixture, options, "Some Movie {tvmaze-180}.mkv")
		if got.Status != media.Ready || got.Candidate.ID != 3 || fixture.tvmaze.Load() != 0 {
			t.Errorf("match = %s, %#v (%s)", got.Status, got.Candidate, got.Message)
		}
	}
}
