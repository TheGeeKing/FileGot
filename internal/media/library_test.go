package media

import (
	"path/filepath"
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
			got, err := LibraryFolders(test.candidate, DefaultSpecialsFolder)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("LibraryFolders() = %q, %v, want %q", got, err, test.want)
			}
		})
	}
}

func TestLibraryFoldersRefusesUnusableTitles(t *testing.T) {
	for _, title := range []string{"", "  ", ".", "..", "???", "/"} {
		if folders, err := LibraryFolders(Candidate{Kind: Movie, Title: title, Year: 2020}, DefaultSpecialsFolder); err == nil {
			t.Errorf("LibraryFolders(%q) = %q, want an error", title, folders)
		}
	}
}

func TestLibraryFoldersKeepsYearOfLongTitle(t *testing.T) {
	folders, err := LibraryFolders(Candidate{Kind: Movie, Title: strings.Repeat("a", 400), Year: 1999}, DefaultSpecialsFolder)
	if err != nil || !strings.HasSuffix(folders[0], " (1999)") || len(folders[0]) > 240 {
		t.Fatalf("LibraryFolders() = %q, %v", folders, err)
	}
}

func TestLibraryFoldersUsesTheChosenSpecialsFolder(t *testing.T) {
	if want := []string{"Season 00", "Season 0", "Specials"}; !slices.Equal(SpecialsFolders(), want) {
		t.Fatalf("SpecialsFolders() = %q, want %q", SpecialsFolders(), want)
	}
	for _, folder := range SpecialsFolders() {
		for season, want := range map[int]string{0: folder, 1: "Season 01"} {
			got, err := LibraryFolders(Candidate{Kind: Episode, Title: "Lost", Season: season, Episode: 1}, folder)
			if err != nil || !slices.Equal(got, []string{"Lost", want}) {
				t.Errorf("season %d with %q = %q, %v", season, folder, got, err)
			}
		}
		// Whichever is chosen, a file organized with any of them is read back.
		if got := Parse(filepath.Join("Lost", folder, "E03.mkv")); got.Query != "Lost" || got.Season != 0 || got.Episode != 3 {
			t.Errorf("Parse in %q = %#v, want special 3 of Lost", folder, got)
		}
	}
}
