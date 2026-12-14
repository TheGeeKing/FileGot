package media

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseMultiEpisode(t *testing.T) {
	for name, want := range map[string][]int{
		"Show.S01E01E02.mkv":              {1, 2},
		"Show.S01E01E03E07.mkv":           {1, 3, 7},
		"Show S01E01 E02.mkv":             {1, 2},
		"Show_S01E01_E02.mkv":             {1, 2},
		"Show.S01E01.S01E03.mkv":          {1, 3},
		"Show.S01E01-E03.mkv":             {1, 2, 3},
		"Show.S01E01-03.720p.mkv":         {1, 2, 3},
		"Show.s01e09-e10.mkv":             {9, 10},
		"Show.S01E01-S01E02.mkv":          {1, 2},
		"Show.1x01-1x03.mkv":              {1, 2, 3},
		"Show - 1x01 - 1x02.mkv":          {1, 2},
		"Show - S01E01-E03 - Pilot.mkv":   {1, 2, 3},
		"ShowS01E01-E03.mkv":              {1, 2, 3},
		"4x4.S01E01E02.mkv":               {1, 2},
		"Show.S01E01-E10.mkv":             {1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		"Show - S01E01E03 - A + B.x.mkv":  {1, 3},
		"Show.2019.S01E01E02.1080p.x.mkv": {1, 2},
	} {
		got := Parse(name)
		if got.Kind != Episode || !got.MultiEpisode || got.Problem != "" || got.Season != 1 ||
			got.Episode != want[0] || !slices.Equal(got.Episodes, want) {
			t.Errorf("Parse(%q) = %+v, want episodes %v", name, got, want)
		}
	}
	if got := Parse("Show.2019.S01E01E02.mkv"); got.Query != "Show" || got.Year != 2019 {
		t.Errorf("title and year = %q, %d", got.Query, got.Year)
	}
}

func TestParseUnsupportedMultiEpisode(t *testing.T) {
	for _, name := range []string{
		"Show.S01E01-S02E03.mkv",
		"Show.S01E01S02E02.mkv",
		"Show.1x01-2x03.mkv",
		"Show.S01E03-E01.mkv",
		"Show.S01E03-E03.mkv",
		"Show.S01E03E01.mkv",
		"Show.S01E01E01.mkv",
		"Show.1x03-1x01.mkv",
		"Show.S01E01-E11.mkv",
		"Show.S01E01-E9999.mkv",
		"Show.S01E01-99.mkv",
		"Show.S01E00E01.mkv",
		"Show.S01E01-E.mkv",
		"Show.S01E01E.mkv",
		"Show.S01E01E02-E04.mkv",
		"Show.S01E01-E03E05.mkv",
		"Show.S01E01-E02-E03.mkv",
		"Show.S01E01E00002.mkv",
		"Show.1x01-03.mkv",
		"Show.1x01x02.mkv",
		"Show.1x01.1x02.mkv",
		"Show.S01E01+E02.mkv",
		"Show.S01E01 & E02.mkv",
		"Show.S01E01–E03.mkv",
		"Show S01E01 to E03.mkv",
		"Show.S01E01-1x03.mkv",
	} {
		got := Parse(name)
		if !got.MultiEpisode || got.Problem == "" || len(got.Episodes) != 0 {
			t.Errorf("Parse(%q) = %+v, want an unsupported multi-episode file", name, got)
		}
	}
}

func TestParseSingleEpisodeIsNotMulti(t *testing.T) {
	for _, name := range []string{
		"Show.S01E01.mkv",
		"Show.S01E01-720p.mkv",
		"Show.S01E01.1080p.x264.mkv",
		"Show - S01E01 - 24.mkv",
		"Show - S01E01 - E.T.mkv",
		"Show.1x01.5.1x264.mkv",
		"Show - 1x01 - Eight.mkv",
		"Show S01E01 4x4 Adventure.mkv",
		"Show.S01E01.1920x1080.mkv",
		"Show - S01E01 - To Echo.mkv",
	} {
		if got := Parse(name); got.MultiEpisode || got.Episode != 1 || got.Season != 1 {
			t.Errorf("Parse(%q) = %+v, want a single episode", name, got)
		}
	}
}

func TestDiscoverMarksOnlyBadNumberingUnsupported(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"Show.S01E01E02.mkv", "Show.S01E03-E01.mkv"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := Discover([]string{directory}, DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Status != Unmatched || files[1].Status != Unsupported || files[1].Message == "" {
		t.Fatalf("files = %+v", files)
	}
}
