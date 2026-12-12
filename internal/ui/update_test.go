package ui

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/update"
)

func TestUpdateCheckDue(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		enabled bool
		version string
		last    time.Time
		want    bool
	}{
		{"never checked", true, "0.4.0", time.Unix(0, 0), true},
		{"a day ago", true, "0.4.0", now.Add(-24 * time.Hour), true},
		{"an hour ago", true, "0.4.0", now.Add(-time.Hour), false},
		{"clock moved back", true, "0.4.0", now.Add(time.Hour), true},
		{"turned off", false, "0.4.0", time.Unix(0, 0), false},
		{"go run", true, "", time.Unix(0, 0), false},
		{"local build", true, "0.0.1", time.Unix(0, 0), false},
	}
	for _, tt := range tests {
		if got := updateCheckDue(tt.enabled, tt.version, tt.last, now); got != tt.want {
			t.Errorf("%s: updateCheckDue() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestOfferUpdateShowsDialog(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)

	application.offerUpdate("0.4.0", &update.Release{Version: "0.5.0", Notes: "* notes"})

	overlay := application.window.Canvas().Overlays().Top()
	if overlay == nil || !slices.ContainsFunc(test.LaidOutObjects(overlay), func(object fyne.CanvasObject) bool {
		label, ok := object.(*widget.Label)
		return ok && label.Text == "FileGot 0.5.0 is available. You have 0.4.0."
	}) {
		t.Fatal("update dialog should name both versions")
	}
}

func TestUpdateWithoutDownloadIsCheckedAgain(t *testing.T) {
	application := newTestApplication(t)
	before := application.settings.LastUpdateCheck()

	err := fmt.Errorf("FileGot 0.5.0: %w", update.ErrNoDownload)
	application.showUpdateResult("0.4.0", nil, err, false)

	if got := application.settings.LastUpdateCheck(); !got.Equal(before) {
		t.Fatalf("last check = %v, want it unchanged", got)
	}
}

// fakeReleases serves a signed 0.5.0 Windows release and makes application
// trust it. A non-nil hold replaces the response for the zip.
func fakeReleases(t *testing.T, application *Application, hold http.HandlerFunc) {
	t.Helper()
	const name = "FileGot-0.5.0-windows-amd64.zip"
	directory := t.TempDir()

	file, err := os.Create(filepath.Join(directory, name))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("FileGot.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("new program")); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	seed := base64.StdEncoding.EncodeToString(private.Seed())
	if err := update.SignRelease(directory, seed, public); err != nil {
		t.Fatal(err)
	}

	files := http.FileServer(http.Dir(directory))
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/latest":
			var assets []update.Asset
			for _, asset := range []string{name, "SHA256SUMS", "SHA256SUMS.sig"} {
				assets = append(assets, update.Asset{Name: asset, URL: server.URL + "/" + asset})
			}
			_ = json.NewEncoder(writer).Encode(map[string]any{"tag_name": "v0.5.0", "assets": assets})
		case hold != nil && request.URL.Path == "/"+name:
			hold(writer, request)
		default:
			files.ServeHTTP(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	application.updates = &update.Client{
		HTTP: server.Client(), APIURL: server.URL + "/latest",
		GOOS: "windows", GOARCH: "amd64", Key: public,
	}
}

// newUpdateTestApplication returns an application whose updates replace a
// throwaway program, and the path of that program.
func newUpdateTestApplication(t *testing.T) (*Application, string) {
	t.Helper()
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)

	executable := filepath.Join(t.TempDir(), "FileGot.exe")
	if err := os.WriteFile(executable, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	application.executable = func() (string, error) { return executable, nil }
	return application, executable
}

func latestRelease(t *testing.T, application *Application) *update.Release {
	t.Helper()
	release, err := application.updates.Latest(context.Background(), "0.4.0")
	if err != nil {
		t.Fatal(err)
	}
	return release
}

// dialogShows reports whether the top dialog has a label containing text.
func dialogShows(application *Application, text string) bool {
	overlay := application.window.Canvas().Overlays().Top()
	return overlay != nil && slices.ContainsFunc(test.LaidOutObjects(overlay), func(object fyne.CanvasObject) bool {
		label, ok := object.(*widget.Label)
		return ok && strings.Contains(label.Text, text)
	})
}

func assertProgram(t *testing.T, executable, want string) {
	t.Helper()
	if got, err := os.ReadFile(executable); err != nil || string(got) != want {
		t.Fatalf("program = %q, %v; want %q", got, err, want)
	}
}

func assertNothingStaged(t *testing.T, executable string) {
	t.Helper()
	staged, err := filepath.Glob(filepath.Join(filepath.Dir(executable), ".filegot-update-*"))
	if err != nil || len(staged) != 0 {
		t.Fatalf("staged files left: %v, %v", staged, err)
	}
}

func TestFindUpdate(t *testing.T) {
	for _, manual := range []bool{false, true} {
		application, _ := newUpdateTestApplication(t)
		fakeReleases(t, application, nil)

		application.findUpdate("0.4.0", manual)
		application.updateTasks.Wait()

		if !dialogShows(application, "FileGot 0.5.0 is available") {
			t.Fatalf("manual=%v: update was not offered", manual)
		}
		if time.Since(application.settings.LastUpdateCheck()) > time.Minute {
			t.Fatalf("manual=%v: check was not recorded", manual)
		}
	}
}

func TestFindUpdateFailure(t *testing.T) {
	for _, manual := range []bool{false, true} {
		application, _ := newUpdateTestApplication(t)
		server := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(server.Close)
		application.updates = &update.Client{HTTP: server.Client(), APIURL: server.URL}
		before := application.settings.LastUpdateCheck()

		application.findUpdate("0.4.0", manual)
		application.updateTasks.Wait()

		if shown := application.window.Canvas().Overlays().Top() != nil; shown != manual {
			t.Fatalf("manual=%v: dialog shown = %v", manual, shown)
		}
		if !application.settings.LastUpdateCheck().Equal(before) {
			t.Fatalf("manual=%v: failed check was recorded", manual)
		}
	}
}

func TestCheckingAgainWhileCheckingOffersOnce(t *testing.T) {
	application, _ := newUpdateTestApplication(t)
	application.settings.SetSkippedVersion("0.5.0")
	answer := make(chan struct{})
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests++
		<-answer
		_, _ = writer.Write([]byte(`{"tag_name":"v0.5.0","assets":[` +
			`{"name":"FileGot-0.5.0-windows-amd64.zip","browser_download_url":"https://example.invalid/zip"}]}`))
	}))
	t.Cleanup(server.Close)
	application.updates = &update.Client{
		HTTP: server.Client(), APIURL: server.URL, GOOS: "windows", GOARCH: "amd64",
	}

	application.findUpdate("0.4.0", false)
	application.findUpdate("0.4.0", true)
	close(answer)
	application.updateTasks.Wait()

	// The manual request shows even the skipped version, in a single dialog.
	if requests != 1 || len(application.window.Canvas().Overlays().List()) != 1 {
		t.Fatalf("requests = %d, dialogs = %d", requests, len(application.window.Canvas().Overlays().List()))
	}
	if !dialogShows(application, "is available") {
		t.Fatal("manual request should be answered")
	}
}

func TestRestartWarnsAboutTheFileList(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		application, _ := newUpdateTestApplication(t)
		if loaded {
			application.files = []media.File{{Path: "show.mkv"}}
		}

		application.offerRestart()

		if got := dialogShows(application, "file list will be cleared"); got != loaded {
			t.Errorf("loaded=%v: warned = %v", loaded, got)
		}
	}
}

