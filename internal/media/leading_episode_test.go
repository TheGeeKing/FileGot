package media

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseLeadingEpisodeNumber(t *testing.T) {
	seasonal := Parsed{Kind: Episode, Query: "Lost", Season: 1, Episode: 2}
	showWide := Parsed{Kind: Episode, Query: "Lost", ShowEpisode: 5}
	tests := []struct {
		path string
		want Parsed
	}{
		{filepath.Join("Lost", "1x02.mkv"), seasonal},
		{filepath.Join("Lost", "Season 1", "1x02 - Title.mkv"), seasonal},
		{filepath.Join("Lost", "1x02.Title.1080p.mkv"), seasonal},
		{filepath.Join("Lost", "1x02 1920x1080.mkv"), seasonal},
		{filepath.Join("Lost", "1x02 - 1969.mkv"), seasonal},
		{filepath.Join("Lost", "1x02.-.1969.mkv"), seasonal},
		{filepath.Join("Lost (2004)", "1x02.mkv"), Parsed{Kind: Episode, Query: "Lost", Year: 2004, Season: 1, Episode: 2}},
		{filepath.Join("Lost", "E05.mkv"), showWide},
		{filepath.Join("Lost", "Season 2", "e05 - Title.mkv"), Parsed{Kind: Episode, Query: "Lost", Season: 2, Episode: 5}},
		{filepath.Join("Lost", "Saison 02", "E05.mkv"), Parsed{Kind: Episode, Query: "Lost", Season: 2, Episode: 5}},
		{filepath.Join("Lost", "Season 2 Web", "E05.mkv"), Parsed{Kind: Episode, Query: "Lost", Season: 2, Episode: 5}},
		{filepath.Join("Lost", "S00", "E05.mkv"), Parsed{Kind: Episode, Query: "Lost", Episode: 5}},
		{filepath.Join("Lost", "E05.Title.1080p.mkv"), showWide},
		{filepath.Join("Lost", "E05 - Part E2.mkv"), showWide},
		{filepath.Join("Lost", "1x02 - Part E2.mkv"), seasonal},
		{filepath.Join("Anime", "3x3.Eyes.E02.mkv"), Parsed{Kind: Episode, Query: "3x3 Eyes", ShowEpisode: 2}},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			if got := Parse(test.path); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", test.path, got, test.want)
			}
		})
	}
}

func TestParseLeadingNumberMovie(t *testing.T) {
	tests := []struct {
		name string // below a Movies folder
		want Parsed
	}{
		{"1920x1080.mkv", Parsed{Kind: Movie, Query: "1920x1080"}},
		{"E11even.mkv", Parsed{Kind: Movie, Query: "E11even"}},
		{"E.T. (1982).mkv", Parsed{Kind: Movie, Query: "E T", Year: 1982}},
		{"E20 II (2021).mkv", Parsed{Kind: Movie, Query: "E20 II", Year: 2021}},
		{"10x10.2018.1080p.mkv", Parsed{Kind: Movie, Query: "10x10", Year: 2018}},
		{"10x10 {tmdb-5}.mkv", Parsed{Kind: Movie, Query: "10x10"}},
		{filepath.Join("10x10 (2018)", "10x10.mkv"), Parsed{Kind: Movie, Query: "10x10"}},
		{filepath.Join("10x10 (2018)", "10x10.1080p.mkv"), Parsed{Kind: Movie, Query: "10x10"}},
		{filepath.Join("10x10 (2018) {imdb-tt123}", "10x10.mkv"), Parsed{Kind: Movie, Query: "10x10"}},
		{filepath.Join("E20 II (2021)", "E20 II.mkv"), Parsed{Kind: Movie, Query: "E20 II"}},
		{filepath.Join("3x3 Eyes", "3x3 Eyes - 05.mkv"), Parsed{Kind: Movie, Query: "3x3 Eyes 05"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join("Movies", test.name)
			if got := Parse(path); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", path, got, test.want)
			}
		})
	}
}

func TestParseLeadingMultiEpisode(t *testing.T) {
	seasonless := Parsed{
		Kind: Episode, Query: "Lost", MultiEpisode: true,
		Problem: "multi-episode numbering without a season is not supported",
	}
	tests := []struct {
		path string
		want Parsed
	}{
		{filepath.Join("Lost", "E01-02.mkv"), seasonless},
		{filepath.Join("Lost", "E01-E02.mkv"), seasonless},
		{filepath.Join("Lost", "Season 2", "E01-02.mkv"), Parsed{
			Kind: Episode, Query: "Lost", Season: 2, Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true,
		}},
		{filepath.Join("Lost", "Season 2", "E02-01.mkv"), Parsed{
			Kind: Episode, Query: "Lost", Season: 2, MultiEpisode: true,
			Problem: "multi-episode range does not ascend",
		}},
		{filepath.Join("Lost", "E01-720p.mkv"), Parsed{Kind: Episode, Query: "Lost", ShowEpisode: 1}},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			if got := Parse(test.path); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", test.path, got, test.want)
			}
		})
	}
}
