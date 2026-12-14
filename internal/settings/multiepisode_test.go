package settings

import (
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestFormatMultiEpisodeName(t *testing.T) {
	candidate := media.Candidate{
		Kind: media.Episode, Title: "Show", Season: 1, Episode: 1, Episodes: []int{1, 2, 3},
		EpisodeTitle: "Pilot + Second Episode + Third Episode",
	}
	simple := Defaults()
	got, err := simple.FormatName("Show.S01E01-E03.mkv", candidate)
	if want := "Show - S01E01-E03 - Pilot + Second Episode + Third Episode.mkv"; err != nil || got != want {
		t.Fatalf("Clean preset = %q, %v, want %q", got, err, want)
	}

	advanced := Defaults()
	advanced.NamingMode = NamingAdvanced
	for template, want := range map[string]string{
		`{n} {s00e00}`:               "Show S01E01-E03.mkv",
		`{n} {sxe}`:                  "Show 1x01-1x03.mkv",
		`{n} S{s.pad(2)}E{e.pad(2)}`: "Show S01E01-E03.mkv",
		`{n} {s00e00} {t.lower()}`:   "Show S01E01-E03 pilot + second episode + third episode.mkv",
	} {
		advanced.EpisodeTemplate = template
		if got, err := advanced.FormatName("a.mkv", candidate); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", template, got, err, want)
		}
	}

	candidate.Episodes = []int{1, 3}
	got, err = simple.FormatName("a.mkv", candidate)
	if want := "Show - S01E01E03 - Pilot + Second Episode + Third Episode.mkv"; err != nil || got != want {
		t.Fatalf("separate episodes = %q, %v, want %q", got, err, want)
	}
	if parsed := media.Parse(got); len(parsed.Episodes) != 2 || parsed.Episodes[1] != 3 {
		t.Fatalf("new name reads back as %v", parsed.Episodes)
	}
}