func TestSkippedVersionIsOnlyOfferedManually(t *testing.T) {
	tests := []struct {
		name    string
		skipped string
		manual  bool
		offered bool
	}{
		{"skipped, at startup", "0.5.0", false, false},
		{"skipped, from Help", "0.5.0", true, true},
		{"older one skipped", "0.4.5", false, true},
	}
	for _, tt := range tests {
		application, _ := newUpdateTestApplication(t)
		application.settings.SetSkippedVersion(tt.skipped)

		application.showUpdateResult("0.4.0", &update.Release{Version: "0.5.0"}, nil, tt.manual)

		if got := dialogShows(application, "is available"); got != tt.offered {
			t.Errorf("%s: offered = %v, want %v", tt.name, got, tt.offered)
		}
	}
}

func TestInstallUpdate(t *testing.T) {
	application, executable := newUpdateTestApplication(t)
	fakeReleases(t, application, nil)

	application.installUpdate(latestRelease(t, application))
	application.updateTasks.Wait()

	assertProgram(t, executable, "new program")
	assertNothingStaged(t, executable)
	if application.installed != executable || application.busy {
		t.Fatalf("installed = %q, busy = %v", application.installed, application.busy)
	}
	if !dialogShows(application, "Restart FileGot now") {
		t.Fatal("restart was not offered")
	}
}

func TestInstallUpdateWaitsForOtherWork(t *testing.T) {
	application, executable := newUpdateTestApplication(t)
	fakeReleases(t, application, nil)
	release := latestRelease(t, application)
	application.busy = true

	application.installUpdate(release)
	application.updateTasks.Wait()

	assertProgram(t, executable, "old program")
	if !dialogShows(application, "Wait for the current operation") {
		t.Fatal("user was not told to wait")
	}
}

func TestInstallUpdateDownloadFailure(t *testing.T) {
	application, executable := newUpdateTestApplication(t)
	fakeReleases(t, application, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte("tampered"))
	})

	application.installUpdate(latestRelease(t, application))
	application.updateTasks.Wait()

	assertProgram(t, executable, "old program")
	assertNothingStaged(t, executable)
	if application.installed != "" || application.busy || application.status.Text != "Update failed." {
		t.Fatalf("installed = %q, busy = %v, status = %q",
			application.installed, application.busy, application.status.Text)
	}
}

func TestInstallUpdateCancelled(t *testing.T) {
	application, executable := newUpdateTestApplication(t)
	started := make(chan struct{})
	fakeReleases(t, application, func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		close(started)
		<-request.Context().Done()
	})

	application.installUpdate(latestRelease(t, application))
	<-started
	application.updateCancel()
	application.updateTasks.Wait()

	assertProgram(t, executable, "old program")
	assertNothingStaged(t, executable)
	if application.busy || application.status.Text != "Update cancelled." {
		t.Fatalf("busy = %v, status = %q", application.busy, application.status.Text)
	}
}

func TestFinishUpdateWaitsForRenameRecovery(t *testing.T) {
	application, executable := newUpdateTestApplication(t)
	journal := filepath.Join(t.TempDir(), "rename.json")
	if err := os.WriteFile(journal, []byte(`{"version":1,"state":"pending"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	application.renamer = rename.NewManager(journal)
	staged := filepath.Join(filepath.Dir(executable), ".filegot-update-1.new")
	if err := os.WriteFile(staged, []byte("new program"), 0o755); err != nil {
		t.Fatal(err)
	}

	application.finishUpdate(&update.Release{Version: "0.5.0"}, executable, staged)

	assertProgram(t, executable, "old program")
	assertNothingStaged(t, executable)
	if application.installed != "" || !dialogShows(application, "interrupted rename") {
		t.Fatal("update should be refused until the rename is recovered")
	}
}
