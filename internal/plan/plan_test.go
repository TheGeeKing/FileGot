package plan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/rename"
)

func TestFileDate(t *testing.T) {
	noon := time.Date(2024, 3, 2, 12, 0, 0, 0, time.Local)
	for _, test := range []struct {
		name      string
		candidate media.Candidate
		want      time.Time
	}{
		{"movie", media.Candidate{Kind: media.Movie, ReleaseDate: "2024-03-02"}, noon},
		{"episode", media.Candidate{Kind: media.Episode, AirDate: "2024-03-02", ReleaseDate: "2020-01-01"}, noon},
		{"episode without air date", media.Candidate{Kind: media.Episode, ReleaseDate: "2024-03-02", SeriesYear: 2024}, time.Time{}},
		{"year only", media.Candidate{Kind: media.Movie, ReleaseDate: "2024", Year: 2024}, time.Time{}},
		{"placeholder year", media.Candidate{Kind: media.Movie, ReleaseDate: "0001-01-01"}, time.Time{}},
		{"invalid", media.Candidate{Kind: media.Movie, ReleaseDate: "2024-13-40"}, time.Time{}},
	} {
		if got := fileDate(test.candidate); !got.Equal(test.want) {
			t.Errorf("%s: fileDate() = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestWriteMetadataWritesDestination(t *testing.T) {
	var wrote []string
	operations := []rename.Operation{
		{From: "old.mkv", To: "new.mkv"},
		{From: "skip.mkv", To: "skipped.mkv"},
	}
	pending := map[string]metadata.Values{
		"old.mkv": {Title: "New"},
	}
	failures, errs := WriteMetadata(
		context.Background(),
		func(path string, values metadata.Values) error {
			wrote = append(wrote, path)
			if values.Title != "New" {
				t.Fatalf("values = %#v", values)
			}
			return errors.New("write failed")
		},
		operations,
		pending,
	)
	if len(wrote) != 1 || wrote[0] != "new.mkv" {
		t.Fatalf("wrote = %#v, want destination path", wrote)
	}
	if failures["old.mkv"] == nil || len(errs) != 1 {
		t.Fatalf("failures = %#v errs = %#v", failures, errs)
	}
}

func TestWriteMetadataStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wrote []string
	failures, errs := WriteMetadata(ctx,
		func(path string, _ metadata.Values) error {
			wrote = append(wrote, path)
			cancel()
			return nil
		},
		[]rename.Operation{{From: "a.mkv", To: "x.mkv"}, {From: "b.mkv", To: "y.mkv"}},
		map[string]metadata.Values{"a.mkv": {Title: "A"}, "b.mkv": {Title: "B"}},
	)
	if len(wrote) != 1 || len(errs) != 1 || !errors.Is(failures["b.mkv"], context.Canceled) {
		t.Fatalf("wrote = %v, failures = %v", wrote, failures)
	}
}
