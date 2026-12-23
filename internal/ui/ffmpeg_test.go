package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
)

const fakeFFmpegHistory = "FILEGOT_TEST_FFMPEG_HISTORY"

// TestMain lets a copy of the test program stand in for ffmpeg.
func TestMain(m *testing.M) {
	if strings.HasPrefix(filepath.Base(os.Args[0]), "ffmpeg") {
		os.Exit(fakeFFmpeg())
	}
	os.Exit(m.Run())
}

// fakeFFmpeg remuxes by copying, and meanwhile acts as another FileGot that
// changes the same files. It fails unless that one is kept out.
func fakeFFmpeg() int {
	// Done already, so that it gives up at once instead of waiting for its turn.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	other := rename.NewManager(os.Getenv(fakeFFmpegHistory)).WithContext(ctx)
	if err := other.Exclusive(func(*rename.Manager) error { return nil }); !errors.Is(err, context.Canceled) {
		_, _ = os.Stderr.WriteString("another process could change the files")
		return 1
	}
	input := os.Args[len(os.Args)-1]
	for index, argument := range os.Args {
		if argument == "-i" {
			input = os.Args[index+1]
		}
	}
	content, err := os.ReadFile(input)
	if err == nil {
		err = os.WriteFile(os.Args[len(os.Args)-1], content, 0o600)
	}
	if err != nil {
		return 1
	}
	return 0
}

// installFakeFFmpeg makes it the only program in PATH.
func installFakeFFmpeg(t *testing.T, historyPath string) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "ffmpeg"+suffix), content, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	t.Setenv(fakeFFmpegHistory, historyPath)
}

func TestOtherProcessesWaitForMetadata(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.WriteEmbeddedMetadata = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(t.TempDir(), "history.json")
	application.renamer = rename.NewManager(history)
	installFakeFFmpeg(t, history)
	path := filepath.Join(t.TempDir(), "old.mp4")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{{
		Path: path, Proposed: "new.mp4", Status: media.Ready,
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie"},
	}}

	application.writeMetadata()
	application.tasks.Wait()
	if got := application.status.Text; got != "Wrote metadata to 1 file(s)." {
		t.Fatalf("writing metadata: %s", got)
	}

	application.applyRename()
	application.tasks.Wait()
	if got := application.status.Text; !strings.Contains(got, "and wrote metadata") {
		t.Fatalf("renaming: %s", got)
	}
}

func TestWriteMetadataRefusesWhileAnotherProcessWorks(t *testing.T) {
	application := newTestApplication(t)
	path := filepath.Join(t.TempDir(), "movie.mp4")
	application.files = []media.File{{
		Path: path, Proposed: "movie.mp4", Status: media.Ready,
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie"},
	}}
	if err := application.renamer.Exclusive(func(*rename.Manager) error {
		application.writeMetadata()
		application.tasks.Wait()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !dialogShows(application, "FileGot is changing files") || application.busy {
		t.Fatalf("status = %q", application.status.Text)
	}
}
