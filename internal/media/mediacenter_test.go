package media

import (
	"path"
	"slices"
	"strings"
	"testing"
)

var (
	centerMovie   = Candidate{ID: 438631, Kind: Movie, Title: "Dune: Part Two", Year: 2024}
	centerEpisode = Candidate{
		ID: 100088, Kind: Episode, Title: "The Last of Us", SeriesYear: 2023,
		Season: 1, Episode: 3, EpisodeTitle: "Long, Long Time",
	}
)

func with(candidate Candidate, change func(*Candidate)) Candidate {
	change(&candidate)
	return candidate
}

// The documented layouts: README.md shows the same paths.
func TestMediaCenterLayouts(t *testing.T) {
	const (
		movie    = "Dune Part Two (2024)"
		show     = "The Last of Us (2023)"
		plex     = "/Season 01/The Last of Us (2023) - s01e03 - Long, Long Time.mkv"
		kodi     = "/Season 01/The Last of Us (2023) S01E03.mkv"
		emby     = "/Season 1/The Last of Us - S01E03 - Long, Long Time.mkv"
		jellyfin = "/Season 01/The Last of Us (2023) S01E03 Long, Long Time.mkv"
	)
	for _, test := range []struct {
		pattern   string
		candidate Candidate
		want      string
	}{
		{"{plex}", centerMovie, movie + "/" + movie + ".mkv"},
		{"{kodi}", centerMovie, movie + "/" + movie + ".mkv"},
		{"{emby}", centerMovie, movie + "/" + movie + ".mkv"},
		{"{jellyfin}", centerMovie, movie + "/" + movie + ".mkv"},
		{"{plex.id}", centerMovie, movie + " {tmdb-438631}/" + movie + " {tmdb-438631}.mkv"},
		{"{kodi.id}", centerMovie, movie + " {tmdb=438631}/" + movie + " {tmdb=438631}.mkv"},
		{"{emby.id}", centerMovie, movie + " [tmdbid=438631]/" + movie + " [tmdbid=438631].mkv"},
		{"{jellyfin.id}", centerMovie, movie + " [tmdbid-438631]/" + movie + " [tmdbid-438631].mkv"},
		{"{plex}", centerEpisode, show + plex},
		{"{kodi}", centerEpisode, show + kodi},
		{"{emby}", centerEpisode, show + emby},
		{"{jellyfin}", centerEpisode, show + jellyfin},
		{"{plex.id}", centerEpisode, show + " {tmdb-100088}" + plex},
		{"{kodi.id}", centerEpisode, show + " {tmdb=100088}" + kodi},
		{"{emby.id}", centerEpisode, show + " [tmdbid=100088]" + emby},
		{"{jellyfin.id}", centerEpisode, show + " [tmdbid-100088]" + jellyfin},
	} {
		t.Run(string(test.candidate.Kind)+test.pattern, func(t *testing.T) {
			if err := ValidateAdvancedPattern(test.candidate.Kind, test.pattern); err != nil {
				t.Fatal(err)
			}
			assertLayout(t, test.pattern, test.candidate, test.want)
		})
	}
}

// A TVmaze ID written as a TMDB one would name another show.
func TestMediaCenterTagsNameTheProviderOfTheMatch(t *testing.T) {
	candidate := with(centerEpisode, func(c *Candidate) { c.Provider, c.ID = ProviderTVmaze, 46562 })
	for pattern, tag := range map[string]string{
		"{plex.id}":     "{tvmaze-46562}",
		"{kodi.id}":     "{tvmaze=46562}",
		"{emby.id}":     "[tvmazeid=46562]",
		"{jellyfin.id}": "[tvmazeid-46562]",
	} {
		folders, err := AdvancedLibraryFolders(pattern, candidate, DefaultSpecialsFolder)
		if err != nil {
			t.Errorf("%s: %v", pattern, err)
			continue
		}
		if want := "The Last of Us (2023) " + tag; folders[0] != want {
			t.Errorf("%s: series folder = %q, want %q", pattern, folders[0], want)
		}
		// FileGot recognizes the show again from its own folder.
		want := Identifier{Source: TVMAZE, Value: "46562"}
		if got, ok := IDHint(path.Join(folders[0], "episode.mkv")); !ok || got != want {
			t.Errorf("%s: IDHint() = %#v, %t, want %#v", pattern, got, ok, want)
		}
	}
}

