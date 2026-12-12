package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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
