package ui

import (
	"path/filepath"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

func TestNamingExampleShowsFoldersOfMediaCenters(t *testing.T) {
	episode := media.Candidate{ID: 2, Kind: media.Episode, Title: "Show", SeriesYear: 2020, Season: 1, Episode: 2}
	options := settings.Defaults()
	for _, test := range []struct{ mode, template, want string }{
		{settings.NamingSimple, "{plex.id}", "Show - S01E02 -.mkv"},
		{settings.NamingAdvanced, "{n} - {s00e00}", "Show - S01E02.mkv"},
		{settings.NamingAdvanced, `{n}{" plex"}`, "Show plex.mkv"},
		{settings.NamingAdvanced, "{plex}", filepath.Join("Show (2020)", "Season 01", "Show (2020) - s01e02.mkv")},
		{settings.NamingAdvanced, `{"$plex.id"}`, filepath.Join("Show (2020) {tmdb-2}", "Season 01", "Show (2020) - s01e02.mkv")},
	} {
		options.NamingMode, options.EpisodeTemplate = test.mode, test.template
		got, err := namingExample(options, "episode.mkv", episode, media.ExampleTechnicalMetadata())
		if err != nil || got != test.want {
			t.Errorf("%s %s: example = %q, %v, want %q", test.mode, test.template, got, err, test.want)
		}
	}
	options.EpisodeTemplate = "{plex.id}"
	episode.ID = 0
	if _, err := namingExample(options, "episode.mkv", episode, media.ExampleTechnicalMetadata()); err == nil {
		t.Error("a missing ID should be an error")
	}
}
