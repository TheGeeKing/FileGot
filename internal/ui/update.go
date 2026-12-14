package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/update"
)

const (
	updateCheckInterval = 24 * time.Hour
	updateCheckTimeout  = 15 * time.Second
)

func updateCheckDue(enabled bool, version string, last, now time.Time) bool {
	// A last check in the future means the clock moved back; check again.
	return enabled && !update.IsDevelopment(version) &&
		(last.After(now) || now.Sub(last) >= updateCheckInterval)
}

// checkForUpdatesOnStartup stays silent unless there is something to offer.
func (application *Application) checkForUpdatesOnStartup() {
	version := application.app.Metadata().Version
	enabled := application.settings.Load().CheckForUpdates
	if !updateCheckDue(enabled, version, application.settings.LastUpdateCheck(), time.Now()) {
		return
	}
	application.findUpdate(version, false)
}

func (application *Application) checkForUpdates() {
	version := application.app.Metadata().Version
	switch {
	case application.installed != "":
		application.offerRestart()
	case update.IsDevelopment(version):
		dialog.ShowInformation("Check for Updates",
			"This is a development build. Updates are only offered to released versions.", application.window)
	default:
		application.findUpdate(version, true)
	}
}

// findUpdate checks for a release. Asking again while a check runs does not
// start another one, which would offer the same release twice.
func (application *Application) findUpdate(version string, manual bool) {
	if application.checkingUpdates {
		application.manualCheck = application.manualCheck || manual
		return
	}
	application.checkingUpdates, application.manualCheck = true, manual
	application.tasks.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		release, err := application.updates.Latest(ctx, version)
		fyne.Do(func() {
			application.checkingUpdates = false
			application.showUpdateResult(version, release, err, application.manualCheck)
		})
	})
}

// showUpdateResult records a completed check and reports it. A check that could
// not offer a release it found is not recorded, so the next start tries again.
func (application *Application) showUpdateResult(version string, release *update.Release, err error, manual bool) {
	if err != nil {
		switch {
		case !manual:
		case errors.Is(err, update.ErrNoDownload):
			dialog.ShowInformation("Check for Updates",
				fmt.Sprintf("%v.\n\nTry again later.", err), application.window)
		default:
			dialog.ShowError(fmt.Errorf("check for updates: %w", err), application.window)
		}
		return
	}
	application.settings.SetLastUpdateCheck(time.Now())
	switch {
	case release == nil:
		if manual {
			dialog.ShowInformation("Check for Updates",
				fmt.Sprintf("FileGot %s is up to date.", version), application.window)
		}
	case manual || release.Version != application.settings.SkippedVersion():
		application.offerUpdate(version, release)
	}
}

func (application *Application) offerUpdate(current string, release *update.Release) {
	var offer *dialog.CustomDialog
	notes := widget.NewRichTextFromMarkdown(release.Notes)
	notes.Wrapping = fyne.TextWrapWord

	skip := widget.NewButton("Skip This Version", func() {
		application.settings.SetSkippedVersion(release.Version)
		offer.Hide()
	})
	later := widget.NewButton("Later", func() { offer.Hide() })
	page := widget.NewButton("Open Release Page", func() {
		offer.Hide()
		application.openReleasePage(release)
	})
	buttons := []fyne.CanvasObject{skip, later, page}
	if application.updates.CanInstall(release) {
		install := widget.NewButton("Install", func() {
			offer.Hide()
			application.installUpdate(release)
		})
		install.Importance = widget.HighImportance
		buttons = append(buttons, install)
	} else {
		page.Importance = widget.HighImportance
	}

	heading := widget.NewLabel(fmt.Sprintf("FileGot %s is available. You have %s.", release.Version, current))
	offer = dialog.NewCustomWithoutButtons(
		"Update available",
		container.NewBorder(heading, nil, nil, nil, container.NewVScroll(notes)),
		application.window,
	)
	offer.SetButtons(buttons)
	offer.Resize(fyne.NewSize(620, 420))
	offer.Show()
}

