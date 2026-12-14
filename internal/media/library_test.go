package media

import (
	"slices"
	"strings"
	"testing"
)

func TestLibraryFolders(t *testing.T) {
	for _, test := range []struct {
		name      string
		candidate Candidate
		want      []string
	}{
		{"movie", Candidate{Kind: Movie, Title: "Dune", Year: 2021}, []string{"Dune (2021)"}},
		{"movie without year", Candidate{Kind: Movie, Title: "Dune"}, []string{"Dune"}},
		{
			"episode uses the series year",
			Candidate{Kind: Episode, Title: "Severance", SeriesYear: 2022, Year: 2025, Season: 2, Episode: 1},
			[]string{"Severance (2022)", "Season 02"},
		},
		{"specials", Candidate{Kind: Episode, Title: "Show", Season: 0}, []string{"Show", "Season 00"}},
		{"sanitized", Candidate{Kind: Movie, Title: `..\..\Alien: Romulus?`, Year: 2024}, []string{".. .. Alien Romulus (2024)"}},
		{"reserved name", Candidate{Kind: Movie, Title: "Con"}, []string{"_Con"}},
		{"trailing dots", Candidate{Kind: Movie, Title: "Wait..."}, []string{"Wait"}},
		{"dot before the year", Candidate{Kind: Movie, Title: "Monsters, Inc.", Year: 2001}, []string{"Monsters, Inc. (2001)"}},
		{"reserved name with year", Candidate{Kind: Movie, Title: "Con", Year: 2020}, []string{"Con (2020)"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := LibraryFolders(test.candidate)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("LibraryFolders() = %q, %v, want %q", got, err, test.want)
			}
		})
	}
}

func TestLibraryFoldersRefusesUnusableTitles(t *testing.T) {
	for _, title := range []string{"", "  ", ".", "..", "???", "/"} {
		if folders, err := LibraryFolders(Candidate{Kind: Movie, Title: title, Year: 2020}); err == nil {
			t.Errorf("LibraryFolders(%q) = %q, want an error", title, folders)
		}
	}
}

func TestLibraryFoldersKeepsYearOfLongTitle(t *testing.T) {
	folders, err := LibraryFolders(Candidate{Kind: Movie, Title: strings.Repeat("a", 400), Year: 1999})
	if err != nil || !strings.HasSuffix(folders[0], " (1999)") || len(folders[0]) > 240 {
		t.Fatalf("LibraryFolders() = %q, %v", folders, err)
	}
}
