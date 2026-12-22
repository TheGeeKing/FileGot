package media

import (
	"path/filepath"
	"testing"
)

func TestParseKeepsTitleWordsThatAreAlsoReleaseTags(t *testing.T) {
	tests := []struct {
		path  string
		query string
		year  int
	}{
		{path: "Charlotte's Web (2006).mkv", query: "Charlotte's Web", year: 2006},
		{path: "Madame Web (2024).mkv", query: "Madame Web", year: 2024},
		{path: "The Dark Web (2020).mkv", query: "The Dark Web", year: 2020},
		{path: "Dual (2022).mkv", query: "Dual", year: 2022},
		{path: "Multi.S01E01.mkv", query: "Multi"},
		{path: "The.Dark.Web.mkv", query: "The Dark Web"},
		{path: "2024 - Madame Web.mkv", query: "Madame Web", year: 2024},
		{path: "2022 - Dual.mkv", query: "Dual", year: 2022},
		{path: "(2022) Dual.mkv", query: "Dual", year: 2022},
		{path: "Madame.Web.2024.1080p.WEB-DL.x264.mkv", query: "Madame Web", year: 2024},
		{path: "madame.web.2024.1080p.web.h264.mkv", query: "madame web", year: 2024},
		{path: "MADAME.WEB.2024.1080P.WEB.H264.mkv", query: "MADAME WEB", year: 2024},
		{path: filepath.Join("Madame Web (2024)", "S01E01.mkv"), query: "Madame Web", year: 2024},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) { checkTitle(t, test.path, test.query, test.year) })
	}
}

func TestParseStripsReleaseTagsThatAreAlsoTitleWords(t *testing.T) {
	tests := []struct {
		path  string
		query string
		year  int
	}{
		{path: "Movie.2020.MULTi.1080p.WEB.x264.mkv", query: "Movie", year: 2020},
		{path: "Movie.2020.WEB-GROUP.mkv", query: "Movie", year: 2020},
		{path: "Movie (2020) web.mkv", query: "Movie", year: 2020},
		{path: "Movie [2020] Dual.mkv", query: "Movie", year: 2020},
		{path: "Movie.MULTi.2020.1080p.mkv", query: "Movie", year: 2020},
		{path: "Movie.WEB.2020.mkv", query: "Movie", year: 2020},
		{path: "Movie.1080p.WEB-DL.mkv", query: "Movie"},
		{path: "Movie.WEB-DL.1080p.mkv", query: "Movie"},
		{path: "Movie.WEB-GROUP.mkv", query: "Movie"},
		{path: "MOVIE.WEB-GROUP.mkv", query: "MOVIE"},
		{path: "Movie.MULTi.mkv", query: "Movie"},
		{path: "movie.web-dl.mkv", query: "movie"},
		{path: "movie.multi.web.x264.mkv", query: "movie"},
		{path: "Movie.Dual.Audio.1080p.mkv", query: "Movie"},
		{path: "Movie.Multi.French.1080p.mkv", query: "Movie"},
		{path: "Movie.Multi.VF.1080p.mkv", query: "Movie"},
		{path: "Movie.Multi.UHD.BluRay.mkv", query: "Movie"},
		{path: "Movie.Dual.Latino.1080p.mkv", query: "Movie"},
		{path: "Movie.Dual.VF.1080p.mkv", query: "Movie"},
		{path: "Movie.Dual.VO.1080p.mkv", query: "Movie"},
		{path: "Movie.Dual.AC3.1080p.mkv", query: "Movie"},
		{path: "Movie.Web.UHD.x265.mkv", query: "Movie"},
		{path: "movie.web.4k.x265.mkv", query: "movie"},
		{path: "movie.web.10bit.1080p.mkv", query: "movie"},
		{path: "1917.WEB-DL.mkv", query: "1917"},
		{path: "1917.web.x264.mkv", query: "1917"},
		{path: "2024 - Movie WEB-DL.mkv", query: "Movie", year: 2024},
		{path: "300.MULTI.2006.1080p.mkv", query: "300", year: 2006},
		{path: "1917.MULTI.2019.mkv", query: "1917", year: 2019},
		{path: "IT.MULTI.2017.mkv", query: "IT", year: 2017},
		{path: "300.WEB.2006.mkv", query: "300", year: 2006},
		{path: "Movie.Multi.2020.1080p.mkv", query: "Movie", year: 2020},
		{path: "Show.Multi.S01E01.mkv", query: "Show"},
		{path: "Show.WEB.S01E01.mkv", query: "Show"},
		{path: filepath.Join("Show", "WEB-DL", "S01E01.mkv"), query: "Show"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) { checkTitle(t, test.path, test.query, test.year) })
	}
}

func TestParseSkipsFoldersNamedAfterAReleaseTag(t *testing.T) {
	tests := []struct {
		path  string
		query string
		year  int
	}{
		{path: "Breaking Bad/Multi/S01E01.mkv", query: "Breaking Bad"},
		{path: "Breaking Bad/dual/S01E01E02.mkv", query: "Breaking Bad"},
		{path: "Breaking Bad/Web/66.mkv", query: "Breaking Bad"},
		{path: "Breaking Bad/Season 1 Web/S01E01.mkv", query: "Breaking Bad"},
		{path: "Dual (2022)/S01E01.mkv", query: "Dual", year: 2022},
		{path: "The Dark Web/S01E01.mkv", query: "The Dark Web"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			checkTitle(t, test.path, test.query, test.year)
			if hints := ParentHints(test.path); len(hints) != 1 || hints[0].Query != test.query {
				t.Errorf("ParentHints(%q) = %#v, want only %q", test.path, hints, test.query)
			}
		})
	}
}

func checkTitle(t *testing.T, path, query string, year int) {
	t.Helper()
	if got := Parse(path); got.Query != query || got.Year != year {
		t.Errorf("Parse(%q) = %q (%d), want %q (%d)", path, got.Query, got.Year, query, year)
	}
}
