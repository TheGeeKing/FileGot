package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/mediainfo"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

const technicalTemplate = "{n} {s00e00} {vf}"

func saveEpisodeTemplate(t *testing.T, application *Application, template string) {
	t.Helper()
	options := application.settings.Load()
	options.NamingMode, options.EpisodeTemplate = settings.NamingAdvanced, template
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.refreshNames()
	application.tasks.Wait()
}

func localEpisode(bindings map[string]string) media.File {
	return media.File{
		Path:      filepath.Join("media", "Show.S01E01.mkv"),
		Parsed:    media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
		Technical: mediainfo.Metadata{Bindings: bindings},
	}
}

func assertAwaitingTechnicalName(t *testing.T, application *Application, file media.File) {
	t.Helper()
	if !file.IsExpectedEpisode() || file.Proposed != "" || file.Message != "waiting for a local file" {
		t.Fatalf("row should be a usable expected episode without a name: %#v", file)
	}
	if got := application.fileColumnText(file, 2); got != "Name completed after pairing" {
		t.Fatalf("proposed name column = %q", got)
	}
}

func TestImportedEpisodeGetsItsTechnicalNameWhenPaired(t *testing.T) {
	application := newTestApplication(t)
	saveEpisodeTemplate(t, application, technicalTemplate)
	importTestEpisodes(t, application, 1, "Show", tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})
	assertAwaitingTechnicalName(t, application, application.files[0])

	application.files = append(application.files, localEpisode(map[string]string{"vf": "1080p"}))
	if err := application.pairExpected(1, 0); err != nil {
		t.Fatal(err)
	}
	if got := application.files[0]; got.Status != media.Ready || got.Proposed != "Show S01E01 1080p.mkv" {
		t.Fatalf("paired row = %s %q", got.Status, got.Proposed)
	}

	if err := application.unpairExpected(0); err != nil {
		t.Fatal(err)
	}
	_, expected := expectedRows(application.files)
	if expected < 0 {
		t.Fatalf("expected episode was not restored: %#v", application.files)
	}
	assertAwaitingTechnicalName(t, application, application.files[expected])
}

func TestExpectedEpisodeSurvivesTechnicalTemplateChange(t *testing.T) {
	application := newTestApplication(t)
	importTestEpisodes(t, application, 1, "Show", tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})

	saveEpisodeTemplate(t, application, technicalTemplate)
	assertAwaitingTechnicalName(t, application, application.files[0])

	saveEpisodeTemplate(t, application, "{n} {s00e00}")
	if got := application.files[0]; !got.IsExpectedEpisode() || got.Proposed != "Show S01E01" {
		t.Fatalf("row after removing the technical value = %s %q", got.Status, got.Proposed)
	}
}

func TestUnpairedEpisodeForgetsTheFileItWasPairedWith(t *testing.T) {
	application := newTestApplication(t)
	saveEpisodeTemplate(t, application, technicalTemplate)
	paired := localEpisode(map[string]string{"vf": "1080p"})
	paired.Imported, paired.Status = true, media.Ready
	paired.Candidate = media.Candidate{ID: 1, Kind: media.Episode, Title: "Show", Season: 1, Episode: 1}
	application.files = []media.File{paired}

	if err := application.unpairExpected(0); err != nil {
		t.Fatal(err)
	}
	application.refreshNames()
	application.tasks.Wait()

	assertAwaitingTechnicalName(t, application, application.files[1])
	if application.files[1].Technical.Bindings != nil {
		t.Fatalf("expected episode kept technical data: %#v", application.files[1].Technical)
	}
}

func TestPairingReportsTechnicalValueMissingFromFile(t *testing.T) {
	application := newTestApplication(t)
	saveEpisodeTemplate(t, application, technicalTemplate)
	importTestEpisodes(t, application, 1, "Show", tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})
	application.files = append(application.files, localEpisode(map[string]string{"cf": "mkv"}))

	err := application.pairExpected(1, 0)
	if err == nil || !strings.Contains(err.Error(), "binding vf is unavailable") {
		t.Fatalf("pairing error = %v", err)
	}
}

func TestExpectedEpisodeReportsOtherTemplateErrors(t *testing.T) {
	application := newTestApplication(t)
	importTestEpisodes(t, application, 1, "Show", tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})

	// The show has no first air date, which no local file can provide.
	saveEpisodeTemplate(t, application, "{n} {y} {s00e00} {vf}")
	if got := application.files[0]; got.Status != media.Error || !strings.Contains(got.Message, "binding y is unavailable") {
		t.Fatalf("row = %s %q", got.Status, got.Message)
	}
	_, err := application.importEpisodes(tmdb.Show{ID: 2, Name: "Other"},
		[]tmdb.Episode{{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1}})
	if err == nil || !strings.Contains(err.Error(), "binding y is unavailable") {
		t.Fatalf("import error = %v", err)
	}
}

func TestTemplateChangeUsesTechnicalValuesOfPairedFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows command fixture")
	}
	application := newTestApplication(t)
	directory := t.TempDir()
	executable := filepath.Join(directory, "mediainfo.cmd")
	output := `{"media":{"track":[{"@type":"General"},{"@type":"Video","Width":"1920","Height":"1080"}]}}`
	if err := os.WriteFile(executable, []byte("@echo "+output+"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	local := localEpisode(nil)
	local.Path = filepath.Join(directory, "Show.S01E01.mkv")
	if err := os.WriteFile(local.Path, []byte("media"), 0o644); err != nil {
		t.Fatal(err)
	}
	options := application.settings.Load()
	options.MediaInfoExecutable = executable
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{local}
	importTestEpisodes(t, application, 1, "Show", tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})

	saveEpisodeTemplate(t, application, technicalTemplate)

	if got := application.files[0]; got.Status != media.Ready || got.Proposed != "Show S01E01 1080p.mkv" {
		t.Fatalf("paired row = %s %q: %s", got.Status, got.Proposed, got.Message)
	}
}
