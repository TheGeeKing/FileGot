package media

import (
	"path/filepath"
	"strings"
	"testing"
)

func providerEpisode(provider Provider) Candidate {
	return Candidate{
		Provider: provider, ID: 180, Kind: Episode, Title: "Firefly", SeriesYear: 2002,
		Season: 1, Episode: 2, EpisodeTitle: "The Train Job",
	}
}

func TestProviderTokensNameTheSourceOfAMatch(t *testing.T) {
	movie := Candidate{ID: 1, Kind: Movie, Title: "Dune", Year: 2021}
	for _, tt := range []struct {
		name      string
		candidate Candidate
		want      string
	}{
		{"TMDB episode", providerEpisode(ProviderTMDB), "Firefly [tmdb-180].mkv"},
		{"TVmaze episode", providerEpisode(ProviderTVmaze), "Firefly [tvmaze-180].mkv"},
		{"TMDB movie", movie, "Dune [tmdb-1].mkv"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			simple := "{series} [{provider}-{provider_id}]"
			if tt.candidate.Kind == Movie {
				simple = "{title} [{provider}-{provider_id}]"
			}
			if got, err := Format(simple, "a.mkv", tt.candidate); err != nil || got != tt.want {
				t.Errorf("simple name = %q, %v; want %q", got, err, tt.want)
			}
			got, err := FormatAdvanced("{n} [{provider}-{provider_id}]", "a.mkv", tt.candidate)
			if err != nil || got != tt.want {
				t.Errorf("advanced name = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestTMDBTokensFailForAnotherProvider(t *testing.T) {
	candidate := providerEpisode(ProviderTVmaze)
	check := func(pattern, name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "only available for TMDB matches") ||
			!strings.Contains(err.Error(), "{provider_id}") {
			t.Errorf("%s = %q, error %v; want a clear refusal", pattern, name, err)
		}
	}
	simple := "{series} [tmdb-{tmdb_id}]"
	name, err := Format(simple, "a.mkv", candidate)
	check(simple, name, err)
	for _, advanced := range []string{"{n} {tmdbid}", "{n} {tmdbid.pad(8)}"} {
		name, err = FormatAdvanced(advanced, "a.mkv", candidate)
		check(advanced, name, err)
	}

	// An optional fragment is left out, as for any other missing value.
	name, err = FormatAdvanced(`{n}{" [tmdb-$tmdbid]"}`, "a.mkv", candidate)
	if err != nil || name != "Firefly.mkv" {
		t.Errorf("optional fragment = %q, %v; want it left out", name, err)
	}
}

func TestTitleIDsOfTwoProvidersDiffer(t *testing.T) {
	if providerEpisode(ProviderTMDB).TitleID() == providerEpisode(ProviderTVmaze).TitleID() {
		t.Error("the same number from TMDB and TVmaze is taken for one series")
	}
}

func TestIDHintReadsTVmazeIDs(t *testing.T) {
	path := filepath.Join("Firefly {tvmaze-180}", "Firefly S01E02.mkv")
	got, found := IDHint(path)
	if want := (Identifier{Source: TVMAZE, Value: "180"}); !found || got != want {
		t.Errorf("IDHint(%q) = %#v, %v; want %#v", path, got, found, want)
	}
}

func TestProviderKeys(t *testing.T) {
	for provider, want := range map[Provider][2]string{
		ProviderTMDB: {"tmdb", "TMDB"}, ProviderTVmaze: {"tvmaze", "TVmaze"},
	} {
		if provider.Key() != want[0] || provider.Label() != want[1] ||
			ParseProvider(want[0]) != provider || !provider.Known() {
			t.Errorf("%q: key %q, label %q", provider, provider.Key(), provider.Label())
		}
	}
	if ParseProvider("other").Known() {
		t.Error("an unknown provider is accepted")
	}
}
