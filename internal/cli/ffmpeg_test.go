package cli

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TheGeeKing/FileGot/internal/rename"
)

const (
	fakeFFmpegHistory = "FILEGOT_TEST_FFMPEG_HISTORY"
	fakeFFmpegFails   = "FILEGOT_TEST_FFMPEG_FAILS"
)

// TestMain lets a copy of the test program stand in for ffmpeg.
func TestMain(m *testing.M) {
	switch name := filepath.Base(os.Args[0]); {
	case strings.HasPrefix(name, "ffmpeg"):
		os.Exit(fakeFFmpeg())
	case strings.HasPrefix(name, "ffprobe"):
		content, _ := os.ReadFile(os.Args[len(os.Args)-1])
		_, tags := splitTags(content)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"format": map[string]any{"tags": tags}})
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// splitTags separates the content of a fake video from the tags on its last line.
func splitTags(content []byte) (video string, tags map[string]string) {
	tags = make(map[string]string)
	video, line, _ := strings.Cut(string(content), "\n")
	_ = json.Unmarshal([]byte(line), &tags)
	return video, tags
}

// fakeFFmpeg adds the tags it is given, and meanwhile acts as another FileGot that
// changes the same files. It fails unless that one is kept out.
func fakeFFmpeg() int {
	if os.Getenv(fakeFFmpegFails) != "" {
		return 1
	}
	// Done already, so that it gives up at once instead of waiting for its turn.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	other := rename.NewManager(os.Getenv(fakeFFmpegHistory)).WithContext(ctx)
	if err := other.Exclusive(func(*rename.Manager) error { return nil }); !errors.Is(err, context.Canceled) {
		_, _ = os.Stderr.WriteString("another process could change the files")
		return 1
	}
	var input string
	added := make(map[string]string)
	for index, argument := range os.Args {
		switch argument {
		case "-i":
			input = os.Args[index+1]
		case "-metadata":
			key, value, _ := strings.Cut(os.Args[index+1], "=")
			added[key] = value
		}
	}
	content, err := os.ReadFile(input)
	if err != nil {
		return 1
	}
	video, tags := splitTags(content)
	maps.Copy(tags, added)
	line, err := json.Marshal(tags)
	if err != nil || os.WriteFile(os.Args[len(os.Args)-1], []byte(video+"\n"+string(line)), 0o600) != nil {
		return 1
	}
	return 0
}

// installFakeFFmpeg makes it and ffprobe the only programs in PATH.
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
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(directory, name+suffix), content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", directory)
	t.Setenv(fakeFFmpegHistory, historyPath)
}

func (f *fixture) tags(path string) map[string]string {
	f.t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	_, tags := splitTags(content)
	return tags
}

func (f *fixture) prefer(key string, value any) {
	f.t.Helper()
	content, err := os.ReadFile(f.env.PreferencesPath)
	if err != nil {
		f.t.Fatal(err)
	}
	f.preferences = make(map[string]any)
	if err := json.Unmarshal(content, &f.preferences); err != nil {
		f.t.Fatal(err)
	}
	f.preferences[key] = value
	f.configure()
}

