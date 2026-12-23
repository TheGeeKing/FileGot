package ui

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

const profileFileName = "filegot-profile.json"

// settingsProfiles adds the profiles to a settings window.
type settingsProfiles struct {
	// tab builds the Profiles tab. unsaved reports whether the window has
	// changes that were not saved.
	tab      func(window fyne.Window, unsaved func() bool) *container.TabItem
	selected bool
	// current reports whether the window still shows the active profile.
	current func() bool
}

// UseProfiles adds named settings profiles to the settings window.
func (application *Application) UseProfiles(profiles *settings.Profiles) {
	application.profiles = profiles
	application.filesFollow(profiles.ActiveID(), application.settings.Load())
}

// filesFollow records the settings that the file list was matched and named
// with. Another window shares the preferences and can switch the profile.
func (application *Application) filesFollow(id string, options settings.Settings) {
	application.filesProfile, application.filesSettings = id, options
}

func (application *Application) activeProfile() string {
	if application.profiles == nil {
		return ""
	}
	return application.profiles.ActiveID()
}

// profileChanged reports whether another window switched the profile since the
// file list was made. It then brings the files up to date, and the caller must
// not act on them: the user has not seen the result.
func (application *Application) profileChanged() bool {
	id, options := application.activeProfile(), application.settings.Load()
	if id == application.filesProfile {
		return false
	}
	const title = "Profile Changed"
	if application.mustMatchAgain(options) {
		if problem := application.matchAgainProblem(options); problem != "" {
			dialog.ShowInformation(title, "The profile was switched in another window. "+problem, application.window)
			return true
		}
		dialog.ShowConfirm(title, "The profile was switched in another window. "+matchAgainWarning+
			"\n\nMatch the files again now?",
			func(confirmed bool) {
				if confirmed && !application.busy {
					application.filesFollow(application.activeProfile(), application.settings.Load())
					application.resetMatches()
					application.startMatch()
				}
			}, application.window)
		return true
	}
	dialog.ShowInformation(title, "The profile was switched in another window. "+
		"The names now follow it: check them, then try again.", application.window)
	application.filesFollow(id, options)
	application.refreshNamesThen("Names updated for the new profile.")
	return true
}

// profileOutdated reports whether the names of local files are those of a
// profile that another window has replaced.
func (application *Application) profileOutdated() bool {
	return application.profiles != nil && application.activeProfile() != application.filesProfile &&
		slices.ContainsFunc(application.files, func(file media.File) bool {
			return file.Path != "" && file.Candidate.ID != 0
		})
}

// mustMatchAgain reports whether the matches have the wrong titles for options.
func (application *Application) mustMatchAgain(options settings.Settings) bool {
	return titlesDiffer(application.filesSettings, options) && slices.ContainsFunc(application.files, hasMatch)
}

// matchAgainProblem explains why files cannot be matched with options, if so.
// Their current matches must then not be discarded.
func (application *Application) matchAgainProblem(options settings.Settings) string {
	if err := application.settings.Validate(options); err != nil {
		return fmt.Sprintf("Its files have to be matched again, which is not possible yet: %v. "+
			"Correct this in Settings or clear the list, then try again.", err)
	}
	return ""
}

const matchAgainWarning = "This profile uses another TV provider, or titles in another language or form. " +
	"FileGot will match the files again: choices made in Review and imported episodes will be lost."

func (application *Application) openSettings(onProfiles bool) {
	var profiles *settingsProfiles
	if application.profiles != nil {
		opened := application.profiles.ActiveID()
		profiles = &settingsProfiles{
			tab:      application.newProfilesTab,
			selected: onProfiles,
			current:  func() bool { return application.profiles.ActiveID() == opened },
		}
	}
	showSettings(application.app, application.settings, profiles, func() {
		// Saving only changes how existing matches are named, not their titles.
		if id := application.activeProfile(); id == application.filesProfile &&
			!slices.ContainsFunc(application.files, hasMatch) {
			application.filesFollow(id, application.settings.Load())
		}
		application.refreshNames()
	})
}

