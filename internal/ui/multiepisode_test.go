package ui

import (
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestMultiEpisodeFileIsNeverPairedWithOneExpectedEpisode(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{Path: "Show.S01E01E02.mkv", Parsed: media.Parse("Show.S01E01E02.mkv"), Status: media.Unmatched},
		{
			Imported: true, Status: media.Expected,
			Parsed:    media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
			Candidate: media.Candidate{ID: 2, Kind: media.Episode, Title: "Show", Season: 1, Episode: 1, EpisodeTitle: "Pilot"},
		},
	}

	application.reconcileExpectedEpisodes()
	if len(application.files) != 2 || application.files[0].Status != media.Unmatched {
		t.Fatalf("automatic pairing changed the files: %+v", application.files)
	}
	if err := application.pairExpected(0, 1); err == nil {
		t.Fatal("manual pairing succeeded")
	}
}