// assertLayout checks the filename and the folders of a template, written as
// one slash-separated path below the library root.
func assertLayout(t *testing.T, pattern string, candidate Candidate, want string) {
	t.Helper()
	name, err := FormatAdvanced(pattern, "release.mkv", candidate)
	if err != nil {
		t.Fatal(err)
	}
	if name != path.Base(want) {
		t.Errorf("name = %q, want %q", name, path.Base(want))
	}
	folders, err := AdvancedLibraryFolders(pattern, candidate, DefaultSpecialsFolder)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(folders, "/"); got != path.Dir(want) {
		t.Errorf("folders = %q, want %q", got, path.Dir(want))
	}
}

func TestMediaCenterOptionalMetadata(t *testing.T) {
	assertLayout(t, "{plex}", Candidate{Kind: Movie, Title: "Dune"}, "Dune/Dune.mkv")
	assertLayout(t, "{jellyfin}", Candidate{Kind: Episode, Title: "Show", Season: 10, Episode: 2},
		"Show/Season 10/Show S10E02.mkv")
	// Season 0 holds the specials.
	special := Candidate{Kind: Episode, Title: "Show", SeriesYear: 2020, Episode: 1, EpisodeTitle: "Pilot"}
	assertLayout(t, "{plex}", special, "Show (2020)/Season 00/Show (2020) - s00e01 - Pilot.mkv")
	assertLayout(t, "{kodi}", special, "Show (2020)/Season 00/Show (2020) S00E01.mkv")
	assertLayout(t, "{emby}", special, "Show (2020)/Season 0/Show - S00E01 - Pilot.mkv")
	assertLayout(t, "{jellyfin}", special, "Show (2020)/Season 00/Show (2020) S00E01 Pilot.mkv")
}

func TestMediaCenterMultiEpisodeFiles(t *testing.T) {
	consecutive := with(centerEpisode, func(c *Candidate) { c.Episodes, c.EpisodeTitle = []int{3, 4, 5}, "" })
	separate := with(centerEpisode, func(c *Candidate) { c.Episodes, c.EpisodeTitle = []int{3, 5}, "" })
	const show = "The Last of Us (2023)/"
	for helper, want := range map[string][2]string{
		"{plex}":     {"Season 01/The Last of Us (2023) - s01e03-e05.mkv", "Season 01/The Last of Us (2023) - s01e03e05.mkv"},
		"{kodi}":     {"Season 01/The Last of Us (2023) S01E03-E05.mkv", "Season 01/The Last of Us (2023) S01E03E05.mkv"},
		"{emby}":     {"Season 1/The Last of Us - S01E03-E05.mkv", "Season 1/The Last of Us - S01E03E05.mkv"},
		"{jellyfin}": {"Season 01/The Last of Us (2023) S01E03-E05.mkv", "Season 01/The Last of Us (2023) S01E03E05.mkv"},
	} {
		assertLayout(t, helper, consecutive, show+want[0])
		assertLayout(t, helper, separate, show+want[1])
	}
}

func TestMediaCenterSanitizesEverySegment(t *testing.T) {
	for title, want := range map[string]string{
		`..\../Alien: Romulus?`: ".. .. Alien Romulus",
		"Face/Off":              "Face Off",
		"Con":                   "_Con",
		"Wait...":               "Wait",
	} {
		assertLayout(t, "{plex}", Candidate{Kind: Movie, Title: title}, want+"/"+want+".mkv")
	}
	assertLayout(t, "{plex.id}", Candidate{ID: 7, Kind: Movie, Title: "Monsters, Inc."},
		"Monsters, Inc. {tmdb-7}/Monsters, Inc. {tmdb-7}.mkv")
	assertLayout(t, "{plex}",
		Candidate{Kind: Episode, Title: "a/../b", Season: 1, Episode: 1, EpisodeTitle: `..\c`},
		"a .. b/Season 01/a .. b - s01e01 - .. c.mkv")
}