func (application *Application) newProfilesTab(window fyne.Window, unsaved func() bool) *container.TabItem {
	profiles := application.profiles
	var list []settings.Profile
	active := widget.NewLabel("")
	active.Truncation = fyne.TextTruncateEllipsis
	status := widget.NewLabel("")
	status.Wrapping = fyne.TextWrapWord
	choice := widget.NewSelect(nil, nil)
	selected := func() (settings.Profile, bool) {
		index := choice.SelectedIndex()
		if index < 0 || index >= len(list) {
			return settings.Profile{}, false
		}
		return list[index], true
	}
	// withSelected returns a button action for the selected profile.
	withSelected := func(action func(settings.Profile)) func() {
		return func() {
			if profile, ok := selected(); ok {
				status.SetText("")
				action(profile)
			}
		}
	}

	// refresh lists the profiles again and selects the one with id.
	var refresh func(id string)
	finish := func(err error, id, message string) {
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		refresh(id)
		status.SetText(message)
	}

	switchButton := widget.NewButton("Switch", withSelected(func(profile settings.Profile) {
		target, err := profiles.Settings(profile.ID)
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		application.switchProfile(window, profile.Name, target, unsaved, func() error {
			return profiles.Switch(profile.ID)
		})
	}))
	newButton := widget.NewButton("New…", func() {
		status.SetText("")
		askProfileName(window, "New Profile", "", func(name string) {
			// It starts as a copy of the saved settings.
			application.switchProfile(window, name, application.settings.Load(), unsaved, func() error {
				profile, err := profiles.Create(name)
				if err != nil {
					return err
				}
				return profiles.Switch(profile.ID)
			})
		})
	})
	renameButton := widget.NewButton("Rename…", withSelected(func(profile settings.Profile) {
		askProfileName(window, "Rename Profile", profile.Name, func(name string) {
			finish(profiles.Rename(profile.ID, name), profile.ID, "Profile renamed.")
		})
	}))
	deleteButton := widget.NewButton("Delete", withSelected(func(profile settings.Profile) {
		dialog.ShowConfirm("Delete Profile",
			fmt.Sprintf("Delete the settings of %q? This cannot be undone.", profile.Name),
			func(confirmed bool) {
				if confirmed {
					finish(profiles.Delete(profile.ID), profiles.ActiveID(), "Profile deleted.")
				}
			}, window)
	}))
	importButton := widget.NewButton("Import…", func() {
		status.SetText("")
		importProfile(window, profiles, func(profile settings.Profile, notes []string) {
			finish(nil, profile.ID, fmt.Sprintf("Imported as %q. Switch to it to use it.", profile.Name))
			if len(notes) > 0 {
				dialog.ShowInformation("Profile Imported", strings.Join(notes, "\n\n"), window)
			}
		})
	})
	exportButton := widget.NewButton("Export…", withSelected(func(profile settings.Profile) {
		exportProfile(window, profiles, profile, func() { status.SetText("Profile exported.") })
	}))

	updateButtons := func() {
		profile, ok := selected()
		inactive := ok && profile.ID != profiles.ActiveID()
		setEnabled(switchButton, inactive)
		setEnabled(deleteButton, inactive)
		setEnabled(renameButton, ok)
		setEnabled(exportButton, ok)
	}
	choice.OnChanged = func(string) { updateButtons() }
	refresh = func(id string) {
		var err error
		if list, err = profiles.List(); err != nil {
			status.SetText(err.Error())
			newButton.Disable()
			importButton.Disable()
		}
		names := make([]string, len(list))
		for index, profile := range list {
			names[index] = profile.Name
			if profile.ID == profiles.ActiveID() {
				active.SetText("Active profile: " + profile.Name)
			}
		}
		choice.SetOptions(names)
		choice.SetSelectedIndex(slices.IndexFunc(list, func(profile settings.Profile) bool { return profile.ID == id }))
		updateButtons()
	}
	refresh(profiles.ActiveID())

	help := widget.NewLabel("Each profile has its own copy of every setting except the TMDB token. " +
		"The token and the rename history are shared by all profiles, and exports never contain the token.")
	help.Wrapping = fyne.TextWrapWord
	return container.NewTabItem("Profiles", container.NewVBox(
		active,
		widget.NewForm(widget.NewFormItem("Profile", choice)),
		container.NewHBox(switchButton, newButton, renameButton, deleteButton, importButton, exportButton),
		help,
		status,
	))
}

func askProfileName(window fyne.Window, title, name string, accept func(string)) {
	entry := widget.NewEntry()
	entry.SetText(name)
	ask := dialog.NewForm(title, "OK", "Cancel",
		[]*widget.FormItem{widget.NewFormItem("Name", entry)},
		func(confirmed bool) {
			if confirmed {
				accept(entry.Text)
			}
		}, window)
	ask.Resize(fyne.NewSize(420, 160))
	ask.Show()
	window.Canvas().Focus(entry)
}

func importProfile(window fyne.Window, profiles *settings.Profiles, done func(settings.Profile, []string)) {
	open := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		if reader == nil {
			return
		}
		defer reader.Close()
		imported, err := settings.ReadProfile(reader)
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		add := func(keepProgram bool) {
			profile, notes, err := profiles.Import(imported, keepProgram)
			if err != nil {
				dialog.ShowError(err, window)
				return
			}
			done(profile, notes)
		}
		if imported.Program() == "" {
			add(false)
			return
		}
		ask := dialog.NewCustomConfirm("Program in Profile", "Use This Program", "Do Not Use",
			wrappedLabel(fmt.Sprintf("This profile makes FileGot run this program as MediaInfo:\n\n%s\n\n"+
				"Use it only if you know it and trust whoever made the profile. "+
				"Otherwise, FileGot locates MediaInfo itself.", imported.Program())),
			add, window)
		ask.SetConfirmImportance(widget.DangerImportance)
		ask.Resize(fyne.NewSize(560, 260))
		ask.Show()
	}, window)
	open.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
	open.Show()
}

