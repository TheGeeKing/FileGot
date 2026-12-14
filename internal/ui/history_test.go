package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
)

func overlayButton(t *testing.T, application *Application, text string) *widget.Button {
	t.Helper()
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		if button, ok := object.(*widget.Button); ok && button.Text == text {
			return button
		}
	}
	t.Fatalf("no %q button", text)
	return nil
}

func TestHistoryRevertsSelectedFileAfterConfirmation(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	directory := t.TempDir()
	var operations []rename.Operation
	for _, name := range []string{"a.mkv", "b.mkv"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		operations = append(operations, rename.Operation{From: path, To: filepath.Join(directory, "new "+name)})
	}
	if err := application.renamer.Apply(operations); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{{Path: operations[0].To}, {Path: operations[1].To}}

	menu, err := application.historyMenu()
	if err != nil {
		t.Fatal(err)
	}
	if len(menu.Items) != 1 || !strings.HasSuffix(menu.Items[0].Label, "2 file(s)") {
		t.Fatalf("menu = %#v", menu.Items)
	}
	menu.Items[0].Action()

	revertSelected := overlayButton(t, application, "Revert Selected")
	if !revertSelected.Disabled() {
		t.Fatal("nothing is selected yet")
	}
	var checks []*widget.Check
	for _, object := range test.LaidOutObjects(application.window.Canvas().Overlays().Top()) {
		if check, ok := object.(*widget.Check); ok && check.Visible() {
			checks = append(checks, check)
		}
	}
	if len(checks) < 2 {
		t.Fatalf("found %d check boxes", len(checks))
	}
	checks[0].SetChecked(true)
	test.Tap(revertSelected)
	if _, err := os.Stat(operations[0].From); err == nil {
		t.Fatal("file was reverted before confirmation")
	}
	confirmDialog(t, application)
	application.tasks.Wait()

	if _, err := os.Stat(operations[0].From); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(operations[1].To); err != nil {
		t.Fatal("the unselected file was moved")
	}
	if len(application.files) != 1 || application.files[0].Path != operations[1].To {
		t.Fatalf("files = %#v", application.files)
	}
	menu, err = application.historyMenu()
	if err != nil || !strings.HasSuffix(menu.Items[0].Label, "1 reverted") {
		t.Fatalf("menu = %#v, %v", menu.Items, err)
	}
}

func TestHistoryRevertsAllEligibleFiles(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	directory := t.TempDir()
	var operations []rename.Operation
	for _, name := range []string{"a.mkv", "b.mkv", "c.mkv"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		operations = append(operations, rename.Operation{From: path, To: filepath.Join(directory, "new "+name)})
	}
	if err := application.renamer.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(operations[1].To); err != nil {
		t.Fatal(err)
	}
	batches, err := application.renamer.History()
	if err != nil {
		t.Fatal(err)
	}

	application.showBatch(batches[0].ID)
	test.Tap(overlayButton(t, application, "Revert All"))
	if !dialogShows(application, "1 file(s) cannot be reverted") {
		t.Fatal("the confirmation does not mention the skipped file")
	}
	confirmDialog(t, application)
	application.tasks.Wait()

	for _, index := range []int{0, 2} {
		if _, err := os.Stat(operations[index].From); err != nil {
			t.Fatal(err)
		}
	}
	if application.status.Text != "Reverted 2 file(s)." {
		t.Fatalf("status = %q", application.status.Text)
	}
}