func (application *Application) openReleasePage(release *update.Release) {
	page, err := url.Parse(release.PageURL)
	if err == nil && page.Scheme != "https" {
		err = fmt.Errorf("unexpected release page %q", release.PageURL)
	}
	if err == nil {
		err = application.app.OpenURL(page)
	}
	if err != nil {
		dialog.ShowError(err, application.window)
	}
}

func (application *Application) installUpdate(release *update.Release) {
	if application.busy {
		dialog.ShowInformation("Update FileGot",
			"Wait for the current operation to finish, then check for updates again.", application.window)
		return
	}
	if application.renamer.HasPendingRecovery() {
		application.offerRecovery()
		return
	}
	executable, err := application.executable()
	if err != nil {
		dialog.ShowError(err, application.window)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	bar := widget.NewProgressBar()
	progress := dialog.NewCustom("Downloading update", "Cancel", container.NewVBox(
		widget.NewLabel(fmt.Sprintf("Downloading FileGot %s…", release.Version)), bar,
	), application.window)
	progress.SetOnClosed(cancel)
	application.updateCancel = cancel
	progress.Resize(fyne.NewSize(420, 160))
	application.busy = true
	application.updateButtons()
	progress.Show()

	application.tasks.Go(func() {
		shown := 0.0
		staged, err := application.updates.Download(ctx, release, filepath.Dir(executable),
			func(done, total int64) {
				if total <= 0 {
					return
				}
				value := float64(done) / float64(total)
				if value-shown < 0.01 && done < total {
					return
				}
				shown = value
				fyne.Do(func() { bar.SetValue(value) })
			})
		fyne.Do(func() {
			cancelled := errors.Is(ctx.Err(), context.Canceled)
			progress.Hide()
			application.busy = false
			defer application.runQueued()
			application.updateButtons()
			switch {
			case cancelled:
				if staged != "" {
					_ = os.Remove(staged)
				}
				application.setStatus("Update cancelled.")
			case err != nil:
				application.offerManualUpdate(release, err)
			default:
				application.finishUpdate(release, executable, staged)
			}
		})
	})
}

func (application *Application) finishUpdate(release *update.Release, executable, staged string) {
	var err error
	if application.renamer.HasPendingRecovery() {
		err = rename.ErrPendingRecovery
	} else {
		err = update.Install(executable, staged)
	}
	if err != nil {
		_ = os.Remove(staged)
		application.offerManualUpdate(release, err)
		return
	}
	application.installed = executable
	application.setStatus(fmt.Sprintf("FileGot %s is installed. Restart to use it.", release.Version))
	application.offerRestart()
}

// offerManualUpdate covers what cannot be installed in place, such as a program
// folder that is not writable.
func (application *Application) offerManualUpdate(release *update.Release, cause error) {
	application.setStatus("Update failed.")
	dialog.ShowConfirm("Update failed",
		fmt.Sprintf("%v\n\nOpen the release page to update by hand?", cause),
		func(open bool) {
			if open {
				application.openReleasePage(release)
			}
		}, application.window)
}

func (application *Application) offerRestart() {
	message := "Restart FileGot now to use the new version?"
	if len(application.files) > 0 {
		message += "\n\nThe current file list will be cleared."
	}
	dialog.ShowConfirm("Update installed", message, func(restart bool) {
		if !restart {
			return
		}
		if application.busy {
			application.setStatus("Restart FileGot once the current operation finishes.")
			return
		}
		if err := exec.Command(application.installed).Start(); err != nil {
			dialog.ShowError(fmt.Errorf("restart FileGot: %w", err), application.window)
			return
		}
		application.app.Quit()
	}, application.window)
}

// currentExecutable resolves links so that an update replaces the program
// itself.
func currentExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate FileGot executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return executable, nil
}
