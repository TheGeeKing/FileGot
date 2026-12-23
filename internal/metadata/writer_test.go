package metadata

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestWriteInPlaceMP4UsesFFmpegAndReplacesOriginal(t *testing.T) {
	dir := t.TempDir()
	source := dir + "/movie.mp4"
	if err := os.WriteFile(source, []byte("original"), 0o640); err != nil {
		t.Fatal(err)
	}
	var got []string
	writer := &Writer{run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		got = append([]string(nil), args...)
		return nil, os.WriteFile(args[len(args)-1], []byte("tagged"), 0o600)
	}}
	err := writer.WriteInPlace(source, Values{
		Title: "Pilot", OriginalTitle: "Original Pilot", Date: "2024-01-02",
		Series: "Show", Season: 1, Episode: 2, TMDBID: 42, Overview: "Story",
		IsEpisode: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"copy", "title=Pilot", "original_title=Original Pilot", "date=2024-01-02",
		"show=Show", "season_number=1", "episode_sort=2", "tmdb_id=42", "synopsis=Story",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("ffmpeg args missing %q: %v", want, got)
		}
	}
	content, _ := os.ReadFile(source)
	if string(content) != "tagged" {
		t.Fatalf("original not replaced: %q", content)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %o, want 0640 preserved from original", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestFFmpegMetadataEntriesKeepsSeasonZeroForSpecials(t *testing.T) {
	entries := ffmpegMetadataEntries(Values{
		Title: "Special", Series: "Show", Season: 0, Episode: 1, IsEpisode: true,
	})
	var season string
	for _, entry := range entries {
		if entry.key == "season_number" {
			season = entry.value
		}
	}
	if season != "0" {
		t.Fatalf("season_number = %q, want 0 for specials", season)
	}
	movie := ffmpegMetadataEntries(Values{Title: "Movie", Season: 0})
	for _, entry := range movie {
		if entry.key == "season_number" && entry.value != "" {
			t.Fatalf("movie season_number = %q, want empty", entry.value)
		}
	}
}

func TestSupportedContainers(t *testing.T) {
	for _, path := range []string{"movie.mkv", "movie.mp4", "movie.m4v", "movie.mov"} {
		if !Supported(path) {
			t.Errorf("%s should support metadata", path)
		}
	}
	if Supported("movie.avi") {
		t.Fatal("AVI should remain unchanged")
	}
}

func TestValuesFilteredKeepsOnlySelectedFields(t *testing.T) {
	values := Values{
		Title: "T", OriginalTitle: "O", Date: "2024-01-02", Overview: "Story",
		Genre: "Drama", LawRating: "PG", TMDBID: 7, Series: "Show", Season: 1, Episode: 2,
		Directors: []string{"D"}, Writers: []string{"W"}, Actors: []string{"A"}, IsEpisode: true,
	}
	fields := WriteFields{Title: true, Comment: true}
	got := values.Filtered(fields)
	if got.Title != "T" || got.Overview != "Story" || got.OriginalTitle != "" ||
		got.Date != "" || got.Genre != "" || got.Series != "" || got.TMDBID != 0 ||
		len(got.Directors) != 0 || !got.IsEpisode {
		t.Fatalf("filtered = %#v", got)
	}
}