func wrappedLabel(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Wrapping = fyne.TextWrapWord
	return label
}

func exportProfile(window fyne.Window, profiles *settings.Profiles, profile settings.Profile, done func()) {
	// Encode before asking for a file: choosing one truncates it.
	data, err := profiles.Export(profile.ID)
	if err != nil {
		dialog.ShowError(err, window)
		return
	}
	save := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(err, window)
			return
		}
		if writer == nil {
			return
		}
		_, err = writer.Write(data)
		if closeErr := writer.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			dialog.ShowError(fmt.Errorf("export profile: %w", err), window)
			return
		}
		done()
	}, window)
	save.SetFileName(profileFileName)
	save.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
	save.Show()
}

// switchProfile calls activate, which makes the profile with the target settings
// active, and shows them in a new window instead of window. It asks first if
// that loses anything.
func (application *Application) switchProfile(
	window fyne.Window, name string, target settings.Settings, unsaved func() bool, activate func() error,
) {
	blocked := func() bool {
		reason := application.switchBlocked()
		if reason == "" && application.mustMatchAgain(target) {
			reason = application.matchAgainProblem(target)
		}
		if reason != "" {
			dialog.ShowInformation("Switch Profile", reason, window)
		}
		return reason != ""
	}
	var confirm func()
	apply := func(warned bool) {
		// Checked again after the prompt: an operation may have started or files
		// may have been matched meanwhile.
		if blocked() {
			return
		}
		rematch := application.mustMatchAgain(target)
		if rematch && !warned {
			confirm()
			return
		}
		if err := activate(); err != nil {
			dialog.ShowError(err, window)
			return
		}
		window.Close()
		application.filesFollow(application.activeProfile(), application.settings.Load())
		if rematch {
			application.resetMatches()
		}
		update := func() {
			if rematch {
				application.startMatch()
			} else {
				application.refreshNamesThen(fmt.Sprintf("Switched to the profile %q.", strings.TrimSpace(name)))
			}
		}
		if application.renamer.HasPendingRecovery() {
			// Recovery moves files back, so the update waits for the answer.
			application.offerRecoveryThen(func() {
				application.openSettings(true)
				update()
			})
			return
		}
		application.openSettings(true)
		update()
	}

	confirm = func() {
		var losses []string
		rematch := application.mustMatchAgain(target)
		if rematch {
			losses = append(losses, matchAgainWarning)
		}
		if unsaved() {
			losses = append(losses, "Unsaved changes in this window will be discarded.")
		}
		if len(losses) == 0 {
			apply(false)
			return
		}
		dialog.ShowConfirm("Switch Profile",
			fmt.Sprintf("Switch to %q?\n\n%s", strings.TrimSpace(name), strings.Join(losses, "\n\n")),
			func(confirmed bool) {
				if confirmed {
					apply(rematch)
				}
			}, window)
	}
	if !blocked() {
		confirm()
	}
}

// switchBlocked explains why the profile cannot change now, if it cannot.
func (application *Application) switchBlocked() string {
	switch {
	case application.busy:
		return "Wait for the current operation to finish, then switch profiles."
	case application.window.Canvas().Overlays().Top() != nil:
		// It works on the files and settings that switching changes.
		return "Close the dialog in the main window, then switch profiles."
	}
	return ""
}

// titlesDiffer reports whether matches made with one of the settings have the
// wrong provider or titles for the other. Any other setting only changes how they are named.
func titlesDiffer(from, to settings.Settings) bool {
	return from.TVProvider != to.TVProvider || from.Language != to.Language ||
		from.PreferOriginalTitle != to.PreferOriginalTitle
}

// hasMatch reports whether file has anything that resetMatches discards.
func hasMatch(file media.File) bool {
	return file.Imported || file.Candidate.ID != 0 || len(file.Candidates) > 0
}

// resetMatches keeps the local files as if they had just been added.
func (application *Application) resetMatches() {
	files := make([]media.File, 0, len(application.files))
	for _, file := range application.files {
		if file.Path == "" {
			continue
		}
		fresh := media.File{Path: file.Path, Parsed: media.Parse(file.Path), Status: media.Unmatched}
		if fresh.Parsed.Problem != "" {
			fresh.Status, fresh.Message = media.Unsupported, fresh.Parsed.Problem
		}
		files = append(files, fresh)
	}
	application.files = files
	application.clearSelection()
	application.refresh()
}