func TestMissingMetadataIsWrittenToNamedFiles(t *testing.T) {
	for _, command := range []string{"rename", "organize"} {
		t.Run(command, func(t *testing.T) {
			f := newFixture(t)
			installFakeFFmpeg(t, f.env.HistoryPath)
			f.preferences["library.movie"] = f.movies
			f.preferences["behavior.write_embedded_metadata"] = true
			f.preferences["behavior.embedded_metadata.date_released"] = false
			f.preferences["behavior.set_file_dates"] = true
			source := f.file("Dune.2021.mp4")
			named := filepath.Join(f.media, "Dune (2021).mp4")
			if command == "organize" {
				named = filepath.Join(f.movies, "Dune (2021)", "Dune (2021).mp4")
			}
			date := time.Date(2021, 9, 15, 12, 0, 0, 0, time.Local)
			assertDated := func() {
				t.Helper()
				if info, err := os.Stat(named); err != nil || !info.ModTime().Equal(date) {
					t.Fatalf("the file is not dated: %v", err)
				}
			}

			// The first run renames, but cannot write.
			t.Setenv(fakeFFmpegFails, "1")
			if code := f.run(command, "--apply", source); code != 1 {
				t.Fatalf("exit code = %d", code)
			}
			if code := f.run(command, "--apply", "--json", named); code != 1 || f.report().Applied ||
				f.report().Files[0].Status != "metadata" || f.report().Files[0].Message == "" {
				t.Fatalf("a second failure: exit code = %d, stdout = %s", code, &f.stdout)
			}
			t.Setenv(fakeFFmpegFails, "")

			before := f.tree()
			f.succeed(command, "--json", named)
			f.assertUnchanged(before)
			if rows := f.report().Files; rows[0].Status != "metadata" || rows[0].To != "" {
				t.Fatalf("rows = %+v", rows)
			}
			f.succeed(command, "--apply", "--json", named)
			if result := f.report(); !result.Applied || result.Files[0].Status != "done" {
				t.Fatalf("report = %+v", result)
			}
			if tags := f.tags(named); tags["title"] != "Dune" || tags["date"] != "" {
				t.Fatalf("tags = %v", tags)
			}
			assertDated()

			// A field that is chosen later is added.
			f.prefer("behavior.embedded_metadata.date_released", true)
			f.succeed(command, "--apply", named)
			if tags := f.tags(named); tags["title"] != "Dune" || tags["date"] != "2021-09-15" {
				t.Fatalf("tags = %v", tags)
			}
			assertDated()

			before = f.tree()
			f.succeed(command, "--apply", "--json", named)
			f.assertUnchanged(before)
			assertRows(t, f.report().Files, row{From: named, Status: "unchanged"})
		})
	}
}

func TestLostDateIsSetAgain(t *testing.T) {
	f := newFixture(t)
	f.preferences["behavior.set_file_dates"] = true
	f.succeed("rename", "--apply", f.file("Dune.2021.mkv"))
	named := filepath.Join(f.media, "Dune (2021).mkv")
	// As when the date could not be set after the rename.
	if err := os.Chtimes(named, time.Time{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.succeed("rename", "--json", named)
	if rows := f.report().Files; rows[0].Status != "metadata" || !strings.Contains(rows[0].Message, "date") {
		t.Fatalf("rows = %+v", rows)
	}
	f.succeed("rename", "--apply", named)
	info, err := os.Stat(named)
	if want := time.Date(2021, 9, 15, 12, 0, 0, 0, time.Local); err != nil || !info.ModTime().Equal(want) {
		t.Fatalf("modified %v, want %v", info.ModTime(), want)
	}
	f.succeed("rename", "--json", named)
	assertRows(t, f.report().Files, row{From: named, Status: "unchanged"})
}

// Undo can only give back dates that the history knows.
func TestDateSetDespiteAMetadataFailureCountsAsAChange(t *testing.T) {
	f := newFixture(t)
	f.preferences["behavior.set_file_dates"] = true
	f.succeed("rename", "--apply", f.file("Dune.2021.mkv"))
	named := filepath.Join(f.media, "Dune (2021).mkv")
	if err := os.Chtimes(named, time.Time{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // nothing can write the metadata
	f.preferences = map[string]any{
		"tmdb.token": savedToken, "behavior.set_file_dates": true, "behavior.write_embedded_metadata": true,
	}
	if code := f.run("rename", "--apply", "--json", named); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	info, err := os.Stat(named)
	if want := time.Date(2021, 9, 15, 12, 0, 0, 0, time.Local); err != nil || !info.ModTime().Equal(want) {
		t.Fatalf("modified %v, want %v", info.ModTime(), want)
	}
	if result := f.report(); !result.Applied || !strings.Contains(result.Files[0].Message, "metadata was not written") {
		t.Fatalf("report = %+v", result)
	}
}

func TestFileThatWasNeverDatedKeepsItsDate(t *testing.T) {
	f := newFixture(t)
	f.preferences["behavior.set_file_dates"] = true
	named := f.file("Dune (2021).mkv")
	f.configure()
	before := f.tree()
	f.succeed("rename", "--apply", named)
	f.assertUnchanged(before)
}