func TestDiffersComparesRequestedMetadata(t *testing.T) {
	writer := &Writer{run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"format":{"tags":{"TITLE":"Pilot","tmdb_id":"42"}}}`), nil
	}}
	different, err := writer.Differs("episode.mp4", Values{Title: "Pilot", TMDBID: 42})
	if err != nil || different {
		t.Fatalf("matching metadata: different=%v err=%v", different, err)
	}
	different, err = writer.Differs("episode.mp4", Values{Title: "Another", TMDBID: 42})
	if err != nil || !different {
		t.Fatalf("changed metadata: different=%v err=%v", different, err)
	}
}

func TestRunToolTimesOutHungCommands(t *testing.T) {
	writer := &Writer{
		timeout: 20 * time.Millisecond,
		run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	_, err := writer.runTool("hung-tool")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestSeasonIsNotWrittenWithoutSeriesInfo(t *testing.T) {
	fields := AllWriteFields()
	fields.SeriesInfo = false
	values := Values{Title: "Pilot", Series: "Show", Season: 3, Episode: 4, IsEpisode: true}.Filtered(fields)

	for _, entry := range ffmpegMetadataEntries(values) {
		if entry.key == "season_number" && entry.value != "" {
			t.Errorf("MP4 season_number = %q, want none", entry.value)
		}
	}
	if season := expectedMatroskaTags(values)["60:PART_NUMBER"]; season != "" {
		t.Errorf("expected MKV season = %q, want none", season)
	}
	tags := matroskaTags{}
	mergeMatroskaTags(&tags, values)
	if season, found := matroskaTagMap(tags)["60:PART_NUMBER"]; found {
		t.Errorf("MKV season = %q, want none", season)
	}
}

// tmdbValues and tvmazeValues are what two matches of one file write. TVmaze
// has none of the cleared fields.
func tmdbValues() Values {
	return Values{
		Title: "Wrong Pilot", OriginalTitle: "Wrong Original", Series: "Wrong Show", Season: 1, Episode: 1,
		TMDBID: 77, LawRating: "TV-MA", Genre: "Drama", IsEpisode: true,
		Directors: []string{"Wrong Director"}, Writers: []string{"Wrong Writer"}, Actors: []string{"Wrong Actor"},
	}
}

func tvmazeValues() Values {
	return Values{
		Title: "The Train Job", Series: "Firefly", Season: 1, Episode: 1, IsEpisode: true,
		Cleared: WriteFields{
			OriginalTitle: true, LawRating: true, Directors: true, Writers: true, Actors: true, TMDBID: true,
		},
	}
}

func TestFilteredClearsOnlySelectedFields(t *testing.T) {
	fields := AllWriteFields()
	fields.Actors, fields.LawRating = false, false
	got := tvmazeValues().Filtered(fields).Cleared
	if want := (WriteFields{OriginalTitle: true, Directors: true, Writers: true, TMDBID: true}); got != want {
		t.Errorf("cleared = %+v, want %+v", got, want)
	}
}

func TestMP4DiffersWhileAClearedValueRemains(t *testing.T) {
	tags := ""
	writer := &Writer{run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"format":{"tags":{"title":"Pilot"` + tags + `}}}`), nil
	}}
	values := Values{Title: "Pilot", Cleared: WriteFields{TMDBID: true, Actors: true}}
	for _, tt := range []struct {
		tags string
		want bool
	}{
		{"", false}, {`,"TMDB_ID":"77"`, true}, {`,"artist":"Wrong Actor"`, true}, {`,"rating":"TV-MA"`, false},
	} {
		tags = tt.tags
		if got, err := writer.Differs("episode.mp4", values); err != nil || got != tt.want {
			t.Errorf("tags %q: different = %t, %v; want %t", tags, got, err, tt.want)
		}
	}
}

func TestAnotherProviderReplacesOldTagsIntegration(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe", "mkvextract", "mkvmerge", "mkvpropedit"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	for _, extension := range []string{".mkv", ".mp4"} {
		t.Run(extension, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "episode"+extension)
			if output, err := exec.Command(
				"ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=16x16:rate=1",
				"-t", "1", "-c:v", "mpeg4", path,
			).CombinedOutput(); err != nil {
				t.Fatalf("create video: %v: %s", err, output)
			}
			writer := NewWriter()
			old, kept := tmdbValues(), tvmazeValues()
			kept.Cleared.Actors = false
			if err := writer.WriteInPlace(path, old); err != nil {
				t.Fatal(err)
			}
			if different, err := writer.Differs(path, old); err != nil || different {
				t.Fatalf("first match: different = %t, %v", different, err)
			}
			for _, values := range []Values{kept, tvmazeValues()} {
				if different, err := writer.Differs(path, values); err != nil || !different {
					t.Fatalf("before writing: different = %t, %v", different, err)
				}
				if err := writer.WriteInPlace(path, values); err != nil {
					t.Fatal(err)
				}
				if different, err := writer.Differs(path, values); err != nil || different {
					t.Fatalf("after writing: different = %t, %v", different, err)
				}
				// The actor is an old value until it is cleared too.
				actor := Values{Actors: old.Actors, Season: -1}
				if gone, err := writer.Differs(path, actor); err != nil || gone != values.Cleared.Actors {
					t.Errorf("old actor gone = %t, %v; want %t", gone, err, values.Cleared.Actors)
				}
			}
			if different, err := writer.Differs(path, Values{Genre: "Drama", Season: -1}); err != nil || different {
				t.Errorf("a value that is merely empty was not kept: %t, %v", different, err)
			}
		})
	}
}
