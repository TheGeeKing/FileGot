package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/mediainfo"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

var fallbackLanguages = []string{"de-DE", "en-GB", "en-US", "es-ES", "fr-FR", "it-IT", "ja-JP", "pt-BR"}

type namingSyntaxRow struct {
	Syntax      string
	Description string
	Example     string
	Type        string
}

func namingReferenceRows(mode string, kind media.Kind) []namingSyntaxRow {
	if mode == settings.NamingSimple {
		if kind == media.Movie {
			return []namingSyntaxRow{
				{"{title}", "Movie title", "Dune: Part Two", "String"},
				{"{year}", "Release year", "2024", "Integer"},
				{"{tmdb_id}", "TMDB movie ID", "438631", "Integer"},
				{"{provider}", "Metadata provider of the match", "tmdb", "String"},
				{"{provider_id}", "Movie ID of that provider", "438631", "Integer"},
			}
		}
		return []namingSyntaxRow{
			{"{series}", "Series title", "The Last of Us", "String"},
			{"{series_year}", "Series premiere year", "2023", "Integer"},
			{"{season}", "Season number with two digits", "01", "String"},
			{"{episode}", "Episode number with two digits", "03", "String"},
			{"{episode_title}", "Episode title", "Long, Long Time", "String"},
			{"{tmdb_id}", "TMDB series ID", "100088", "Integer"},
			{"{provider}", "Metadata provider of the match", "tmdb", "String"},
			{"{provider_id}", "Series ID of that provider", "100088", "Integer"},
		}
	}

	catalog := media.AdvancedTemplateCatalog(kind)
	rows := make([]namingSyntaxRow, len(catalog))
	for index, item := range catalog {
		rows[index] = namingSyntaxRow{
			Syntax: item.Syntax, Description: item.Description,
			Example: item.Example, Type: item.ReturnType,
		}
	}
	return rows
}

// namingExample is the name that options gives to candidate. It includes the
// folders for Organize when a media center helper chooses them.
func namingExample(
	options settings.Settings,
	path string,
	candidate media.Candidate,
	technical mediainfo.Metadata,
) (string, error) {
	name, err := options.FormatNameWithMetadata(path, candidate, technical)
	if err != nil || options.NamingMode != settings.NamingAdvanced ||
		!media.AdvancedTemplateUsesMediaCenter(candidate.Kind, namingTemplate(options, candidate.Kind)) {
		return name, err
	}
	folders, err := options.LibraryFolders(candidate)
	if err != nil {
		return "", err
	}
	return filepath.Join(append(folders, name)...), nil
}

func newNamingReferenceTable(rows func() []namingSyntaxRow) *widget.Table {
	headers := [...]string{"Syntax", "Description", "Example", "Type"}
	table := widget.NewTable(
		func() (int, int) { return len(rows()), len(headers) },
		func() fyne.CanvasObject {
			label := widget.NewLabel("")
			label.Truncation = fyne.TextTruncateEllipsis
			return label
		},
		func(id widget.TableCellID, object fyne.CanvasObject) {
			label := object.(*widget.Label)
			row := rows()[id.Row]
			label.SetText([]string{row.Syntax, row.Description, row.Example, row.Type}[id.Col])
		},
	)
	table.ShowHeaderRow = true
	table.CreateHeader = func() fyne.CanvasObject {
		label := widget.NewLabel("")
		label.TextStyle = fyne.TextStyle{Bold: true}
		return label
	}
	table.UpdateHeader = func(id widget.TableCellID, object fyne.CanvasObject) {
		object.(*widget.Label).SetText(headers[id.Col])
	}
	table.SetColumnWidth(0, 220)
	table.SetColumnWidth(1, 360)
	table.SetColumnWidth(2, 260)
	table.SetColumnWidth(3, 120)
	return table
}

func ShowSettings(app fyne.App, store *settings.Store, onSaved func()) {
	showSettings(app, store, nil, onSaved)
}