// Only a name that ends or starts with the title may need changes to it.
func TestMediaCenterKeepsSeriesTitleInsideTheFilename(t *testing.T) {
	swat := Candidate{Kind: Episode, Title: "S.W.A.T.", SeriesYear: 2017, Season: 1, Episode: 2, EpisodeTitle: "Pilot"}
	assertLayout(t, "{emby}", swat, "S.W.A.T. (2017)/Season 1/S.W.A.T. - S01E02 - Pilot.mkv")
	swat.SeriesYear = 0
	assertLayout(t, "{kodi}", swat, "S.W.A.T/Season 01/S.W.A.T. S01E02.mkv")
	assertLayout(t, "{emby}", Candidate{Kind: Episode, Title: "Con", SeriesYear: 2020, Season: 1, Episode: 2},
		"Con (2020)/Season 1/Con - S01E02.mkv")
}

func TestMediaCenterLeavesOutUnusableEpisodeTitle(t *testing.T) {
	for _, title := range []string{"?", "???", "...", " "} {
		episode := Candidate{Kind: Episode, Title: "Show", Season: 1, Episode: 2, EpisodeTitle: title}
		assertLayout(t, "{plex}", episode, "Show/Season 01/Show - s01e02.mkv")
		assertLayout(t, "{emby}", episode, "Show/Season 1/Show - S01E02.mkv")
	}
}

func TestMediaCenterKeepsYearAndIDOfLongTitle(t *testing.T) {
	long := strings.Repeat("a", 400)
	name := strings.Repeat("a", 200) + " (1999) {tmdb-1234567}"
	assertLayout(t, "{plex.id}", Candidate{ID: 1234567, Kind: Movie, Title: long, Year: 1999}, name+"/"+name+".mkv")

	episode, err := FormatAdvanced("{kodi}", "a.mkv", Candidate{Kind: Episode, Title: long, SeriesYear: 1999, Season: 2, Episode: 3})
	if err != nil || !strings.HasSuffix(episode, " (1999) S02E03.mkv") {
		t.Fatalf("name = %q, %v", episode, err)
	}
}

func TestMediaCenterRefusesMissingMetadata(t *testing.T) {
	for _, test := range []struct {
		name, pattern string
		candidate     Candidate
		want          string
	}{
		{"season", "{plex}", with(centerEpisode, func(c *Candidate) { c.Season = -1 }), "season number is required"},
		{"episode", "{plex}", with(centerEpisode, func(c *Candidate) { c.Episode = 0 }), "episode number is required"},
		{"title", "{kodi}", with(centerMovie, func(c *Candidate) { c.Title = "" }), "title"},
		{"unusable title", "{kodi}", with(centerMovie, func(c *Candidate) { c.Title = ".." }), "title"},
		{"movie ID", "{plex.id}", with(centerMovie, func(c *Candidate) { c.ID = 0 }), "ID"},
		{"series ID", `{"${emby.id}"}`, with(centerEpisode, func(c *Candidate) { c.ID = 0 }), "ID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if name, err := FormatAdvanced(test.pattern, "a.mkv", test.candidate); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("FormatAdvanced() = %q, %v, want an error about %q", name, err, test.want)
			}
			if folders, err := AdvancedLibraryFolders(test.pattern, test.candidate, DefaultSpecialsFolder); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("AdvancedLibraryFolders() = %q, %v, want an error about %q", folders, err, test.want)
			}
		})
	}
}

