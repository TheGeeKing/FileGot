package ui

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/mediainfo"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

// failTechnicalNaming selects a template that needs MediaInfo, which is missing.
// It leaves the current names alone.
func failTechnicalNaming(t *testing.T, application *Application, template string) {
	t.Helper()
	options := application.settings.Load()
	options.NamingMode, options.EpisodeTemplate = settings.NamingAdvanced, template
	options.MediaInfoExecutable = filepath.Join(t.TempDir(), "missing-mediainfo")
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
}

func importThreeEpisodes(t *testing.T, application *Application) {
	t.Helper()
	importTestEpisodes(t, application, 1, "Show",
		tmdb.Episode{Name: "One", SeasonNumber: 1, EpisodeNumber: 1},
		tmdb.Episode{Name: "Two", SeasonNumber: 1, EpisodeNumber: 2},
		tmdb.Episode{Name: "Three", SeasonNumber: 1, EpisodeNumber: 3},
	)
}

func TestFailedPairingChangeLeavesTheListUnchanged(t *testing.T) {
	for _, template := range []string{`{n}{" [$vf]"}`, "{n} {s00e00} {vf}"} {
		t.Run(template, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{localFile("media", "Show.S01E03.mkv")}
			importThreeEpisodes(t, application)
			if file := application.files[0]; !file.IsEpisodePairing() || file.Candidate.Episode != 3 {
				t.Fatalf("file was not paired with S01E03: %#v", file)
			}
			failTechnicalNaming(t, application, template)
			before := slices.Clone(application.files)

			for attempt := 1; attempt <= 2; attempt++ {
				if err := application.pairExpected(0, 1); err == nil {
					t.Fatalf("attempt %d succeeded without MediaInfo", attempt)
				}
				if !reflect.DeepEqual(application.files, before) {
					t.Errorf("attempt %d changed the list: %d rows, want the same %d", attempt, len(application.files), len(before))
				}
			}

			application.files[0].Technical = mediainfo.Metadata{Bindings: map[string]string{"vf": "1080p"}}
			if err := application.pairExpected(0, 1); err != nil {
				t.Fatal(err)
			}
			if file := application.files[0]; !file.IsEpisodePairing() || file.Candidate.Episode != 1 {
				t.Fatalf("file was not paired with S01E01: %#v", file)
			}
			waiting := []int{}
			for _, file := range application.files[1:] {
				if !file.IsExpectedEpisode() {
					t.Fatalf("unexpected row: %#v", file)
				}
				waiting = append(waiting, file.Candidate.Episode)
			}
			if !slices.Equal(waiting, []int{2, 3}) {
				t.Fatalf("expected episodes = %v, want [2 3]", waiting)
			}
		})
	}
}

func TestAlignmentFailingPartwayLeavesTheListUnchanged(t *testing.T) {
	application := newTestApplication(t)
	importThreeEpisodes(t, application)
	failTechnicalNaming(t, application, "{n} {s00e00} {vf}")
	readable := media.File{
		Path: "readable.mkv", Parsed: media.Parsed{Kind: media.Episode},
		Technical: mediainfo.Metadata{Bindings: map[string]string{"vf": "1080p"}},
	}
	unreadable := media.File{Path: "unreadable.mkv", Parsed: media.Parsed{Kind: media.Episode}}
	application.files = append(application.files, readable, unreadable)
	before := slices.Clone(application.files)

	for attempt := 1; attempt <= 2; attempt++ {
		if err := application.alignExpectedEpisodes([]int{3, 4}, 0); err == nil {
			t.Fatalf("attempt %d succeeded without MediaInfo", attempt)
		}
		if !reflect.DeepEqual(application.files, before) {
			t.Fatalf("attempt %d changed the list to %#v", attempt, application.files)
		}
	}
}

func TestFailedPairingRemovalLeavesTheListUnchanged(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{localFile("media", "Show.S01E03.mkv")}
	importThreeEpisodes(t, application)
	// The show has no first air date.
	failTechnicalNaming(t, application, "{n} {y} {s00e00}")
	before := slices.Clone(application.files)

	for attempt := 1; attempt <= 2; attempt++ {
		if err := application.unpairExpected(0); err == nil {
			t.Fatalf("attempt %d succeeded without a year", attempt)
		}
		if !reflect.DeepEqual(application.files, before) {
			t.Fatalf("attempt %d changed the list to %#v", attempt, application.files)
		}
	}
}

func TestFailedAutomaticPairingKeepsEveryRow(t *testing.T) {
	application := newTestApplication(t)
	importThreeEpisodes(t, application)
	failTechnicalNaming(t, application, "{n} {s00e00} {vf}")
	local := localFile("media", "Show.S01E03.mkv")
	application.files = append(application.files, local)
	want := slices.Clone(application.files)

	for attempt := 1; attempt <= 2; attempt++ {
		application.reconcileExpectedEpisodes()
		file := application.files[len(application.files)-1]
		if file.Status != media.Error || file.Message == "" {
			t.Fatalf("attempt %d did not report the error: %#v", attempt, file)
		}
		// The error is reported on the row of the local file, which is all that changes.
		want[3].Status, want[3].Message = file.Status, file.Message
		if !reflect.DeepEqual(application.files, want) {
			t.Fatalf("attempt %d changed the list to %#v", attempt, application.files)
		}
	}
}