// showSettings leaves the profiles out if they are nil.
func showSettings(app fyne.App, store *settings.Store, profiles *settingsProfiles, onSaved func()) {
	window := app.NewWindow("FileGot Settings")
	current := store.Load()

	tokenEntry := widget.NewEntry()
	tokenEntry.Password = true
	tokenEntry.SetText(current.TMDBToken)
	tvProvider := widget.NewSelect(providerLabels(), nil)
	tvProvider.SetSelected(current.TVProvider.Label())
	languages := append([]string(nil), fallbackLanguages...)
	if !slices.Contains(languages, current.Language) {
		languages = append(languages, current.Language)
		slices.Sort(languages)
	}
	languageSelect := widget.NewSelect(languages, nil)
	languageSelect.SetSelected(current.Language)
	preferOriginal := widget.NewCheck("Prefer original titles", nil)
	preferOriginal.SetChecked(current.PreferOriginalTitle)
	includeAdult := widget.NewCheck("Include adult search results", nil)
	includeAdult.SetChecked(current.IncludeAdult)
	connectionStatus := widget.NewLabel("")
	connectionStatus.Wrapping = fyne.TextWrapWord
	mediaInfoExecutable := widget.NewEntry()
	mediaInfoExecutable.SetPlaceHolder("Automatic: PATH, then bundled tools/MediaInfo.exe")
	mediaInfoExecutable.SetText(current.MediaInfoExecutable)
	mediaInfoStatus := widget.NewLabel("")
	mediaInfoStatus.Wrapping = fyne.TextWrapWord

	mode := current.NamingMode
	simpleMovie, simpleEpisode := current.MoviePattern, current.EpisodePattern
	advancedMovie, advancedEpisode := current.MovieTemplate, current.EpisodeTemplate
	namingMode := widget.NewRadioGroup([]string{settings.NamingSimple, settings.NamingAdvanced}, nil)
	namingMode.Horizontal = true
	namingMode.Required = true
	namingMode.SetSelected(mode)
	moviePattern := newAdvancedTemplateEntry(media.Movie, func() bool {
		return mode == settings.NamingAdvanced
	})
	episodePattern := newAdvancedTemplateEntry(media.Episode, func() bool {
		return mode == settings.NamingAdvanced
	})
	if mode == settings.NamingAdvanced {
		moviePattern.SetText(advancedMovie)
		episodePattern.SetText(advancedEpisode)
	} else {
		moviePattern.SetText(simpleMovie)
		episodePattern.SetText(simpleEpisode)
	}
	presetSelect := widget.NewSelect(
		[]string{settings.PresetClean, settings.PresetCompact, settings.PresetIDSafe, settings.PresetCustom},
		nil,
	)
	presetSelect.SetSelected(settings.PresetName(current))
	if mode == settings.NamingAdvanced {
		presetSelect.Disable()
	}
	examples := widget.NewLabel("")
	examples.Wrapping = fyne.TextWrapWord
	movieReference := newNamingReferenceTable(func() []namingSyntaxRow {
		return namingReferenceRows(mode, media.Movie)
	})
	episodeReference := newNamingReferenceTable(func() []namingSyntaxRow {
		return namingReferenceRows(mode, media.Episode)
	})
	referenceTabs := container.NewAppTabs(
		container.NewTabItem("Movie", movieReference),
		container.NewTabItem("Episode", episodeReference),
	)

	movieLibrary := widget.NewEntry()
	movieLibrary.SetPlaceHolder("Blank: do not organize movies")
	movieLibrary.SetText(current.MovieLibrary)
	tvLibrary := widget.NewEntry()
	tvLibrary.SetPlaceHolder("Blank: do not organize TV episodes")
	tvLibrary.SetText(current.TVLibrary)
	specialsFolder := widget.NewSelect(media.SpecialsFolders(), nil)
	specialsFolder.SetSelected(current.SpecialsFolder)
	browse := func(target *widget.Entry) *widget.Button {
		return widget.NewButton("Browse", func() {
			dialog.ShowFolderOpen(func(uri fyne.ListableURI, err error) {
				if err != nil {
					dialog.ShowError(err, window)
					return
				}
				if uri != nil {
					target.SetText(filepath.FromSlash(uri.Path()))
				}
			}, window)
		})
	}

	scanSubfolders := widget.NewCheck("Scan subfolders", nil)
	scanSubfolders.SetChecked(current.ScanSubfolders)
	autoMatch := widget.NewCheck("Match automatically after adding files", nil)
	autoMatch.SetChecked(current.AutoMatch)
	includeSpecials := widget.NewCheck("Include specials when importing all seasons", nil)
	includeSpecials.SetChecked(current.IncludeSpecials)
	confirmRename := widget.NewCheck("Confirm before renaming", nil)
	confirmRename.SetChecked(current.ConfirmRename)
	ignoreHidden := widget.NewCheck("Ignore hidden files and folders", nil)
	ignoreHidden.SetChecked(current.IgnoreHidden)
	sortMatchedByStatus := widget.NewCheck("Sort matched files by status", nil)
	sortMatchedByStatus.SetChecked(current.SortMatchedByStatus)
	checkForUpdates := widget.NewCheck("Check for updates at startup", nil)
	checkForUpdates.SetChecked(current.CheckForUpdates)
	writeEmbeddedMetadata := widget.NewCheck("Write embedded metadata to media files", nil)
	writeEmbeddedMetadata.SetChecked(current.WriteEmbeddedMetadata)
	setFileDates := widget.NewCheck("Set file dates from release or air date after renaming or organizing", nil)
	setFileDates.SetChecked(current.SetFileDates)
	setCreationDate := widget.NewCheck("Also set the creation date", nil)
	setCreationDate.SetChecked(current.SetCreationDate)
	setCreationDateEnabled := func() {
		if setFileDates.Checked && runtime.GOOS == "windows" {
			setCreationDate.Enable()
		} else {
			setCreationDate.Disable()
		}
	}
	setCreationDateEnabled()
	fields := current.EmbeddedMetadataFields
	fieldTitle := widget.NewCheck("Title", nil)
	fieldTitle.SetChecked(fields.Title)
	fieldOriginalTitle := widget.NewCheck("Original title", nil)
	fieldOriginalTitle.SetChecked(fields.OriginalTitle)
	fieldComment := widget.NewCheck("Comment (overview)", nil)
	fieldComment.SetChecked(fields.Comment)
	fieldDateReleased := widget.NewCheck("Date released", nil)
	fieldDateReleased.SetChecked(fields.DateReleased)
	fieldGenre := widget.NewCheck("Genre", nil)
	fieldGenre.SetChecked(fields.Genre)
	fieldLawRating := widget.NewCheck("Content rating", nil)
	fieldLawRating.SetChecked(fields.LawRating)
	fieldDirectors := widget.NewCheck("Directors", nil)
	fieldDirectors.SetChecked(fields.Directors)
	fieldWriters := widget.NewCheck("Writers", nil)
	fieldWriters.SetChecked(fields.Writers)
	fieldActors := widget.NewCheck("Actors", nil)
	fieldActors.SetChecked(fields.Actors)
	fieldTMDBID := widget.NewCheck("TMDB ID", nil)
	fieldTMDBID.SetChecked(fields.TMDBID)
	fieldSeriesInfo := widget.NewCheck("Series / season / episode numbers", nil)
	fieldSeriesInfo.SetChecked(fields.SeriesInfo)
	fieldChecks := []*widget.Check{
		fieldTitle, fieldOriginalTitle, fieldComment, fieldDateReleased, fieldGenre,
		fieldLawRating, fieldDirectors, fieldWriters, fieldActors, fieldTMDBID, fieldSeriesInfo,
	}
	setEmbeddedFieldEnabled := func(enabled bool) {
		for _, check := range fieldChecks {
			if enabled {
				check.Enable()
			} else {
				check.Disable()
			}
		}
	}
	setEmbeddedFieldEnabled(current.WriteEmbeddedMetadata)
	embeddedFieldsBox := container.NewVBox(
		widget.NewLabel("Fields to write:"),
		fieldTitle, fieldOriginalTitle, fieldComment, fieldDateReleased, fieldGenre,
		fieldLawRating, fieldDirectors, fieldWriters, fieldActors, fieldTMDBID, fieldSeriesInfo,
	)

	validation := widget.NewLabel("")
	validation.Wrapping = fyne.TextWrapWord
	saveButton := widget.NewButton("Save", nil)
	var applyingPreset bool
	var applyingMode bool

	value := func() settings.Settings {
		return settings.Settings{
			TMDBToken: tokenEntry.Text, Language: languageSelect.Selected,
			TVProvider:          providerLabeled(tvProvider.Selected),
			PreferOriginalTitle: preferOriginal.Checked, IncludeAdult: includeAdult.Checked,
			MediaInfoExecutable: mediaInfoExecutable.Text,
			NamingMode:          mode, MoviePattern: simpleMovie, EpisodePattern: simpleEpisode,
			MovieTemplate: advancedMovie, EpisodeTemplate: advancedEpisode,
			MovieLibrary: movieLibrary.Text, TVLibrary: tvLibrary.Text,
			SpecialsFolder: specialsFolder.Selected,
			ScanSubfolders: scanSubfolders.Checked, AutoMatch: autoMatch.Checked,
			IncludeSpecials: includeSpecials.Checked,
			ConfirmRename:   confirmRename.Checked, IgnoreHidden: ignoreHidden.Checked,
			SortMatchedByStatus:   sortMatchedByStatus.Checked,
			CheckForUpdates:       checkForUpdates.Checked,
			WriteEmbeddedMetadata: writeEmbeddedMetadata.Checked,
			SetFileDates:          setFileDates.Checked,
			SetCreationDate:       setCreationDate.Checked,
			EmbeddedMetadataFields: metadata.WriteFields{
				Title: fieldTitle.Checked, OriginalTitle: fieldOriginalTitle.Checked,
				Comment: fieldComment.Checked, DateReleased: fieldDateReleased.Checked,
				Genre: fieldGenre.Checked, LawRating: fieldLawRating.Checked,
				Directors: fieldDirectors.Checked, Writers: fieldWriters.Checked,
				Actors: fieldActors.Checked, TMDBID: fieldTMDBID.Checked,
				SeriesInfo: fieldSeriesInfo.Checked,
			},
		}
	}

	refreshValidation := func() {
		candidate := value()
		if err := store.Validate(candidate); err != nil {
			validation.SetText(err.Error())
			saveButton.Disable()
		} else {
			validation.SetText("Settings are valid.")
			saveButton.Enable()
		}

		technicalExample := media.ExampleTechnicalMetadata()
		movieExample, movieErr := namingExample(candidate, "movie.mkv", media.Candidate{
			ID: 438631, Kind: media.Movie, Title: "Dune: Part Two",
			OriginalTitle: "Dune: Part Two", Year: 2024,
		}, technicalExample)
		episodeExample, episodeErr := namingExample(candidate, "episode.mkv", media.Candidate{
			Provider: candidate.TVProvider, ID: 100088, Kind: media.Episode, Title: "The Last of Us",
			OriginalTitle: "The Last of Us", SeriesYear: 2023,
			Season: 1, Episode: 3, EpisodeTitle: "Long, Long Time",
		}, technicalExample)
		movieLine := "Movie: " + movieExample
		if movieErr != nil {
			movieLine = "Movie error: " + movieErr.Error()
		}
		episodeLine := "Episode: " + episodeExample
		if episodeErr != nil {
			episodeLine = "Episode error: " + episodeErr.Error()
		}
		examples.SetText(movieLine + "\n" + episodeLine)
	}

	patternChanged := func(_ string) {
		if applyingMode {
			return
		}
		if mode == settings.NamingAdvanced {
			advancedMovie, advancedEpisode = moviePattern.Text, episodePattern.Text
		} else {
			simpleMovie, simpleEpisode = moviePattern.Text, episodePattern.Text
		}
		if mode == settings.NamingSimple && !applyingPreset {
			presetSelect.SetSelected(settings.PresetCustom)
		}
		refreshValidation()
	}
	moviePattern.setOnChanged(patternChanged)
	episodePattern.setOnChanged(patternChanged)
	presetSelect.OnChanged = func(name string) {
		if mode != settings.NamingSimple || name == "" || name == settings.PresetCustom {
			return
		}
		applyingPreset = true
		movie, episode := settings.Preset(name)
		moviePattern.SetText(movie)
		episodePattern.SetText(episode)
		applyingPreset = false
		refreshValidation()
	}
	refreshNamingReferences := func() {
		movieReference.Refresh()
		episodeReference.Refresh()
	}
	namingMode.OnChanged = func(selected string) {
		if selected == "" || selected == mode {
			return
		}
		mode = selected
		applyingMode = true
		if mode == settings.NamingAdvanced {
			moviePattern.SetText(advancedMovie)
			episodePattern.SetText(advancedEpisode)
			presetSelect.Disable()
		} else {
			moviePattern.SetText(simpleMovie)
			episodePattern.SetText(simpleEpisode)
			presetSelect.Enable()
			presetSelect.SetSelected(settings.PresetName(settings.Settings{
				MoviePattern: simpleMovie, EpisodePattern: simpleEpisode,
			}))
		}
		applyingMode = false
		refreshNamingReferences()
		refreshValidation()
	}
	tokenEntry.OnChanged = func(string) { refreshValidation() }
	tvProvider.OnChanged = func(string) { refreshValidation() }
	languageSelect.OnChanged = func(string) { refreshValidation() }
	preferOriginal.OnChanged = func(bool) { refreshValidation() }
	includeAdult.OnChanged = func(bool) { refreshValidation() }
	mediaInfoExecutable.OnChanged = func(string) { refreshValidation() }
	movieLibrary.OnChanged = func(string) { refreshValidation() }
	tvLibrary.OnChanged = func(string) { refreshValidation() }
	specialsFolder.OnChanged = func(string) { refreshValidation() }
	scanSubfolders.OnChanged = func(bool) { refreshValidation() }
	autoMatch.OnChanged = func(bool) { refreshValidation() }
	includeSpecials.OnChanged = func(bool) { refreshValidation() }
	confirmRename.OnChanged = func(bool) { refreshValidation() }
	ignoreHidden.OnChanged = func(bool) { refreshValidation() }
	sortMatchedByStatus.OnChanged = func(bool) { refreshValidation() }
	checkForUpdates.OnChanged = func(bool) { refreshValidation() }
	writeEmbeddedMetadata.OnChanged = func(enabled bool) {
		setEmbeddedFieldEnabled(enabled)
		refreshValidation()
	}
	setFileDates.OnChanged = func(bool) {
		setCreationDateEnabled()
		refreshValidation()
	}
	setCreationDate.OnChanged = func(bool) { refreshValidation() }
	for _, check := range fieldChecks {
		check.OnChanged = func(bool) { refreshValidation() }
	}

	testButton := widget.NewButton("Test Connection", nil)
	testButton.OnTapped = func() {
		testButton.Disable()
		connectionStatus.SetText("Connecting to TMDB…")
		token := tokenEntry.Text
		go func() {
			translations, err := tmdb.New(token).Translations(context.Background())
			fyne.Do(func() {
				testButton.Enable()
				if err != nil {
					connectionStatus.SetText(err.Error())
					return
				}
				selectedLanguage := languageSelect.Selected
				slices.Sort(translations)
				languageSelect.SetOptions(translations)
				if slices.Contains(translations, selectedLanguage) {
					languageSelect.SetSelected(selectedLanguage)
				} else {
					languageSelect.SetSelected("en-US")
				}
				connectionStatus.SetText(fmt.Sprintf("Connected. TMDB returned %d supported locales.", len(translations)))
			})
		}()
	}

	testMediaInfoButton := widget.NewButton("Test MediaInfo", nil)
	testMediaInfoButton.OnTapped = func() {
		testMediaInfoButton.Disable()
		mediaInfoStatus.SetText("Starting MediaInfo…")
		executable := mediaInfoExecutable.Text
		go func() {
			err := mediainfo.TestExecutable(context.Background(), executable)
			fyne.Do(func() {
				testMediaInfoButton.Enable()
				if err != nil {
					mediaInfoStatus.SetText(err.Error())
					return
				}
				mediaInfoStatus.SetText("MediaInfo is available.")
			})
		}()
	}

	providerHelp := widget.NewLabel("Movies always use TMDB, which needs a token. TVmaze needs none for series, " +
		"but has no translations and no numbered specials. FileGot never switches provider by itself.")
	providerHelp.Wrapping = fyne.TextWrapWord
	providerTab := container.NewTabItem("Providers", container.NewVBox(
		widget.NewForm(widget.NewFormItem("TV provider", tvProvider)),
		providerHelp,
		widget.NewLabelWithStyle("TMDB", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Read Access Token", tokenEntry),
			widget.NewFormItem("Language", languageSelect),
		),
		preferOriginal,
		includeAdult,
		container.NewHBox(testButton),
		connectionStatus,
	))
	mediaInfoTab := container.NewTabItem("MediaInfo", container.NewVBox(
		widget.NewForm(widget.NewFormItem("Executable", mediaInfoExecutable)),
		container.NewHBox(testMediaInfoButton),
		mediaInfoStatus,
	))
	applyNamingPreset := func(preset settings.NamingPreset) {
		imported := preset.Apply(value())
		mode = imported.NamingMode
		simpleMovie, simpleEpisode = imported.MoviePattern, imported.EpisodePattern
		advancedMovie, advancedEpisode = imported.MovieTemplate, imported.EpisodeTemplate
		applyingMode = true
		if mode == settings.NamingAdvanced {
			moviePattern.SetText(advancedMovie)
			episodePattern.SetText(advancedEpisode)
			presetSelect.Disable()
		} else {
			moviePattern.SetText(simpleMovie)
			episodePattern.SetText(simpleEpisode)
			presetSelect.Enable()
		}
		applyingMode = false
		namingMode.SetSelected(mode)
		presetSelect.SetSelected(settings.PresetName(imported))
		preferOriginal.SetChecked(imported.PreferOriginalTitle)
		refreshNamingReferences()
		refreshValidation()
	}

	namingControls := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Mode", namingMode),
			widget.NewFormItem("Preset", presetSelect),
			widget.NewFormItem("Movie name", moviePattern),
			widget.NewFormItem("Episode name", episodePattern),
		),
		examples,
		newNamingPresetButtons(window, value, applyNamingPreset),
	)
	namingTab := container.NewTabItem(
		"Naming",
		container.NewBorder(namingControls, nil, nil, nil, referenceTabs),
	)
	libraryHelp := widget.NewLabel("Organize moves matched files into these folders, which must exist " +
		"on the same drive as the files:\n" +
		"Movies: Movie Title (Year)\\file\n" +
		"TV: Series Title (Year)\\Season 01\\file\n" +
		"Advanced templates can choose other folders with {plex}, {kodi}, {emby} or {jellyfin}.")
	libraryHelp.Wrapping = fyne.TextWrapWord
	libraryTab := container.NewTabItem("Library", container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Movie library", container.NewBorder(nil, nil, nil, browse(movieLibrary), movieLibrary)),
			widget.NewFormItem("TV library", container.NewBorder(nil, nil, nil, browse(tvLibrary), tvLibrary)),
			widget.NewFormItem("Specials folder", specialsFolder),
		),
		libraryHelp,
	))
	behaviorTab := container.NewTabItem("Behavior", container.NewVScroll(container.NewVBox(
		scanSubfolders,
		autoMatch,
		includeSpecials,
		confirmRename,
		ignoreHidden,
		sortMatchedByStatus,
		checkForUpdates,
		setFileDates,
		container.NewPadded(setCreationDate),
		writeEmbeddedMetadata,
		container.NewPadded(embeddedFieldsBox),
	)))

	saveButton.OnTapped = func() {
		if profiles != nil && !profiles.current() {
			validation.SetText("These are the settings of another profile. Close this window and open Settings again.")
			return
		}
		if err := store.Save(value()); err != nil {
			validation.SetText(err.Error())
			return
		}
		window.Close()
		if onSaved != nil {
			onSaved()
		}
	}
	cancelButton := widget.NewButton("Cancel", window.Close)
	restoreButton := widget.NewButton("Restore Defaults", func() {
		defaults := settings.Defaults()
		mode = defaults.NamingMode
		simpleMovie, simpleEpisode = defaults.MoviePattern, defaults.EpisodePattern
		advancedMovie, advancedEpisode = defaults.MovieTemplate, defaults.EpisodeTemplate
		tokenEntry.SetText(defaults.TMDBToken)
		tvProvider.SetSelected(defaults.TVProvider.Label())
		languageSelect.SetSelected(defaults.Language)
		preferOriginal.SetChecked(defaults.PreferOriginalTitle)
		includeAdult.SetChecked(defaults.IncludeAdult)
		mediaInfoExecutable.SetText(defaults.MediaInfoExecutable)
		applyingMode = true
		moviePattern.SetText(simpleMovie)
		episodePattern.SetText(simpleEpisode)
		applyingMode = false
		namingMode.SetSelected(mode)
		presetSelect.Enable()
		movieLibrary.SetText(defaults.MovieLibrary)
		tvLibrary.SetText(defaults.TVLibrary)
		specialsFolder.SetSelected(defaults.SpecialsFolder)
		scanSubfolders.SetChecked(defaults.ScanSubfolders)
		autoMatch.SetChecked(defaults.AutoMatch)
		includeSpecials.SetChecked(defaults.IncludeSpecials)
		confirmRename.SetChecked(defaults.ConfirmRename)
		ignoreHidden.SetChecked(defaults.IgnoreHidden)
		sortMatchedByStatus.SetChecked(defaults.SortMatchedByStatus)
		checkForUpdates.SetChecked(defaults.CheckForUpdates)
		writeEmbeddedMetadata.SetChecked(defaults.WriteEmbeddedMetadata)
		setFileDates.SetChecked(defaults.SetFileDates)
		setCreationDate.SetChecked(defaults.SetCreationDate)
		setCreationDateEnabled()
		defaultsFields := defaults.EmbeddedMetadataFields
		fieldTitle.SetChecked(defaultsFields.Title)
		fieldOriginalTitle.SetChecked(defaultsFields.OriginalTitle)
		fieldComment.SetChecked(defaultsFields.Comment)
		fieldDateReleased.SetChecked(defaultsFields.DateReleased)
		fieldGenre.SetChecked(defaultsFields.Genre)
		fieldLawRating.SetChecked(defaultsFields.LawRating)
		fieldDirectors.SetChecked(defaultsFields.Directors)
		fieldWriters.SetChecked(defaultsFields.Writers)
		fieldActors.SetChecked(defaultsFields.Actors)
		fieldTMDBID.SetChecked(defaultsFields.TMDBID)
		fieldSeriesInfo.SetChecked(defaultsFields.SeriesInfo)
		setEmbeddedFieldEnabled(defaults.WriteEmbeddedMetadata)
		presetSelect.SetSelected(settings.PresetClean)
		refreshNamingReferences()
		refreshValidation()
	})

	tabs := container.NewAppTabs(providerTab, mediaInfoTab, namingTab, libraryTab, behaviorTab)
	if profiles != nil {
		tab := profiles.tab(window, func() bool { return value() != current })
		tabs.Append(tab)
		if profiles.selected {
			tabs.Select(tab)
		}
	}
	footer := container.NewBorder(nil, nil, restoreButton, container.NewHBox(cancelButton, saveButton), validation)
	window.SetContent(container.NewBorder(nil, footer, nil, nil, tabs))
	window.Resize(fyne.NewSize(1040, 700))
	window.CenterOnScreen()
	refreshValidation()
	window.Show()
}