// Everything around a helper only changes the filename, never the folders.
func TestMediaCenterCombinesWithTemplateText(t *testing.T) {
	const folder = "Dune Part Two (2024)/"
	for pattern, want := range map[string]string{
		`{plex}{" - $y"}`:                 folder + "Dune Part Two (2024) - 2024.mkv",
		`{n} / {plex}`:                    folder + "Dune Part Two Dune Part Two (2024).mkv",
		`../{plex}`:                       folder + ".. Dune Part Two (2024).mkv",
		`{plex.upper().space('.')}`:       folder + "DUNE.PART.TWO.(2024).mkv",
		`{"[$plex]"}`:                     folder + "[Dune Part Two (2024)].mkv",
		`{"$plex.id"}`:                    "Dune Part Two (2024) {tmdb-438631}/Dune Part Two (2024) {tmdb-438631}.mkv",
		`{"$plex.id.upper() - $y"}`:       "Dune Part Two (2024) {tmdb-438631}/DUNE PART TWO (2024) {TMDB-438631} - 2024.mkv",
		`{"$plex.idea"}`:                  folder + "Dune Part Two (2024).idea.mkv",
		`{plex.id ? "a" : "b"}`:           "Dune Part Two (2024) {tmdb-438631}/a.mkv",
		`{plex.id != "x" && y ? "a" : n}`: "Dune Part Two (2024) {tmdb-438631}/a.mkv",
		`{"${plex.id}"}`:                  "Dune Part Two (2024) {tmdb-438631}/Dune Part Two (2024) {tmdb-438631}.mkv",
		`{y == 1999 ? plex : n}`:          folder + "Dune Part Two.mkv",
		`{plex != "" ? "movie" : "none"}`: folder + "movie.mkv",
		`{n} plex`:                        folder + "Dune Part Two plex.mkv",
	} {
		t.Run(pattern, func(t *testing.T) {
			if err := ValidateAdvancedPattern(Movie, pattern); err != nil {
				t.Fatal(err)
			}
			assertLayout(t, pattern, centerMovie, want)
		})
	}
}

func TestMediaCenterRefusesSeveralLayouts(t *testing.T) {
	for _, pattern := range []string{"{plex}{kodi}", "{plex} {plex.id}", `{y ? plex : emby}`, `{"$plex $jellyfin"}`} {
		if err := ValidateAdvancedPattern(Movie, pattern); err == nil || !strings.Contains(err.Error(), "only one media center") {
			t.Errorf("ValidateAdvancedPattern(%s) = %v", pattern, err)
		}
	}
	if err := ValidateAdvancedPattern(Movie, "{plex} {plex}"); err != nil {
		t.Error(err)
	}
	for _, pattern := range []string{"{plex.name}", "{n.id}", "{plex.id.id}", "{plex[0]}"} {
		if err := ValidateAdvancedPattern(Movie, pattern); err == nil {
			t.Errorf("ValidateAdvancedPattern(%s) should fail", pattern)
		}
	}
}

func TestMediaCenterEditorSupport(t *testing.T) {
	names := func(pattern string) []string {
		var names []string
		for _, completion := range AdvancedTemplateCompletions(Episode, pattern, len(pattern)) {
			names = append(names, completion.InsertText)
		}
		return names
	}
	for _, kind := range []Kind{Movie, Episode} {
		catalog := AdvancedTemplateCatalog(kind)
		for _, helper := range []string{"plex", "kodi", "emby", "jellyfin"} {
			item, ok := advancedSyntax(catalog, helper)
			if !ok || item.Description == "" || item.Example == "" {
				t.Errorf("%s catalog item %s = %#v", kind, helper, item)
			}
		}
	}
	for pattern, want := range map[string][]string{
		"{ple": {"plex", "plex.id"}, "{jel": {"jellyfin", "jellyfin.id"}, "{kodi.i": {"id", "initialName()"}, `{"$emby.i`: {"id", "initialName()"},
		"{n.i": {"initialName()"}, "{plex.id.i": {"initialName()"},
	} {
		if got := names(pattern); !slices.Equal(got, want) {
			t.Errorf("completions of %s = %q, want %q", pattern, got, want)
		}
	}
	for _, pattern := range []string{"{plex.replace(", "{plex.id.replace("} {
		if help := AdvancedTemplateSignatureHelp(Movie, pattern, len(pattern)); help == nil || help.Name != "replace" {
			t.Errorf("signature help of %s = %#v", pattern, help)
		}
	}
	if AdvancedTemplateUsesTechnicalMetadata("{plex.id}") {
		t.Error("media center helpers need no technical metadata")
	}
}

func TestAdvancedLibraryFoldersWithoutHelper(t *testing.T) {
	assertLayout(t, "{n} - {s00e00}", centerEpisode, "The Last of Us (2023)/Season 01/The Last of Us - S01E03.mkv")
}
