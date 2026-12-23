package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/color"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	xwidget "fyne.io/x/fyne/widget"

	"github.com/TheGeeKing/FileGot/internal/matcher"
	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/mediainfo"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
	"github.com/TheGeeKing/FileGot/internal/update"
)

var leadingEpisodeNumberPattern = regexp.MustCompile(`^0*([1-9]\d{0,2})(?:[\s._-]+)`)
var bareShowEpisodeNumberPattern = regexp.MustCompile(`^0*([1-9]\d{0,2})$`)
var leadingShowEpisodeNumberPattern = regexp.MustCompile(`^(\d{3,4})(?:$|[\s._-]+)`)

type Application struct {
	app            fyne.App
	window         fyne.Window
	settings       *settings.Store
	profiles       *settings.Profiles
	filesProfile   string
	filesSettings  settings.Settings
	renamer        *rename.Manager
	metadataWriter *metadata.Writer
	updates        *update.Client
	// installed is the program to restart once an update has replaced it.
	installed    string
	updateCancel context.CancelFunc
	// checkingUpdates is set while a check runs, and manualCheck when the user
	// is waiting for its result.
	checkingUpdates bool
	manualCheck     bool
	// executable locates the program an update replaces.
	executable func() (string, error)
	// discover finds the video files in added paths.
	discover func([]string, media.DiscoverOptions) ([]media.File, error)
	// tasks tracks the matches, name refreshes, renames, update checks and
	// downloads still running.
	tasks sync.WaitGroup

	clientMu    sync.Mutex
	clientToken string
	client      *tmdb.Client
	tvmaze      *tvmaze.Client

	files           []media.File
	folders         *media.Folders
	table           *fileTable
	empty           fyne.CanvasObject
	status          *widget.Label
	details         *widget.Label
	selected        int
	selectedRows    map[int]bool
	selectionAnchor int
	sortColumn      int
	sortAscending   bool
	cancel          context.CancelFunc
	busy            bool
	// queued holds what was asked for during an operation and would change the
	// file list under it.
	queued []func()

	importShowButton   *widget.Button
	removeButton       *widget.Button
	clearButton        *widget.Button
	matchButton        *widget.Button
	reviewButton       *widget.Button
	alignButton        *widget.Button
	mediaDetailsButton *widget.Button
	renameButton       *widget.Button
	organizeButton     *widget.Button
	metadataButton     *widget.Button
	historyButton      *widget.Button
}

func New(app fyne.App, store *settings.Store, renamer *rename.Manager) *Application {
	application := &Application{
		app: app, window: app.NewWindow("FileGot"), settings: store, renamer: renamer,
		folders:        media.NewFolders(),
		metadataWriter: metadata.NewWriter(), tvmaze: tvmaze.New(), updates: update.NewClient(),
		executable: currentExecutable, discover: media.Discover,
		selected: -1, selectedRows: make(map[int]bool), selectionAnchor: -1, sortColumn: -1,
	}
	application.build()
	return application
}

func (application *Application) Run() {
	application.window.Resize(fyne.NewSize(1100, 650))
	application.window.CenterOnScreen()
	application.window.Show()

	if application.renamer.HasPendingRecovery() {
		application.offerRecovery()
	} else {
		application.checkForUpdatesOnStartup()
	}
	application.app.Run()
}

func (application *Application) offerRecovery() {
	application.offerRecoveryThen(func() {})
}

// offerRecoveryThen calls next once the user has answered.
func (application *Application) offerRecoveryThen(next func()) {
	dialog.ShowConfirm(
		"Interrupted rename",
		"FileGot found an interrupted rename operation. Put the files back as they were before it started?",
		func(recover bool) {
			defer next()
			if !recover {
				return
			}
			if err := application.renamer.Recover(); err != nil {
				dialog.ShowError(err, application.window)
				return
			}
			application.setStatus("Interrupted rename recovered.")
			application.refresh()
		},
		application.window,
	)
}

func (application *Application) tmdbClient(token string) *tmdb.Client {
	application.clientMu.Lock()
	defer application.clientMu.Unlock()
	if application.client == nil || application.clientToken != token {
		application.clientToken = token
		application.client = tmdb.New(token)
	}
	return application.client
}

func (application *Application) build() {
	application.table = newFileTable(
		func() (int, int) { return len(application.files) + 1, 3 },
		func() fyne.CanvasObject {
			background := canvas.NewRectangle(color.Transparent)
			label := newTipLabel()
			label.SizeName = theme.SizeNameCaptionText
			label.Truncation = fyne.TextTruncateEllipsis
			return container.NewStack(background, label)
		},
		func(id widget.TableCellID, object fyne.CanvasObject) {
			cell := object.(*fyne.Container)
			background := cell.Objects[0].(*canvas.Rectangle)
			label := cell.Objects[1].(*tipLabel)
			label.TextStyle = fyne.TextStyle{Bold: id.Row == 0}
			if id.Row == 0 {
				background.FillColor = theme.ColorForWidget(theme.ColorNameHeaderBackground, application.table)
				background.Refresh()
				header := []string{"Original File", "Status", "Proposed Name"}[id.Col]
				if id.Col == application.sortColumn {
					if application.sortAscending {
						header += " ▲"
					} else {
						header += " ▼"
					}
				}
				label.SetText(header)
				label.SetTip("")
				return
			}
			application.table.drewRow = true
			file := application.files[id.Row-1]
			if application.selectedRows[id.Row-1] {
				background.FillColor = theme.ColorForWidget(theme.ColorNameSelection, application.table)
			} else {
				background.FillColor = statusRowColor(
					rowStatus(file),
					theme.ColorForWidget(theme.ColorNameBackground, application.table),
				)
			}
			background.Refresh()
			label.SetText(application.fileColumnText(file, id.Col))
			if id.Col == 1 {
				label.SetTip(application.statusTip(file))
			} else {
				label.SetTip("")
			}
		},
	)
	application.table.StickyRowCount = 1
	application.table.OnSelected = func(id widget.TableCellID) {
		if id.Row == 0 {
			if !application.busy {
				application.sortFiles(id.Col)
			}
			application.table.Unselect(id)
			return
		}
		if application.table.contextClick && application.selectedRows[id.Row-1] {
			application.selected = id.Row - 1
		} else {
			application.selectRow(id.Row-1, application.table.modifiers)
		}
		application.table.Refresh()
		application.updateDetails()
		application.updateButtons()
	}
	application.table.menu = application.contextActions
	application.table.onDrop = application.dropExpectedAlignment

	application.importShowButton = widget.NewButtonWithIcon("Import Show", theme.ContentAddIcon(), application.importShow)
	application.removeButton = widget.NewButtonWithIcon("Remove", theme.ContentRemoveIcon(), application.removeSelected)
	application.clearButton = widget.NewButtonWithIcon("Clear", theme.ContentClearIcon(), application.clear)
	application.matchButton = widget.NewButtonWithIcon("Match", theme.SearchIcon(), application.matchOrCancel)
	application.reviewButton = widget.NewButtonWithIcon("Review", theme.VisibilityIcon(), application.reviewSelected)
	application.alignButton = widget.NewButtonWithIcon("Align Episodes", theme.NavigateNextIcon(), application.showExpectedAlignment)
	application.mediaDetailsButton = widget.NewButtonWithIcon("Media Details", theme.InfoIcon(), application.showMediaDetails)
	application.renameButton = widget.NewButtonWithIcon("Rename", theme.ConfirmIcon(), application.confirmRename)
	application.renameButton.Importance = widget.HighImportance
	application.organizeButton = widget.NewButtonWithIcon("Organize", theme.FolderIcon(), application.confirmOrganize)
	application.metadataButton = widget.NewButtonWithIcon("Write Metadata", theme.DocumentSaveIcon(), application.writeMetadata)
	application.historyButton = widget.NewButtonWithIcon("History", theme.HistoryIcon(), application.showHistory)
	application.window.SetMainMenu(fyne.NewMainMenu(
		fyne.NewMenu(
			"File",
			fyne.NewMenuItemWithIcon("Add File", theme.FileIcon(), application.addFile),
			fyne.NewMenuItemWithIcon("Add Folder", theme.FolderOpenIcon(), application.addFolder),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItemWithIcon("Settings", theme.SettingsIcon(), func() { application.openSettings(false) }),
		),
		fyne.NewMenu(
			"Help",
			fyne.NewMenuItemWithIcon("Check for Updates", theme.DownloadIcon(), application.checkForUpdates),
			fyne.NewMenuItemWithIcon("About", theme.InfoIcon(), func() {
				ShowAbout(application.app, application.window)
			}),
		),
	))

	toolbar := container.NewHScroll(container.NewHBox(
		application.importShowButton,
		widget.NewSeparator(),
		application.removeButton,
		application.clearButton,
		widget.NewSeparator(),
		application.matchButton,
		application.reviewButton,
		application.alignButton,
		application.mediaDetailsButton,
		application.renameButton,
		application.organizeButton,
		application.metadataButton,
		widget.NewSeparator(),
		application.historyButton,
	))
	application.status = widget.NewLabel("Drop video files or a folder to begin.")
	application.status.Wrapping = fyne.TextWrapWord
	application.details = widget.NewLabel("")
	application.details.Selectable = true
	application.details.Wrapping = fyne.TextWrapBreak
	application.details.Hide()
	footer := container.NewVBox(application.details, application.status)
	tableArea := container.New(&fileTableLayout{table: application.table}, application.table)
	emptyTitle := widget.NewLabelWithStyle(
		"Drop video files or a folder here",
		fyne.TextAlignCenter,
		fyne.TextStyle{Bold: true},
	)
	emptyHint := widget.NewLabel("or use the File menu to choose a source")
	emptyHint.Alignment = fyne.TextAlignCenter
	application.empty = container.NewCenter(container.NewVBox(emptyTitle, emptyHint))
	fileArea := container.NewStack(tableArea, application.empty)
	application.window.SetContent(container.NewBorder(toolbar, footer, nil, nil, fileArea))
	application.window.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		paths := make([]string, 0, len(uris))
		for _, uri := range uris {
			if uri.Scheme() == "file" {
				paths = append(paths, uri.Path())
			}
		}
		application.addPaths(paths)
	})
	application.window.SetOnClosed(func() {
		if application.updateCancel != nil {
			application.updateCancel()
		}
		if application.cancel != nil {
			application.cancel()
		}
	})
	application.updateFileArea()
	application.updateButtons()
}

// whenIdle runs action now, or after the current operation if there is one.
func (application *Application) whenIdle(action func()) {
	application.queued = append(application.queued, action)
	application.runQueued()
}

// runQueued runs what waited for an operation, until one of them starts another.
func (application *Application) runQueued() {
	for !application.busy && len(application.queued) > 0 {
		action := application.queued[0]
		application.queued = application.queued[1:]
		action()
	}
}

// refreshNames applies saved settings to the proposed names.
func (application *Application) refreshNames() {
	application.refreshNamesThen("Settings saved.")
}

// refreshNamesThen shows status once the names are up to date.
func (application *Application) refreshNamesThen(status string) {
	application.whenIdle(func() {
		application.busy = true
		application.setStatus("Refreshing names…")
		application.updateButtons()
		application.tasks.Go(func() {
			err := application.refreshProposedNames()
			fyne.Do(func() {
				application.busy = false
				defer application.runQueued()
				if err != nil {
					dialog.ShowError(err, application.window)
					application.updateButtons()
					return
				}
				application.setStatus(status)
				application.refresh()
			})
		})
	})
}

func (application *Application) sortFiles(column int) {
	application.clearSelection()
	application.sortAscending = column != application.sortColumn || !application.sortAscending
	application.sortColumn = column
	sort.SliceStable(application.files, func(left, right int) bool {
		a := application.fileColumnText(application.files[left], column)
		b := application.fileColumnText(application.files[right], column)
		a = strings.ToLower(a)
		b = strings.ToLower(b)
		if application.sortAscending {
			return a < b
		}
		return a > b
	})
	application.table.Refresh()
}

func (application *Application) selectRow(row int, modifiers fyne.KeyModifier) {
	if modifiers&fyne.KeyModifierShift != 0 && application.selectionAnchor >= 0 {
		application.selectedRows = make(map[int]bool)
		first, last := min(application.selectionAnchor, row), max(application.selectionAnchor, row)
		for index := first; index <= last; index++ {
			application.selectedRows[index] = true
		}
		application.selected = row
		return
	}
	if modifiers&fyne.KeyModifierShortcutDefault != 0 {
		if application.selectedRows[row] {
			delete(application.selectedRows, row)
			application.selected = -1
			for index := range application.selectedRows {
				application.selected = index
				break
			}
		} else {
			application.selectedRows[row] = true
			application.selected = row
		}
		application.selectionAnchor = row
		return
	}
	application.selectedRows = map[int]bool{row: true}
	application.selected = row
	application.selectionAnchor = row
}

func (application *Application) selectedIndices() []int {
	indices := make([]int, 0, len(application.selectedRows))
	for index := range application.selectedRows {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	return indices
}

func (application *Application) clearSelection() {
	application.selected = -1
	application.selectedRows = make(map[int]bool)
	application.selectionAnchor = -1
}

func (application *Application) fileColumnText(file media.File, column int) string {
	switch column {
	case 0:
		if file.Path == "" {
			return "Expected episode"
		}
		return filepath.Base(file.Path)
	case 1:
		return application.statusText(file)
	default:
		if file.IsExpectedEpisode() && file.Proposed == "" {
			return "Name completed after pairing"
		}
		return file.Proposed
	}
}

const (
	unsupportedMetadataStatus = "ready (unsupported metadata)"
	unsupportedMetadataTip    = "Embedded metadata writing is unsupported for this container, but rename still works."
	metadataWriteFailedStatus = "ready (metadata write failed)"
	metadataWriteFailedPrefix = "Embedded metadata could not be written"
	metadataPendingTip        = "Filename already matches; use Write Metadata to update embedded fields."
)

func (application *Application) writeEmbeddedMetadataEnabled() bool {
	return application.settings != nil && application.settings.Load().WriteEmbeddedMetadata
}

func (application *Application) unsupportedEmbeddedMetadata(file media.File) bool {
	return application.writeEmbeddedMetadataEnabled() &&
		file.Status == media.Ready &&
		file.Path != "" &&
		!unchanged(file) &&
		!metadata.Supported(file.Path)
}

func isMetadataWriteFailure(file media.File) bool {
	return file.Status == media.Ready && strings.HasPrefix(file.Message, metadataWriteFailedPrefix)
}

func (application *Application) statusText(file media.File) string {
	if isMetadataWriteFailure(file) {
		return metadataWriteFailedStatus
	}
	if application.unsupportedEmbeddedMetadata(file) {
		return unsupportedMetadataStatus
	}
	return string(rowStatus(file))
}

func (application *Application) statusTip(file media.File) string {
	if isMetadataWriteFailure(file) {
		return file.Message
	}
	if application.unsupportedEmbeddedMetadata(file) {
		return unsupportedMetadataTip
	}
	if rowStatus(file) == media.Metadata {
		return metadataPendingTip
	}
	return ""
}

func (application *Application) addFile() {
	dialog.ShowFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, application.window)
			return
		}
		if reader == nil {
			return
		}
		path := reader.URI().Path()
		_ = reader.Close()
		application.addPaths([]string{path})
	}, application.window)
}

func (application *Application) addFolder() {
	dialog.ShowFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, application.window)
			return
		}
		if uri != nil {
			application.addPaths([]string{uri.Path()})
		}
	}, application.window)
}

func (application *Application) importShow() {
	if application.busy {
		return
	}
	options := application.settings.Load()
	if err := application.settings.Validate(options); err != nil {
		dialog.ShowError(err, application.window)
		return
	}
	client := application.tvProvider(options)
	providerName := options.TVProvider.Label()
	queryEntry := xwidget.NewCompletionEntry(nil)
	queryEntry.SetPlaceHolder("TV show title")
	showSelect := widget.NewSelect(nil, nil)
	seasonSelect := widget.NewSelect(nil, nil)
	episodeSelect := widget.NewSelect(nil, nil)
	message := widget.NewLabel("")
	message.Wrapping = fyne.TextWrapWord
	var shows []tmdb.Show
	var seasons []tmdb.Season
	var episodes []tmdb.Episode
	var importDialog dialog.Dialog
	var searchTimer *time.Timer
	changingSelection := false
	requestGeneration := 0
	closed := false

	searchButton := widget.NewButton("Search "+providerName, nil)
	loadSeasonsButton := widget.NewButton("Load Seasons", nil)
	importButton := widget.NewButtonWithIcon("Import", theme.ContentAddIcon(), nil)
	cancelButton := widget.NewButton("Cancel Request", func() {
		if application.cancel != nil {
			application.cancel()
			message.SetText("Cancelling…")
		}
	})
	closeButton := widget.NewButton("Close", func() {
		if searchTimer != nil {
			searchTimer.Stop()
		}
		if application.cancel != nil {
			application.cancel()
		}
		queryEntry.HideCompletion()
		importDialog.Hide()
	})
	setRequestState := func(running bool) {
		application.busy = running
		if !running {
			application.cancel = nil
		}
		setEnabled(searchButton, !running)
		setEnabled(loadSeasonsButton, !running && len(shows) > 0)
		setEnabled(importButton, !running && len(episodes) > 0)
		setEnabled(cancelButton, running)
		application.updateButtons()
		if closed {
			application.runQueued()
		}
	}
	setRequestState(false)

	searchButton.OnTapped = func() {
		query := strings.TrimSpace(queryEntry.Text)
		if query == "" {
			message.SetText("Enter a TV show title.")
			return
		}
		requestGeneration++
		generation := requestGeneration
		ctx, cancel := context.WithCancel(context.Background())
		application.cancel = cancel
		setRequestState(true)
		message.SetText("Searching " + providerName + "…")
		application.tasks.Go(func() {
			results, err := client.SearchTV(ctx, query, 0, options.Language, options.IncludeAdult)
			fyne.Do(func() {
				if generation != requestGeneration {
					return
				}
				setRequestState(false)
				if ctx.Err() != nil {
					message.SetText("Search cancelled. Try again when ready.")
					return
				}
				if err != nil {
					message.SetText("Show search failed: " + err.Error())
					return
				}
				if len(results) > 10 {
					results = results[:10]
				}
				shows = results
				seasons = nil
				episodes = nil
				labels := make([]string, len(results))
				for index, show := range results {
					labels[index] = importLabel(show)
				}
				changingSelection = true
				showSelect.SetOptions(labels)
				queryEntry.SetOptions(labels)
				seasonSelect.SetOptions(nil)
				episodeSelect.SetOptions(nil)
				changingSelection = false
				if len(labels) == 0 {
					queryEntry.HideCompletion()
					message.SetText("No shows found. Try a different title.")
					return
				}
				message.SetText("")
				queryEntry.ShowCompletion()
			})
		})
	}

	loadSeasonsButton.OnTapped = func() {
		if changingSelection {
			return
		}
		selected := showSelect.SelectedIndex()
		if selected < 0 || selected >= len(shows) {
			message.SetText("Select a show first.")
			return
		}
		requestGeneration++
		generation := requestGeneration
		ctx, cancel := context.WithCancel(context.Background())
		application.cancel = cancel
		setRequestState(true)
		message.SetText("Loading seasons…")
		showID := shows[selected].ID
		application.tasks.Go(func() {
			results, err := client.ShowSeasons(ctx, showID, options.Language)
			fyne.Do(func() {
				if generation != requestGeneration {
					return
				}
				setRequestState(false)
				if ctx.Err() != nil {
					message.SetText("Season loading cancelled. Existing rows were not changed.")
					return
				}
				if err != nil {
					message.SetText("Season loading failed: " + err.Error())
					return
				}
				seasons = results
				episodes = nil
				labels := []string{"All seasons"}
				for _, season := range results {
					labels = append(labels, fmt.Sprintf("%s (%d episodes)", season.Name, season.EpisodeCount))
				}
				changingSelection = true
				seasonSelect.SetOptions(labels)
				episodeSelect.SetOptions(nil)
				changingSelection = false
				message.SetText("Choose one season or All seasons; episodes load automatically.")
				application.window.Canvas().Focus(seasonSelect)
			})
		})
	}

	loadEpisodes := func() {
		if changingSelection {
			return
		}
		showIndex := showSelect.SelectedIndex()
		seasonIndex := seasonSelect.SelectedIndex()
		episodes = nil
		changingSelection = true
		episodeSelect.SetOptions(nil)
		changingSelection = false
		if showIndex < 0 || showIndex >= len(shows) || seasonIndex < 0 {
			message.SetText("Select a show and season first.")
			return
		}
		var numbers []int
		if seasonIndex == 0 {
			numbers = selectedSeasonNumbers(seasons, options.IncludeSpecials)
		} else if seasonIndex-1 < len(seasons) {
			numbers = []int{seasons[seasonIndex-1].SeasonNumber}
		}
		if len(numbers) == 0 {
			message.SetText("The selected show has no importable seasons.")
			return
		}
		requestGeneration++
		generation := requestGeneration
		ctx, cancel := context.WithCancel(context.Background())
		application.cancel = cancel
		setRequestState(true)
		message.SetText("Loading episodes…")
		showID, knownSeasons := shows[showIndex].ID, seasons
		application.tasks.Go(func() {
			loaded, err := loadShowEpisodes(ctx, client, showID, numbers, options.Language)
			loaded = assignShowEpisodeNumbers(loaded, knownSeasons)
			fyne.Do(func() {
				if generation != requestGeneration {
					return
				}
				setRequestState(false)
				if ctx.Err() != nil {
					message.SetText("Episode import cancelled. Existing rows were not changed.")
					return
				}
				if err != nil {
					message.SetText("Could not load episodes: " + err.Error() + ". Choose the season again to retry.")
					return
				}
				if len(loaded) == 0 {
					message.SetText("No episodes are available for the selected season.")
					return
				}
				episodes = loaded
				labels := []string{fmt.Sprintf("All episodes (%d)", len(episodes))}
				for _, episode := range episodes {
					labels = append(labels, fmt.Sprintf("S%02dE%02d — %s", episode.SeasonNumber, episode.EpisodeNumber, episode.Name))
				}
				changingSelection = true
				episodeSelect.SetOptions(labels)
				episodeSelect.SetSelectedIndex(0)
				changingSelection = false
				setRequestState(false)
				message.SetText("Episodes are ready. Choose what to import, then select Import.")
				application.window.Canvas().Focus(episodeSelect)
			})
		})
	}

	importButton.OnTapped = func() {
		showIndex := showSelect.SelectedIndex()
		episodeIndex := episodeSelect.SelectedIndex()
		if showIndex < 0 || showIndex >= len(shows) || episodeIndex < 0 || len(episodes) == 0 {
			message.SetText("Select a show, season, and episode first.")
			return
		}
		selected := episodes
		if episodeIndex > 0 && episodeIndex-1 < len(episodes) {
			selected = episodes[episodeIndex-1 : episodeIndex]
		}
		added, err := application.importEpisodes(shows[showIndex], selected)
		if err != nil {
			message.SetText("Episode import failed: " + err.Error())
			return
		}
		importDialog.Hide()
		application.setStatus(fmt.Sprintf("Imported %d expected episode(s).", added))
		application.refresh()
	}

	showSelect.OnChanged = func(string) {
		if changingSelection {
			return
		}
		selected := showSelect.SelectedIndex()
		seasons = nil
		episodes = nil
		changingSelection = true
		seasonSelect.SetOptions(nil)
		episodeSelect.SetOptions(nil)
		changingSelection = false
		setRequestState(false)
		if selected < 0 || selected >= len(shows) {
			return
		}
		loadSeasonsButton.OnTapped()
	}
	seasonSelect.OnChanged = func(string) { loadEpisodes() }
	episodeSelect.OnChanged = func(string) { setRequestState(false) }

	queueSearch := func(query string) {
		for index, show := range shows {
			label := importLabel(show)
			if query == label {
				queryEntry.HideCompletion()
				showSelect.SetSelectedIndex(index)
				return
			}
		}
		requestGeneration++
		if application.cancel != nil {
			application.cancel()
		}
		query = strings.TrimSpace(query)
		seasons = nil
		episodes = nil
		changingSelection = true
		seasonSelect.SetOptions(nil)
		episodeSelect.SetOptions(nil)
		changingSelection = false
		setRequestState(false)
		if len([]rune(query)) < 2 {
			message.SetText("")
			return
		}
		if searchTimer == nil {
			searchTimer = time.AfterFunc(750*time.Millisecond, func() {
				fyne.Do(func() {
					searchTimer = nil
					if len([]rune(strings.TrimSpace(queryEntry.Text))) >= 2 {
						searchButton.OnTapped()
					}
				})
			})
		}
	}
	queryEntry.OnChanged = queueSearch
	queryEntry.OnSubmitted = func(query string) {
		if searchTimer != nil {
			searchTimer.Stop()
			searchTimer = nil
		}
		if len([]rune(strings.TrimSpace(query))) >= 2 {
			searchButton.OnTapped()
		}
	}
	content := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Title", queryEntry),
			widget.NewFormItem("Season", seasonSelect),
			widget.NewFormItem("Episodes", episodeSelect),
		),
		message,
		container.NewHBox(importButton, cancelButton, closeButton),
	)
	importDialog = dialog.NewCustomWithoutButtons("Import Show", content, application.window)
	importDialog.SetOnClosed(func() {
		closed = true
		application.runQueued()
	})
	importDialog.Resize(fyne.NewSize(720, 420))
	importDialog.Show()
}

func (application *Application) addPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	if application.busy {
		application.setStatus("Files will be added after the current operation.")
	}
	application.whenIdle(func() { application.addPathsNow(paths) })
}

func (application *Application) addPathsNow(paths []string) {
	options := application.settings.Load()
	var skipped []string
	var skipErr error
	discovered, err := application.discover(paths, media.DiscoverOptions{
		Recursive: options.ScanSubfolders, IgnoreHidden: options.IgnoreHidden, Folders: application.folders,
		OnSkip: func(folder string, err error) {
			skipped = append(skipped, folder)
			skipErr = err
		},
	})
	// One dialog reports everything, because matching replaces the status.
	if failure := errors.Join(err, skippedError(skipped, skipErr)); failure != nil {
		dialog.ShowError(failure, application.window)
	}
	if err != nil && len(discovered) == 0 && len(skipped) == 0 {
		return
	}

	if !slices.ContainsFunc(application.files, hasMatch) {
		application.filesFollow(application.activeProfile(), options)
	}
	existing := application.folders.NewPathSet()
	for _, file := range application.files {
		if file.Path != "" {
			existing.Add(file.Path)
		}
	}
	added := 0
	for _, file := range discovered {
		if !existing.Add(file.Path) {
			continue
		}
		application.files = append(application.files, file)
		added++
	}
	status := fmt.Sprintf("Added %d video file(s)", added)
	if len(skipped) > 0 {
		status += fmt.Sprintf("; %d subfolder(s) could not be fully read", len(skipped))
	}
	status += "."
	if listed := len(discovered) - added; listed > 0 {
		status += fmt.Sprintf(" %d already in the list.", listed)
	}
	application.setStatus(status)
	application.reconcileExpectedEpisodes()
	application.refresh()

	if added > 0 && options.AutoMatch {
		if options.TVProvider == media.ProviderTMDB && options.TMDBToken == "" {
			application.setStatus("Files added. Enter your TMDB token in Settings to match them.")
			return
		}
		application.startMatch()
	}
}

// skippedError gives the reason for a single skipped subfolder, or names the
// first few of several. It is nil when none was skipped.
func skippedError(folders []string, err error) error {
	if len(folders) == 0 {
		return nil
	}
	if len(folders) == 1 {
		return fmt.Errorf("a subfolder could not be fully read: %w", err)
	}
	const limit = 5
	named := folders[:min(limit, len(folders))]
	message := fmt.Sprintf("%d subfolders could not be fully read:\n%s", len(folders), strings.Join(named, "\n"))
	if more := len(folders) - len(named); more > 0 {
		message += fmt.Sprintf("\nand %d more", more)
	}
	return errors.New(message)
}

func (application *Application) importEpisodes(show tmdb.Show, episodes []tmdb.Episode) (int, error) {
	options := application.settings.Load()
	showEpisodes := showEpisodeOrdinals(episodes)
	existing := make(map[string]struct{}, len(application.files))
	for _, file := range application.files {
		if file.Imported {
			existing[expectedKey(file.Candidate)] = struct{}{}
		}
	}

	title := show.Name
	if options.PreferOriginalTitle && show.OriginalName != "" {
		title = show.OriginalName
	}
	if title == "" {
		title = show.OriginalName
	}
	imported := make([]media.File, 0, len(episodes))
	for _, episode := range episodes {
		candidate := media.Candidate{
			Provider: show.Provider, ID: show.ID, Kind: media.Episode, Title: title, OriginalTitle: show.OriginalName,
			SeriesYear: dateYear(show.FirstAirDate), Season: episode.SeasonNumber, Episode: episode.EpisodeNumber,
			EpisodeTitle: episode.Name, OriginalEpisodeTitle: episode.OriginalName,
			AirDate: episode.AirDate, Overview: episode.Overview,
			PosterPath: show.PosterPath, OriginalLanguage: show.OriginalLanguage,
			ShowEpisode: chooseShowEpisode(
				episode.ShowEpisode,
				showEpisodes[episodePositionKey(episode.SeasonNumber, episode.EpisodeNumber)],
			),
		}
		if show.Provider == media.ProviderTMDB {
			candidate.EpisodeTMDBID = episode.ID
		}
		if options.PreferOriginalTitle && episode.OriginalName != "" {
			candidate.EpisodeTitle = episode.OriginalName
		}
		if candidate.EpisodeTitle == "" {
			candidate.EpisodeTitle = fmt.Sprintf("Episode %02d", episode.EpisodeNumber)
		}
		key := expectedKey(candidate)
		if _, duplicate := existing[key]; duplicate {
			continue
		}
		proposed, err := expectedName(candidate, options)
		if err != nil {
			return 0, err
		}
		existing[key] = struct{}{}
		imported = append(imported, media.File{
			Imported: true,
			Parsed: media.Parsed{
				Kind: media.Episode, Query: cmp.Or(show.Name, title), Year: candidate.SeriesYear,
				Season: candidate.Season, Episode: candidate.Episode,
				ShowEpisode: candidate.ShowEpisode,
			},
			Candidate: candidate, Proposed: proposed, Status: media.Expected,
			Message: "waiting for a local file",
		})
	}

	application.files = append(application.files, imported...)
	application.reconcileExpectedEpisodes()
	return len(imported), nil
}

func (application *Application) reconcileExpectedEpisodes() {
	options := application.settings.Load()
	for localIndex := 0; localIndex < len(application.files); localIndex++ {
		local := application.files[localIndex]
		if !isUnpairedEpisodeFile(local) || !hasEpisodeIdentifier(local) {
			continue
		}

		expectedIndex := -1
		for index, expected := range application.files {
			if !expected.IsExpectedEpisode() ||
				expected.Parsed.Season != local.Parsed.Season || expected.Parsed.Episode != local.Parsed.Episode ||
				neverPairs(local, expected) {
				continue
			}
			if expectedIndex >= 0 {
				expectedIndex = -1
				break
			}
			expectedIndex = index
		}
		if expectedIndex < 0 {
			continue
		}

		localMatches := 0
		for _, candidate := range application.files {
			if isUnpairedEpisodeFile(candidate) && hasEpisodeIdentifier(candidate) &&
				competesForExpected(candidate, local, application.files[expectedIndex]) &&
				candidate.Parsed.Season == local.Parsed.Season && candidate.Parsed.Episode == local.Parsed.Episode {
				localMatches++
			}
		}
		if localMatches != 1 {
			continue
		}

		if application.applyEpisodePairing(localIndex, expectedIndex, options) {
			localIndex--
		}
	}

	for localIndex := 0; localIndex < len(application.files); localIndex++ {
		local := application.files[localIndex]
		showEpisode, found := showEpisodeNumber(local)
		if local.Imported || local.Path == "" || local.Parsed.MultiEpisode || !found {
			continue
		}

		expectedIndex := -1
		for index, expected := range application.files {
			if !expected.IsExpectedEpisode() || expected.Parsed.ShowEpisode != showEpisode ||
				neverPairs(local, expected) {
				continue
			}
			if expectedIndex >= 0 {
				expectedIndex = -1
				break
			}
			expectedIndex = index
		}
		if expectedIndex < 0 {
			continue
		}

		matchingLocals := 0
		for _, candidate := range application.files {
			candidateEpisode, candidateFound := showEpisodeNumber(candidate)
			if !candidate.Imported && !candidate.Parsed.MultiEpisode && candidateFound &&
				candidateEpisode == showEpisode &&
				competesForExpected(candidate, local, application.files[expectedIndex]) {
				matchingLocals++
			}
		}
		if matchingLocals != 1 {
			continue
		}
		if application.applyEpisodePairing(localIndex, expectedIndex, options) {
			localIndex--
		}
	}

	for localIndex := 0; localIndex < len(application.files); localIndex++ {
		local := application.files[localIndex]
		episode, found := leadingEpisodeNumber(local)
		if local.Imported || local.Path == "" || local.Parsed.MultiEpisode || !found {
			continue
		}

		expectedIndex := -1
		for index, expected := range application.files {
			if !expected.IsExpectedEpisode() || expected.Candidate.Episode != episode ||
				expected.Candidate.Season == 0 && media.InRegularSeasonFolder(local.Path) ||
				neverPairs(local, expected) {
				continue
			}
			if expectedIndex >= 0 {
				expectedIndex = -1
				break
			}
			expectedIndex = index
		}
		if expectedIndex < 0 {
			continue
		}

		matchingLocals := 0
		for _, candidate := range application.files {
			candidateEpisode, candidateFound := leadingEpisodeNumber(candidate)
			if !candidate.Imported && !candidate.Parsed.MultiEpisode && candidateFound && candidateEpisode == episode &&
				competesForExpected(candidate, local, application.files[expectedIndex]) {
				matchingLocals++
			}
		}
		if matchingLocals != 1 {
			continue
		}
		if application.applyEpisodePairing(localIndex, expectedIndex, options) {
			localIndex--
		}
	}

	for localIndex := 0; localIndex < len(application.files); localIndex++ {
		local := application.files[localIndex]
		if local.Imported || local.Path == "" || local.Parsed.MultiEpisode {
			continue
		}

		expectedIndex := -1
		for index, expected := range application.files {
			if !expected.IsExpectedEpisode() ||
				!filenameContainsEpisodeTitle(local.Path, expected.Candidate.EpisodeTitle) ||
				neverPairs(local, expected) {
				continue
			}
			if expectedIndex >= 0 {
				expectedIndex = -1
				break
			}
			expectedIndex = index
		}
		if expectedIndex < 0 {
			continue
		}
		matchingLocals := 0
		for _, candidate := range application.files {
			if !candidate.Imported && candidate.Path != "" && !candidate.Parsed.MultiEpisode &&
				filenameContainsEpisodeTitle(candidate.Path, application.files[expectedIndex].Candidate.EpisodeTitle) &&
				competesForExpected(candidate, local, application.files[expectedIndex]) {
				matchingLocals++
			}
		}
		if matchingLocals != 1 {
			continue
		}

		if application.applyEpisodePairing(localIndex, expectedIndex, options) {
			localIndex--
		}
	}
}

// hasEpisodeIdentifier reports whether the filename gives both a season and an
// episode, so that any other number in it belongs to the title.
func hasEpisodeIdentifier(file media.File) bool {
	return file.Parsed.Kind == media.Episode && file.Parsed.ShowEpisode == 0 && !file.Parsed.UnnumberedSpecial()
}

func leadingEpisodeNumber(file media.File) (int, bool) {
	if hasEpisodeIdentifier(file) {
		return 0, false
	}
	// In 24 - Special - Title, unlike 01 - Title, the number is the show.
	if file.Parsed.UnnumberedSpecial() && media.Parse(filepath.Base(file.Path)).Kind == media.Episode {
		return 0, false
	}
	filename := strings.TrimSuffix(filepath.Base(file.Path), filepath.Ext(file.Path))
	match := leadingEpisodeNumberPattern.FindStringSubmatch(filename)
	if match == nil {
		return 0, false
	}
	episode, err := strconv.Atoi(match[1])
	return episode, err == nil
}

func showEpisodeNumber(file media.File) (int, bool) {
	if file.Parsed.ShowEpisode > 0 {
		return file.Parsed.ShowEpisode, true
	}
	// Specials have no show-wide number.
	if hasEpisodeIdentifier(file) || file.Parsed.UnnumberedSpecial() {
		return 0, false
	}
	filename := strings.TrimSuffix(filepath.Base(file.Path), filepath.Ext(file.Path))
	if match := leadingShowEpisodeNumberPattern.FindStringSubmatch(filename); match != nil {
		episode, err := strconv.Atoi(match[1])
		return episode, err == nil && episode > 0
	}
	match := bareShowEpisodeNumberPattern.FindStringSubmatch(filename)
	if match == nil {
		return 0, false
	}
	episode, err := strconv.Atoi(match[1])
	return episode, err == nil
}

func chooseShowEpisode(explicit, inferred int) int {
	if explicit > 0 {
		return explicit
	}
	return inferred
}

func assignShowEpisodeNumbers(episodes []tmdb.Episode, seasons []tmdb.Season) []tmdb.Episode {
	ordered := append([]tmdb.Season(nil), seasons...)
	sort.Slice(ordered, func(left, right int) bool {
		return ordered[left].SeasonNumber < ordered[right].SeasonNumber
	})
	offsets := make(map[int]int, len(ordered))
	offset := 0
	for _, season := range ordered {
		if season.SeasonNumber <= 0 {
			continue
		}
		if season.EpisodeCount <= 0 {
			break
		}
		offsets[season.SeasonNumber] = offset
		offset += season.EpisodeCount
	}

	result := append([]tmdb.Episode(nil), episodes...)
	for index := range result {
		offset, found := offsets[result[index].SeasonNumber]
		if !found || result[index].EpisodeNumber <= 0 {
			continue
		}
		result[index].ShowEpisode = offset + result[index].EpisodeNumber
	}
	return result
}

func showEpisodeOrdinals(episodes []tmdb.Episode) map[string]int {
	regular := make([]tmdb.Episode, 0, len(episodes))
	for _, episode := range episodes {
		if episode.SeasonNumber > 0 && episode.EpisodeNumber > 0 {
			regular = append(regular, episode)
		}
	}
	sort.Slice(regular, func(left, right int) bool {
		if regular[left].SeasonNumber != regular[right].SeasonNumber {
			return regular[left].SeasonNumber < regular[right].SeasonNumber
		}
		return regular[left].EpisodeNumber < regular[right].EpisodeNumber
	})
	if len(regular) == 0 || regular[0].SeasonNumber != 1 || regular[0].EpisodeNumber != 1 {
		return nil
	}

	ordinals := make(map[string]int, len(regular))
	previousSeason := 1
	previousEpisode := 0
	for index, episode := range regular {
		if episode.SeasonNumber == previousSeason {
			if episode.EpisodeNumber != previousEpisode+1 {
				return nil
			}
		} else if episode.SeasonNumber != previousSeason+1 || episode.EpisodeNumber != 1 {
			return nil
		}
		ordinals[episodePositionKey(episode.SeasonNumber, episode.EpisodeNumber)] = index + 1
		previousSeason = episode.SeasonNumber
		previousEpisode = episode.EpisodeNumber
	}
	return ordinals
}

func episodePositionKey(season, episode int) string {
	return fmt.Sprintf("%d/%d", season, episode)
}

func (application *Application) applyEpisodePairing(localIndex, expectedIndex int, options settings.Settings) bool {
	paired, err := pairEpisode(application.files[localIndex], application.files[expectedIndex], options)
	if err != nil {
		application.files[localIndex].Status = media.Error
		application.files[localIndex].Message = err.Error()
		return false
	}
	application.files[localIndex] = paired
	application.files = append(application.files[:expectedIndex], application.files[expectedIndex+1:]...)
	return expectedIndex < localIndex
}

func filenameContainsEpisodeTitle(path, title string) bool {
	filename := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	normalizedFilename := normalizeEpisodeTitle(filename)
	normalizedTitle := normalizeEpisodeTitle(title)
	return normalizedTitle != "" && containsAtTokenBoundaries(normalizedFilename, normalizedTitle)
}

func normalizeEpisodeTitle(value string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(value), func(character rune) bool {
		return unicode.IsSpace(character) || character == '.' || character == '_' || character == '-'
	}), " ")
}

func containsAtTokenBoundaries(value, target string) bool {
	valueRunes := []rune(value)
	targetRunes := []rune(target)
	for start := 0; start+len(targetRunes) <= len(valueRunes); start++ {
		end := start + len(targetRunes)
		if string(valueRunes[start:end]) != target ||
			start > 0 && isTitleWordRune(valueRunes[start-1]) ||
			end < len(valueRunes) && isTitleWordRune(valueRunes[end]) {
			continue
		}
		return true
	}
	return false
}

func isTitleWordRune(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsNumber(character)
}

func isUnpairedEpisodeFile(file media.File) bool {
	return !file.Imported && file.Path != "" && file.Parsed.Kind == media.Episode && !file.Parsed.MultiEpisode
}

func (application *Application) pairExpected(localIndex, expectedIndex int) error {
	if localIndex < 0 || localIndex >= len(application.files) ||
		expectedIndex < 0 || expectedIndex >= len(application.files) || localIndex == expectedIndex {
		return fmt.Errorf("invalid pairing selection")
	}
	local := application.files[localIndex]
	expected := application.files[expectedIndex]
	if local.Path == "" || !expected.IsExpectedEpisode() {
		return fmt.Errorf("choose a local file and an unpaired expected episode")
	}
	if local.Parsed.MultiEpisode {
		return fmt.Errorf("a multi-episode file cannot be paired with a single expected episode")
	}

	options := application.settings.Load()
	var released []media.File
	if local.IsEpisodePairing() {
		restored, err := unpairedExpected(local, options)
		if err != nil {
			return err
		}
		released = append(released, restored)
	}
	paired, err := pairEpisode(local, expected, options)
	if err != nil {
		return err
	}
	// Nothing can fail from here, so a failed change leaves the list as it was.
	application.files[localIndex] = paired
	application.files = append(application.files[:expectedIndex], application.files[expectedIndex+1:]...)
	application.files = append(application.files, released...)
	return nil
}

type episodeAlignmentSlot struct {
	index     int
	candidate media.Candidate
	expected  bool
}

func (application *Application) expectedAlignment(localIndices []int, expectedIndex int) ([]episodeAlignmentSlot, error) {
	if len(localIndices) == 0 || expectedIndex < 0 || expectedIndex >= len(application.files) ||
		!application.files[expectedIndex].IsExpectedEpisode() {
		return nil, fmt.Errorf("choose local episode files and an expected episode")
	}
	for _, index := range localIndices {
		if index < 0 || index >= len(application.files) || !isUnpairedEpisodeFile(application.files[index]) {
			return nil, fmt.Errorf("only unpaired local episode files can be aligned")
		}
	}

	target := application.files[expectedIndex].Candidate
	slots := make([]episodeAlignmentSlot, 0)
	for index, file := range application.files {
		if !file.Imported || file.Candidate.TitleID() != target.TitleID() {
			continue
		}
		slots = append(slots, episodeAlignmentSlot{index: index, candidate: file.Candidate, expected: file.IsExpectedEpisode()})
	}
	sort.Slice(slots, func(left, right int) bool {
		if slots[left].candidate.Season != slots[right].candidate.Season {
			return slots[left].candidate.Season < slots[right].candidate.Season
		}
		return slots[left].candidate.Episode < slots[right].candidate.Episode
	})
	start := -1
	for index, slot := range slots {
		if slot.index == expectedIndex {
			start = index
			break
		}
	}
	if start < 0 || start+len(localIndices) > len(slots) {
		return nil, fmt.Errorf("not enough consecutive expected episodes remain")
	}
	selected := slots[start : start+len(localIndices)]
	for _, slot := range selected {
		if !slot.expected {
			return nil, fmt.Errorf("destination range includes S%02dE%02d, which is already paired", slot.candidate.Season, slot.candidate.Episode)
		}
	}
	return selected, nil
}

func (application *Application) expectedAlignmentPreview(localIndices []int, expectedIndex int) ([]string, error) {
	slots, err := application.expectedAlignment(localIndices, expectedIndex)
	if err != nil {
		return nil, err
	}
	preview := make([]string, len(slots))
	for index, slot := range slots {
		preview[index] = fmt.Sprintf("%s → S%02dE%02d %s", filepath.Base(application.files[localIndices[index]].Path),
			slot.candidate.Season, slot.candidate.Episode, slot.candidate.EpisodeTitle)
	}
	return preview, nil
}

func (application *Application) alignExpectedEpisodes(localIndices []int, expectedIndex int) error {
	slots, err := application.expectedAlignment(localIndices, expectedIndex)
	if err != nil {
		return err
	}
	localPaths := make([]string, len(localIndices))
	for index, localIndex := range localIndices {
		localPaths[index] = application.files[localIndex].Path
	}
	trial := &Application{files: append([]media.File(nil), application.files...), settings: application.settings}
	for index, slot := range slots {
		localIndex, destinationIndex := -1, -1
		for fileIndex, file := range trial.files {
			if file.Path == localPaths[index] && !file.Imported {
				localIndex = fileIndex
			}
			if file.IsExpectedEpisode() && file.Candidate.TitleID() == slot.candidate.TitleID() &&
				file.Candidate.Season == slot.candidate.Season && file.Candidate.Episode == slot.candidate.Episode {
				destinationIndex = fileIndex
			}
		}
		if localIndex < 0 || destinationIndex < 0 {
			return fmt.Errorf("episode alignment changed before it could be applied")
		}
		if err := trial.pairExpected(localIndex, destinationIndex); err != nil {
			return err
		}
	}
	application.files = trial.files
	application.clearSelection()
	return nil
}

func (application *Application) unpairExpected(index int) error {
	if index < 0 || index >= len(application.files) {
		return fmt.Errorf("invalid pairing selection")
	}
	paired := application.files[index]
	if !paired.IsEpisodePairing() {
		return fmt.Errorf("selected row is not paired")
	}
	expected, err := unpairedExpected(paired, application.settings.Load())
	if err != nil {
		return err
	}
	application.files[index] = media.File{
		Path: paired.Path, Parsed: paired.PairedFrom, Status: media.Unmatched, Message: "not paired",
	}
	application.files = append(application.files, expected)
	return nil
}

// expectedName names an episode that has no local file yet. The name is empty
// when the template only lacks the technical values that pairing will provide.
func expectedName(candidate media.Candidate, options settings.Settings) (string, error) {
	proposed, err := options.FormatName("", candidate)
	if err == nil || options.NamingMode != settings.NamingAdvanced ||
		!media.AdvancedTemplateUsesTechnicalMetadata(namingTemplate(options, candidate.Kind)) {
		return proposed, err
	}
	// Example values tell missing technical data apart from other errors.
	_, err = options.FormatNameWithMetadata("", candidate, media.ExampleTechnicalMetadata())
	return "", err
}

func unpairedExpected(file media.File, options settings.Settings) (media.File, error) {
	proposed, err := expectedName(file.Candidate, options)
	if err != nil {
		return media.File{}, err
	}
	file.Path = ""
	file.Imported = true
	file.Parsed = media.Parsed{
		Kind: media.Episode, Query: file.Candidate.Title, Year: file.Candidate.SeriesYear,
		Season: file.Candidate.Season, Episode: file.Candidate.Episode,
		ShowEpisode: file.Candidate.ShowEpisode,
	}
	file.Technical = mediainfo.Metadata{}
	file.PairedFrom = media.Parsed{}
	file.Proposed = proposed
	file.Status = media.Expected
	file.Message = "waiting for a local file"
	return file, nil
}

func pairEpisode(local, expected media.File, options settings.Settings) (media.File, error) {
	if options.NamingMode == settings.NamingAdvanced &&
		media.AdvancedTemplateUsesTechnicalMetadata(namingTemplate(options, media.Episode)) &&
		local.Technical.Bindings == nil {
		technical, err := mediainfo.Probe(context.Background(), options.MediaInfoExecutable, local.Path)
		if err != nil {
			return media.File{}, err
		}
		local.Technical = technical
	}
	proposed, err := options.FormatNameWithMetadata(local.Path, expected.Candidate, local.Technical)
	if err != nil {
		return media.File{}, err
	}
	expected.Path = local.Path
	expected.Imported = true
	expected.PairedFrom = local.Parsed
	if local.IsEpisodePairing() {
		expected.PairedFrom = local.PairedFrom
	}
	expected.Parsed = expected.PairedFrom
	expected.Parsed.Season = expected.Candidate.Season
	expected.Parsed.Episode = expected.Candidate.Episode
	expected.Proposed = proposed
	expected.Status = media.Ready
	expected.Message = ""
	return expected, nil
}

func expectedKey(candidate media.Candidate) string {
	return fmt.Sprintf("%s/%d/%d/%d", candidate.Provider.Key(), candidate.ID, candidate.Season, candidate.Episode)
}

func importLabel(show tmdb.Show) string {
	return fmt.Sprintf("%s (%s) — %s %d", show.Name, optionalDateYear(show.FirstAirDate), show.Provider.Label(), show.ID)
}

func dateYear(value string) int {
	if len(value) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(value[:4])
	return year
}

func selectedSeasonNumbers(seasons []tmdb.Season, includeSpecials bool) []int {
	numbers := make([]int, 0, len(seasons))
	for _, season := range seasons {
		if season.SeasonNumber == 0 && !includeSpecials {
			continue
		}
		numbers = append(numbers, season.SeasonNumber)
	}
	return numbers
}

func loadShowEpisodes(
	ctx context.Context,
	client matcher.TVProvider,
	showID int,
	seasons []int,
	language string,
) ([]tmdb.Episode, error) {
	var episodes []tmdb.Episode
	for _, season := range seasons {
		loaded, err := client.SeasonEpisodes(ctx, showID, season, language)
		if err != nil {
			return nil, fmt.Errorf("load season %d: %w", season, err)
		}
		episodes = append(episodes, loaded...)
	}
	return episodes, nil
}

func (application *Application) removeSelected() {
	if application.selected < 0 || application.selected >= len(application.files) || application.busy {
		return
	}
	if len(application.selectedRows) == 0 {
		application.selectedRows = map[int]bool{application.selected: true}
	}
	remaining := make([]media.File, 0, len(application.files)-len(application.selectedRows))
	for index, file := range application.files {
		if !application.selectedRows[index] {
			remaining = append(remaining, file)
		}
	}
	application.files = remaining
	application.clearSelection()
	application.refresh()
}

func (application *Application) clear() {
	if application.cancel != nil {
		application.cancel()
	}
	application.files = nil
	application.clearSelection()
	application.setStatus("List cleared.")
	application.refresh()
}

func (application *Application) matchOrCancel() {
	if application.busy {
		if application.cancel != nil {
			application.cancel()
		}
		return
	}
	application.startMatch()
}

func (application *Application) startMatch() {
	if len(application.files) == 0 || application.busy {
		return
	}
	options := application.settings.Load()
	if err := application.settings.Validate(options); err != nil {
		dialog.ShowError(err, application.window)
		return
	}

	profile := application.activeProfile()
	ctx, cancel := context.WithCancel(context.Background())
	application.cancel = cancel
	application.busy = true
	application.setStatus("Matching files…")
	application.updateButtons()

	input := append([]media.File(nil), application.files...)
	application.tasks.Go(func() {
		engine := application.matcher(options)
		results := engine.Match(ctx, input, options)
		application.markMetadataPending(results)
		fyne.Do(func() {
			application.cancel = nil
			application.busy = false
			defer application.runQueued()
			if ctx.Err() != nil {
				application.setStatus("Matching cancelled.")
			} else {
				if options.SortMatchedByStatus {
					sortMatchedFiles(results)
					application.clearSelection()
				}
				application.files = results
				// Match leaves imported episodes as they are, and a reviewed match
				// that it could not refresh, with a message.
				if !slices.ContainsFunc(results, func(file media.File) bool {
					return file.Imported || file.Reviewed.ID != 0 && file.Message != ""
				}) {
					application.filesFollow(profile, options)
				}
				application.setStatus(matchSummary(results))
			}
			application.refresh()
		})
	})
}

func (application *Application) reviewSelected() {
	if !application.canReview() {
		return
	}
	index := application.selected
	file := application.files[index]
	if file.Path == "" {
		return
	}
	options := application.settings.Load()
	candidates := reviewCandidates(file.Candidates)
	// reviewed carries the episode numbers entered in the manual search to Resolve.
	reviewed := file.Parsed
	// searched are the titles that candidates were searched with.
	searched := append(media.ParentHints(file.Path), file.Parsed)
	selected := -1
	message := widget.NewLabel(fmt.Sprintf("Select the best match for %q.", file.Parsed.Query))
	message.Wrapping = fyne.TextWrapWord
	candidateList := widget.NewList(
		func() int { return len(candidates) },
		func() fyne.CanvasObject {
			poster := canvas.NewImageFromResource(theme.FileImageIcon())
			poster.FillMode = canvas.ImageFillContain
			poster.SetMinSize(fyne.NewSize(40, 60))
			title := widget.NewLabel("")
			title.TextStyle.Bold = true
			overview := widget.NewLabel("")
			return container.NewHBox(poster, container.NewVBox(title, overview))
		},
		func(id widget.ListItemID, object fyne.CanvasObject) {
			candidate := candidates[id]
			row := object.(*fyne.Container)
			poster := canvas.NewImageFromResource(theme.FileImageIcon())
			if candidate.PosterPath != "" {
				poster = canvas.NewImageFromURI(storage.NewURI(posterURL(candidate.PosterPath)))
			}
			poster.FillMode = canvas.ImageFillContain
			poster.SetMinSize(fyne.NewSize(40, 60))
			row.Objects[0] = poster
			text := row.Objects[1].(*fyne.Container)
			year := candidate.Year
			if candidate.Kind == media.Episode {
				year = candidate.SeriesYear
			}
			title := fmt.Sprintf("%s (%d)", candidate.Title, year)
			if candidate.Kind == media.Episode {
				title += " — " + candidate.Provider.Label()
			}
			text.Objects[0].(*widget.Label).SetText(title)
			text.Objects[1].(*widget.Label).SetText(truncate(candidate.Overview, 90))
			row.Refresh()
		},
	)
	candidateList.OnSelected = func(id widget.ListItemID) { selected = id }
	if len(candidates) > 0 {
		candidateList.Select(0)
	} else {
		message.SetText("No matches are available. Search below.")
	}

	reviewCtx, cancelReview := context.WithCancel(context.Background())
	var reviewDialog dialog.Dialog
	selectButton := widget.NewButtonWithIcon("Select", theme.ConfirmIcon(), func() {
		if selected < 0 || selected >= len(candidates) {
			message.SetText("Choose a candidate first.")
			return
		}
		selectedCandidate := candidates[selected]
		// A match that ended since Review opened may have moved the file.
		index := application.fileIndex(file.Path)
		if index < 0 {
			message.SetText("This file is no longer in the list.")
			return
		}
		input := append([]media.File(nil), application.files...)
		parsed := reviewed
		if selectedCandidate.Kind == media.Movie {
			parsed = media.Parsed{Kind: media.Movie, Query: file.Parsed.Query, Year: file.Parsed.Year}
		}
		offered, titles := candidates, searched
		message.SetText("Loading metadata…")
		application.tasks.Go(func() {
			engine := application.matcher(options)
			indices := []int{index}
			if selectedCandidate.Kind == media.Episode && file.Parsed.Kind == media.Episode {
				selectedCandidate = engine.WithAliases(reviewCtx, selectedCandidate, offered, titles)
				indices = matcher.EpisodeGroupIndices(input, index, selectedCandidate)
			}
			input[index].Parsed = parsed
			resolved := engine.ResolveGroup(reviewCtx, input, indices, selectedCandidate, options)
			if resolved[index].Status != media.Ready {
				resolved[index].Parsed = file.Parsed
			}
			application.markMetadataPending(resolved)
			fyne.Do(func() {
				if reviewCtx.Err() != nil {
					return
				}
				reviewDialog.Hide()
				// The results of a running match would replace the choice.
				application.whenIdle(func() {
					applied := 0
					for _, member := range indices {
						if current := application.fileIndex(resolved[member].Path); current >= 0 {
							application.files[current] = resolved[member]
							applied++
						}
					}
					application.setStatus(fmt.Sprintf("Match applied to %d file(s).", applied))
					application.refresh()
				})
			})
		})
	})
	setEnabled(selectButton, len(candidates) > 0)
	buttons := []fyne.CanvasObject{selectButton}
	hasExpectedEpisodes := file.IsEpisodePairing()
	for _, candidate := range application.files {
		hasExpectedEpisodes = hasExpectedEpisodes || candidate.IsExpectedEpisode()
	}
	if hasExpectedEpisodes && !file.Parsed.MultiEpisode {
		pairButton := widget.NewButton("Expected Episodes…", func() {
			reviewDialog.Hide()
			application.reviewExpectedPairing(index)
		})
		buttons = append(buttons, pairButton)
	}
	titleEntry := widget.NewEntry()
	titleEntry.SetText(file.Parsed.Query)
	yearEntry := widget.NewEntry()
	yearEntry.SetText(optionalNumber(file.Parsed.Year))
	idEntry := widget.NewEntry()
	idEntry.SetPlaceHolder("Optional")
	seasonEntry, episodeEntry := widget.NewEntry(), widget.NewEntry()
	if file.Parsed.ShowEpisode > 0 {
		episodeEntry.SetPlaceHolder(fmt.Sprintf("E%02d", file.Parsed.ShowEpisode))
	} else if file.Parsed.Kind == media.Episode || file.Parsed.Episode > 0 {
		seasonEntry.SetText(strconv.Itoa(file.Parsed.Season))
		episodeEntry.SetText(episodeNumbers(file.Parsed))
	}
	idLabel := widget.NewLabel("")
	providerSelect := widget.NewSelect(providerLabels(), nil)
	providerSelect.SetSelected(options.TVProvider.Label())
	// Movies always come from TMDB.
	showProvider := func(kind string) {
		provider := media.ProviderTMDB
		if kind == "TV series" {
			provider = providerLabeled(providerSelect.Selected)
			providerSelect.Enable()
		} else {
			providerSelect.Disable()
		}
		idLabel.SetText(provider.Label() + " ID")
	}
	kindSelect := widget.NewSelect([]string{"Movie", "TV series"}, func(kind string) {
		for _, entry := range []*widget.Entry{seasonEntry, episodeEntry} {
			if kind == "TV series" {
				entry.Enable()
			} else {
				entry.Disable()
			}
		}
		showProvider(kind)
	})
	providerSelect.OnChanged = func(string) { showProvider(kindSelect.Selected) }
	kindSelect.SetSelected("Movie")
	if file.Parsed.Kind == media.Episode {
		kindSelect.SetSelected("TV series")
	}
	var content, searchControls *fyne.Container
	// The search starts hidden behind this button while there are candidates.
	var searchAgainButton *widget.Button
	searchAgainButton = widget.NewButtonWithIcon("Search Again", theme.SearchIcon(), func() {
		searchAgainButton.Hide()
		searchControls.Show()
		content.Refresh() // gives the controls their space
	})
	buttons = append(buttons, searchAgainButton)
	searchButton := widget.NewButtonWithIcon("Search", theme.SearchIcon(), nil)
	searchButton.OnTapped = func() {
		parsed, id, err := manualSearchParsed(
			titleEntry.Text, yearEntry.Text, kindSelect.Selected,
			seasonEntry.Text, episodeEntry.Text, idEntry.Text, file.Parsed,
		)
		if err != nil {
			message.SetText(err.Error())
			return
		}
		entered := file.Parsed
		if parsed.Kind == media.Episode {
			entered = parsed
			entered.Query, entered.Year = file.Parsed.Query, file.Parsed.Year
		}
		setEnabled(searchButton, false)
		searchOptions := options
		searchOptions.TVProvider = providerLabeled(providerSelect.Selected)
		source := media.ProviderTMDB
		if parsed.Kind == media.Episode {
			source = searchOptions.TVProvider
		}
		message.SetText("Searching " + source.Label() + "…")
		application.tasks.Go(func() {
			engine := application.matcher(options)
			var found []media.Candidate
			if id > 0 {
				candidate, lookupErr := engine.Lookup(reviewCtx, parsed, id, searchOptions)
				err = lookupErr
				if err == nil {
					found = []media.Candidate{candidate}
				}
			} else {
				found, err = engine.Search(reviewCtx, parsed, searchOptions)
			}
			fyne.Do(func() {
				if reviewCtx.Err() != nil {
					return
				}
				setEnabled(searchButton, true)
				if err != nil {
					message.SetText("Search failed: " + err.Error())
					return
				}
				// A failed search keeps the earlier results and their numbers.
				candidates, reviewed = reviewCandidates(found), entered
				searched = nil // an ID names its show without a title
				if id == 0 {
					searched = []media.Parsed{parsed}
				}
				selected = -1
				candidateList.UnselectAll()
				candidateList.Refresh()
				setEnabled(selectButton, len(candidates) > 0)
				if len(candidates) == 0 {
					message.SetText("No matches found. Try another title, year, or type.")
					return
				}
				searchControls.Hide()
				searchAgainButton.Show()
				content.Refresh()
				message.SetText(fmt.Sprintf("Found %d match(es). Choose one below.", len(candidates)))
				candidateList.Select(0)
			})
		})
	}
	searchControls = container.NewVBox(
		widget.NewForm(widget.NewFormItem("Title", titleEntry)),
		container.NewGridWithColumns(
			6,
			container.NewVBox(widget.NewLabel("Year"), yearEntry),
			container.NewVBox(widget.NewLabel("Type"), kindSelect),
			container.NewVBox(widget.NewLabel("Season"), seasonEntry),
			container.NewVBox(widget.NewLabel("Episode"), episodeEntry),
			container.NewVBox(widget.NewLabel("TV provider"), providerSelect),
			container.NewVBox(idLabel, idEntry),
		),
		container.NewCenter(searchButton),
	)
	if len(candidates) > 0 {
		searchControls.Hide()
	} else {
		searchAgainButton.Hide()
	}
	top := container.NewVBox(message, searchControls)
	content = container.NewBorder(top, container.NewCenter(container.NewHBox(buttons...)), nil, nil, candidateList)
	title := "Select Movie"
	if file.Parsed.Kind == media.Episode {
		title = "Select TV Series"
	}
	reviewDialog = dialog.NewCustom(title, "Skip", content, application.window)
	reviewDialog.SetOnClosed(cancelReview)
	reviewDialog.Resize(fyne.NewSize(700, 500))
	reviewDialog.Show()
}

func (application *Application) fileIndex(path string) int {
	return slices.IndexFunc(application.files, func(file media.File) bool { return file.Path == path })
}

func (application *Application) alignmentSelection() []int {
	indices := application.selectedIndices()
	if len(indices) == 0 {
		return nil
	}
	for _, index := range indices {
		if index < 0 || index >= len(application.files) || !isUnpairedEpisodeFile(application.files[index]) {
			return nil
		}
	}
	return indices
}

func (application *Application) canAlignExpectedEpisodes() bool {
	if application.busy || len(application.alignmentSelection()) == 0 {
		return false
	}
	for _, file := range application.files {
		if file.IsExpectedEpisode() {
			return true
		}
	}
	return false
}

func (application *Application) dropExpectedAlignment(expectedIndex int) {
	localIndices := application.alignmentSelection()
	if len(localIndices) == 0 || expectedIndex < 0 || expectedIndex >= len(application.files) ||
		!application.files[expectedIndex].IsExpectedEpisode() {
		application.setStatus("Drop selected local episodes onto an expected episode row.")
		return
	}
	preview, err := application.expectedAlignmentPreview(localIndices, expectedIndex)
	if err != nil {
		dialog.ShowError(err, application.window)
		return
	}
	dialog.ShowConfirm("Align episodes", strings.Join(preview, "\n"), func(confirmed bool) {
		if !confirmed {
			return
		}
		if err := application.alignExpectedEpisodes(localIndices, expectedIndex); err != nil {
			dialog.ShowError(err, application.window)
			return
		}
		application.setStatus(fmt.Sprintf("Aligned %d episode file(s).", len(localIndices)))
		application.refresh()
	}, application.window)
}

func (application *Application) showExpectedAlignment() {
	localIndices := application.alignmentSelection()
	if len(localIndices) == 0 {
		return
	}
	expected := make([]int, 0)
	for index, file := range application.files {
		if file.IsExpectedEpisode() {
			expected = append(expected, index)
		}
	}
	sort.Slice(expected, func(left, right int) bool {
		a, b := application.files[expected[left]].Candidate, application.files[expected[right]].Candidate
		if a.Title != b.Title {
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
	selected := -1
	preview := widget.NewLabel("Choose the first expected episode.")
	preview.Wrapping = fyne.TextWrapWord
	list := widget.NewList(
		func() int { return len(expected) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, object fyne.CanvasObject) {
			candidate := application.files[expected[id]].Candidate
			object.(*widget.Label).SetText(fmt.Sprintf("%s — S%02dE%02d — %s", candidate.Title, candidate.Season, candidate.Episode, candidate.EpisodeTitle))
		},
	)
	var alignmentDialog dialog.Dialog
	apply := widget.NewButtonWithIcon("Apply Alignment", theme.ConfirmIcon(), func() {
		if selected < 0 {
			return
		}
		if err := application.alignExpectedEpisodes(localIndices, expected[selected]); err != nil {
			preview.SetText(err.Error())
			return
		}
		alignmentDialog.Hide()
		application.setStatus(fmt.Sprintf("Aligned %d episode file(s).", len(localIndices)))
		application.refresh()
	})
	apply.Disable()
	list.OnSelected = func(id widget.ListItemID) {
		selected = id
		lines, err := application.expectedAlignmentPreview(localIndices, expected[id])
		if err != nil {
			preview.SetText(err.Error())
			apply.Disable()
			return
		}
		preview.SetText("Preview:\n" + strings.Join(lines, "\n"))
		apply.Enable()
	}
	content := container.NewBorder(preview, apply, nil, nil, list)
	content.Resize(fyne.NewSize(640, 420))
	alignmentDialog = dialog.NewCustom("Align selected episodes", "Cancel", content, application.window)
	alignmentDialog.Resize(fyne.NewSize(680, 500))
	alignmentDialog.Show()
}

func (application *Application) reviewExpectedPairing(index int) {
	if index < 0 || index >= len(application.files) {
		return
	}
	file := application.files[index]
	var expectedIndices []int
	var expectedLabels []string
	for expectedIndex, expected := range application.files {
		if expected.IsExpectedEpisode() {
			expectedIndices = append(expectedIndices, expectedIndex)
			expectedLabels = append(expectedLabels, fmt.Sprintf(
				"%s — S%02dE%02d — %s",
				expected.Candidate.Title,
				expected.Candidate.Season,
				expected.Candidate.Episode,
				expected.Candidate.EpisodeTitle,
			))
		}
	}
	expectedSelect := widget.NewSelect(expectedLabels, nil)
	if len(expectedLabels) > 0 {
		expectedSelect.SetSelectedIndex(0)
	}
	message := widget.NewLabel("Choose an expected episode to pair with this file.")
	var pairingDialog dialog.Dialog
	var pairButton *widget.Button
	pairButton = widget.NewButton("Pair", func() {
		selected := expectedSelect.SelectedIndex()
		if selected < 0 || selected >= len(expectedIndices) {
			message.SetText("Choose an expected episode first.")
			return
		}
		pairButton.Disable()
		message.SetText("Reading media metadata…")
		expectedIndex := expectedIndices[selected]
		go func() {
			err := application.pairExpected(index, expectedIndex)
			fyne.Do(func() {
				if err != nil {
					message.SetText(err.Error())
					pairButton.Enable()
					return
				}
				pairingDialog.Hide()
				application.clearSelection()
				application.setStatus("Expected episode paired.")
				application.refresh()
			})
		}()
	})
	setEnabled(pairButton, len(expectedLabels) > 0)
	removeButton := widget.NewButton("Remove Pairing", func() {
		if err := application.unpairExpected(index); err != nil {
			message.SetText(err.Error())
			return
		}
		pairingDialog.Hide()
		application.clearSelection()
		application.setStatus("Pairing removed.")
		application.refresh()
	})
	setEnabled(removeButton, file.IsEpisodePairing())
	content := container.NewVBox(
		message,
		widget.NewForm(widget.NewFormItem("Expected episode", expectedSelect)),
		container.NewCenter(container.NewHBox(pairButton, removeButton)),
	)
	pairingDialog = dialog.NewCustom("Expected Episode Pairing", "Cancel", content, application.window)
	pairingDialog.Resize(fyne.NewSize(650, 220))
	pairingDialog.Show()
}

func (application *Application) confirmRename() {
	if !application.canRename() {
		return
	}
	if application.renamer.HasPendingRecovery() {
		application.offerRecovery()
		return
	}
	if application.profileChanged() {
		return
	}
	count := application.renameCandidateCount()
	apply := func() { application.applyRename() }
	if application.settings.Load().ConfirmRename {
		dialog.ShowConfirm(
			"Rename files",
			fmt.Sprintf("Rename %d file(s)? Existing files will never be overwritten.", count),
			func(confirmed bool) {
				if confirmed {
					apply()
				}
			},
			application.window,
		)
		return
	}
	apply()
}

func (application *Application) applyRename() {
	operations := application.renameOperations()
	if len(operations) == 0 {
		application.setStatus("No selected files are ready to rename.")
		application.refresh()
		return
	}
	application.applyOperations(operations, renameWording)
}

// operationWording names a batch of file operations in the status line.
type operationWording struct{ progress, done, failed string }

var renameWording = operationWording{"Renaming files…", "Renamed", "Rename"}

// applyOperations renames or moves files, then writes their embedded metadata and
// sets their dates.
func (application *Application) applyOperations(operations []rename.Operation, wording operationWording) {
	pendingMetadata := application.metadataBeforeRename(operations)
	undated := application.addFileDates(operations)
	application.busy = true
	application.setStatus(wording.progress)
	application.updateButtons()
	application.tasks.Go(func() {
		err := application.renamer.Apply(operations)
		metadataFailures := map[string]error(nil)
		var writeErrors []error
		dated, datesErr := 0, error(nil)
		if err == nil {
			metadataFailures, writeErrors = applyEmbeddedMetadataAfterRename(
				application.metadataWriter.WriteInPlace,
				operations,
				pendingMetadata,
			)
			// Last, because writing metadata changes the modification time.
			if slices.ContainsFunc(operations, func(operation rename.Operation) bool {
				return !operation.Date.IsZero()
			}) {
				dated, datesErr = application.renamer.ApplyDates()
			}
		}
		fyne.Do(func() {
			application.busy = false
			defer application.runQueued()
			if err != nil {
				dialog.ShowError(err, application.window)
				for index := range application.files {
					// Expected episodes have no path, and every error contains "".
					if path := application.files[index].Path; path != "" && strings.Contains(err.Error(), path) {
						application.files[index].Status = media.Error
						application.files[index].Message = err.Error()
					}
				}
				application.setStatus(wording.failed + " failed; FileGot attempted to restore the original files.")
			} else {
				application.files = filesAfterSuccessfulRename(application.files, operations, metadataFailures)
				application.clearSelection()
				status := fmt.Sprintf("%s %d file(s). History can revert them.", wording.done, len(operations))
				if len(writeErrors) > 0 {
					status = fmt.Sprintf(
						"%s %d file(s); metadata writing had errors. Reverting from History does not remove metadata.",
						wording.done, len(operations),
					)
				} else if len(pendingMetadata) > 0 {
					status = fmt.Sprintf(
						"%s %d file(s) and wrote metadata. Reverting from History does not remove metadata.",
						wording.done, len(operations),
					)
				}
				status += dateSummary(dated, undated, datesErr)
				if failure := errors.Join(errors.Join(writeErrors...), datesErr); failure != nil {
					dialog.ShowError(failure, application.window)
				}
				application.setStatus(status)
			}
			application.refresh()
		})
	})
}

func applyEmbeddedMetadataAfterRename(
	write func(path string, values metadata.Values) error,
	operations []rename.Operation,
	pending map[string]metadata.Values,
) (map[string]error, []error) {
	failures := make(map[string]error)
	var writeErrors []error
	for _, operation := range operations {
		values, ok := pending[operation.From]
		if !ok {
			continue
		}
		if err := write(operation.To, values); err != nil {
			failures[operation.From] = err
			writeErrors = append(writeErrors, fmt.Errorf("%s: %w", operation.To, err))
		}
	}
	return failures, writeErrors
}

func (application *Application) renameOperations() []rename.Operation {
	operations := make([]rename.Operation, 0, len(application.files))
	for index, file := range application.files {
		if len(application.selectedRows) > 0 && !application.selectedRows[index] {
			continue
		}
		if file.Path == "" || file.Status != media.Ready || unchanged(file) {
			continue
		}
		operations = append(operations, rename.Operation{
			From: file.Path, To: matcher.Destination(file),
			Provider: file.Candidate.Provider.Key(), ProviderID: file.Candidate.ID,
		})
	}
	return operations
}

// addFileDates dates the operations when that is enabled, and returns how many
// have no usable date and so keep their timestamps.
func (application *Application) addFileDates(operations []rename.Operation) int {
	options := application.settings.Load()
	if !options.SetFileDates {
		return 0
	}
	undated := 0
	for index := range operations {
		var date time.Time
		for _, file := range application.files {
			if pathKey(file.Path) == pathKey(operations[index].From) {
				date = fileDate(file.Candidate)
				break
			}
		}
		if date.IsZero() {
			undated++
			continue
		}
		operations[index].Date = date
		operations[index].SetCreation = options.SetCreationDate
	}
	return undated
}

// fileDate is the air date of an episode or the release date of a movie, and
// zero without a full valid one. It is taken at local noon, so that the day
// stays the same in nearby time zones.
func fileDate(candidate media.Candidate) time.Time {
	value := candidate.ReleaseDate
	if candidate.Kind == media.Episode {
		value = candidate.AirDate
	}
	day, err := time.Parse(time.DateOnly, value)
	// Placeholder years such as 0001 do not fit in a file timestamp.
	if err != nil || day.Year() < 1800 || day.Year() > 2200 {
		return time.Time{}
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, time.Local)
}

func dateSummary(dated, undated int, failure error) string {
	summary := ""
	if dated > 0 {
		summary += fmt.Sprintf(" Set the date of %d file(s).", dated)
	}
	if undated > 0 {
		summary += fmt.Sprintf(" Skipped %d without a usable date.", undated)
	}
	if failure != nil {
		summary += " Some file dates could not be set."
	}
	return summary
}

func (application *Application) metadataBeforeRename(operations []rename.Operation) map[string]metadata.Values {
	options := settings.Defaults()
	if application.settings != nil {
		options = application.settings.Load()
	}
	if !options.WriteEmbeddedMetadata {
		return nil
	}
	fields := application.embeddedMetadataFields()
	pending := make(map[string]metadata.Values)
	for _, operation := range operations {
		if !metadata.Supported(operation.From) {
			continue
		}
		for _, file := range application.files {
			if pathKey(file.Path) != pathKey(operation.From) {
				continue
			}
			pending[operation.From] = embeddedMetadata(file, fields)
			break
		}
	}
	return pending
}

func embeddedMetadata(file media.File, fields metadata.WriteFields) metadata.Values {
	candidate := file.Candidate
	values := metadata.Values{
		Title: candidate.Title, OriginalTitle: candidate.OriginalTitle,
		Date: embeddedMetadataDate(candidate), TMDBID: candidate.ID, Overview: candidate.Overview,
		Genre: candidate.Genre, LawRating: candidate.LawRating,
		Directors: append([]string(nil), candidate.Directors...),
		Writers:   append([]string(nil), candidate.Writers...),
		Actors:    append([]string(nil), candidate.Actors...),
	}
	if candidate.Kind == media.Episode {
		values.Title = candidate.EpisodeTitle
		values.OriginalTitle = candidate.OriginalEpisodeTitle
		values.Series = candidate.Title
		values.Season = candidate.Season
		values.Episode = candidate.Episode
		values.TMDBID = candidate.EpisodeTMDBID
		values.IsEpisode = true
	}
	if candidate.Provider != media.ProviderTMDB {
		// Only TMDB matches have these, so old ones describe another match.
		values.Cleared = metadata.WriteFields{
			OriginalTitle: true, LawRating: true, Directors: true, Writers: true, Actors: true, TMDBID: true,
		}
	}
	return values.Filtered(fields)
}

func embeddedMetadataDate(candidate media.Candidate) string {
	if candidate.Kind == media.Episode {
		if candidate.AirDate != "" {
			return candidate.AirDate
		}
		if candidate.SeriesYear != 0 {
			return strconv.Itoa(candidate.SeriesYear)
		}
		if candidate.Year != 0 {
			return strconv.Itoa(candidate.Year)
		}
		return ""
	}
	if candidate.ReleaseDate != "" {
		return candidate.ReleaseDate
	}
	if candidate.Year != 0 {
		return strconv.Itoa(candidate.Year)
	}
	return ""
}

func (application *Application) embeddedMetadataFields() metadata.WriteFields {
	if application.settings == nil {
		return metadata.AllWriteFields()
	}
	return application.settings.Load().EmbeddedMetadataFields
}

func (application *Application) markMetadataPending(files []media.File) {
	if !application.writeEmbeddedMetadataEnabled() {
		for index := range files {
			files[index].MetadataPending = false
		}
		return
	}
	for index := range files {
		file := &files[index]
		if file.Path == "" || file.Status != media.Ready || !metadata.Supported(file.Path) {
			continue
		}
		differs, err := application.metadataWriter.Differs(
			file.Path, embeddedMetadata(*file, application.embeddedMetadataFields()),
		)
		file.MetadataPending = differs || err != nil
	}
}

func (application *Application) metadataFiles() []media.File {
	var files []media.File
	for index, file := range application.files {
		if len(application.selectedRows) > 0 && !application.selectedRows[index] {
			continue
		}
		if file.Path == "" || file.Status != media.Ready || file.Candidate.ID == 0 || !metadata.Supported(file.Path) {
			continue
		}
		files = append(files, file)
	}
	return files
}

func (application *Application) writeMetadata() {
	files := application.metadataFiles()
	if application.busy || len(files) == 0 || application.profileChanged() {
		return
	}
	fields := application.embeddedMetadataFields()
	application.busy = true
	application.setStatus("Writing embedded metadata…")
	application.updateButtons()
	go func() {
		var writeErrors []error
		written := make(map[string]bool, len(files))
		failed := make(map[string]error, len(files))
		for _, file := range files {
			values := embeddedMetadata(file, fields)
			if err := application.metadataWriter.WriteInPlace(file.Path, values); err != nil {
				writeErrors = append(writeErrors, fmt.Errorf("%s: %w", file.Path, err))
				failed[pathKey(file.Path)] = err
			} else {
				written[pathKey(file.Path)] = true
			}
		}
		err := errors.Join(writeErrors...)
		fyne.Do(func() {
			application.busy = false
			defer application.runQueued()
			if err != nil {
				dialog.ShowError(err, application.window)
				application.setStatus("Metadata writing completed with errors.")
			} else {
				application.setStatus(fmt.Sprintf("Wrote metadata to %d file(s).", len(written)))
			}
			applyMetadataWriteResults(application.files, written, failed)
			application.refresh()
		})
	}()
}

func applyMetadataWriteResults(files []media.File, written map[string]bool, failed map[string]error) {
	for index := range files {
		key := pathKey(files[index].Path)
		if written[key] {
			files[index].MetadataPending = false
			if isMetadataWriteFailure(files[index]) {
				files[index].Message = ""
			}
			continue
		}
		if failure, ok := failed[key]; ok {
			files[index].Message = fmt.Sprintf("%s: %v", metadataWriteFailedPrefix, failure)
			files[index].MetadataPending = true
		}
	}
}

func remainingAfterRename(files []media.File, operations []rename.Operation) []media.File {
	return filesAfterSuccessfulRename(files, operations, nil)
}

func filesAfterSuccessfulRename(
	files []media.File,
	operations []rename.Operation,
	metadataFailures map[string]error,
) []media.File {
	renamedTo := make(map[string]string, len(operations))
	for _, operation := range operations {
		renamedTo[operation.From] = operation.To
	}
	remaining := make([]media.File, 0, len(files))
	for _, file := range files {
		destination, renamed := renamedTo[file.Path]
		if !renamed {
			remaining = append(remaining, file)
			continue
		}
		failure, failed := metadataFailures[file.Path]
		if !failed {
			continue
		}
		file.Path = destination
		if file.IsEpisodePairing() {
			file.PairedFrom = media.Parse(destination)
		}
		file.Proposed = filepath.Base(destination)
		file.Status = media.Ready
		file.Message = fmt.Sprintf("%s: %v", metadataWriteFailedPrefix, failure)
		file.MetadataPending = true
		remaining = append(remaining, file)
	}
	return remaining
}

func (application *Application) refreshProposedNames() error {
	files := append([]media.File(nil), application.files...)
	options := application.settings.Load()
	for index, file := range files {
		if !file.Imported && !renamable(file) {
			continue
		}
		template := namingTemplate(options, file.Candidate.Kind)
		if file.Path != "" && options.NamingMode == settings.NamingAdvanced &&
			media.AdvancedTemplateUsesTechnicalMetadata(template) {
			technical, err := mediainfo.Probe(context.Background(), options.MediaInfoExecutable, file.Path)
			if err != nil {
				files[index].Status = media.Error
				files[index].Message = err.Error()
				files[index].Proposed = ""
				continue
			}
			files[index].Technical = technical
		}
		var proposed string
		var err error
		if file.Path == "" {
			proposed, err = expectedName(file.Candidate, options)
		} else {
			proposed, err = options.FormatNameWithMetadata(file.Path, file.Candidate, files[index].Technical)
		}
		if err != nil {
			files[index].Status = media.Error
			files[index].Message = err.Error()
			files[index].Proposed = ""
			continue
		}
		files[index].Proposed = proposed
		if file.Path == "" {
			files[index].Status = media.Expected
			files[index].Message = "waiting for a local file"
			continue
		}
		files[index].Status = media.Ready
		if !isMetadataWriteFailure(file) {
			files[index].Message = ""
		}
	}
	application.markMetadataPending(files)
	application.files = files
	return nil
}

// renamable reports whether file has a match to name it after, even if that
// failed before.
func renamable(file media.File) bool {
	return file.Path != "" && file.Candidate.ID != 0 &&
		(file.Status == media.Ready || file.Status == media.Error)
}

func namingTemplate(options settings.Settings, kind media.Kind) string {
	if kind == media.Episode {
		return options.EpisodeTemplate
	}
	return options.MovieTemplate
}

func (application *Application) canRename() bool {
	if application.busy {
		return false
	}
	return application.renameCandidateCount() > 0 || application.profileOutdated()
}

func (application *Application) renameCandidateCount() int {
	count := 0
	for index, file := range application.files {
		if len(application.selectedRows) > 0 && !application.selectedRows[index] {
			continue
		}
		if file.Path != "" && file.Status == media.Ready && !unchanged(file) {
			count++
		}
	}
	return count
}

func (application *Application) refresh() {
	application.table.refreshRows()
	application.updateFileArea()
	application.updateDetails()
	application.updateButtons()
}

func (application *Application) updateButtons() {
	setEnabled(application.importShowButton, !application.busy)
	setEnabled(application.removeButton, application.canRemove())
	setEnabled(application.clearButton, !application.busy && len(application.files) > 0)
	setEnabled(application.reviewButton, application.canReview())
	setEnabled(application.alignButton, application.canAlignExpectedEpisodes())
	setEnabled(application.mediaDetailsButton, application.canShowMediaDetails())
	setEnabled(application.renameButton, application.canRename())
	setEnabled(application.organizeButton, application.canOrganize())
	setEnabled(application.metadataButton, !application.busy && len(application.metadataFiles()) > 0)
	setEnabled(application.historyButton, !application.busy)

	if application.busy && application.cancel != nil {
		application.matchButton.SetText("Cancel")
		application.matchButton.Enable()
	} else {
		application.matchButton.SetText("Match")
		setEnabled(application.matchButton, !application.busy && len(application.files) > 0)
	}
}

func (application *Application) canShowMediaDetails() bool {
	return !application.busy && application.selected >= 0 && application.selected < len(application.files) &&
		application.files[application.selected].Path != ""
}

func (application *Application) showMediaDetails() {
	if !application.canShowMediaDetails() {
		return
	}
	index := application.selected
	path := application.files[index].Path
	options := application.settings.Load()
	ctx, cancel := context.WithCancel(context.Background())
	application.cancel = cancel
	application.busy = true
	application.setStatus("Reading MediaInfo…")
	application.updateButtons()
	go func() {
		technical, err := mediainfo.Probe(ctx, options.MediaInfoExecutable, path)
		fyne.Do(func() {
			application.busy = false
			defer application.runQueued()
			application.cancel = nil
			application.updateButtons()
			if err != nil {
				application.setStatus("MediaInfo failed.")
				dialog.ShowError(err, application.window)
				return
			}
			if index < len(application.files) && application.files[index].Path == path {
				application.files[index].Technical = technical
			}
			application.setStatus("MediaInfo loaded.")
			text := widget.NewMultiLineEntry()
			text.SetText(formatTechnicalDetails(technical))
			text.Disable()
			text.Wrapping = fyne.TextWrapOff
			content := container.NewScroll(text)
			content.SetMinSize(fyne.NewSize(760, 500))
			dialog.ShowCustom("Media Details", "Close", content, application.window)
		})
	}()
}

func formatTechnicalDetails(technical mediainfo.Metadata) string {
	var output strings.Builder
	writeMap := func(name string, values map[string]string) {
		if len(values) == 0 {
			return
		}
		output.WriteString(name)
		output.WriteByte('\n')
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(&output, "%s: %s\n", key, values[key])
		}
		output.WriteByte('\n')
	}
	writeMap("Bindings", technical.Bindings)
	writeMap("Media", technical.Media)
	for index, values := range technical.Video {
		writeMap(fmt.Sprintf("Video %d", index), values)
	}
	for index, values := range technical.Audio {
		writeMap(fmt.Sprintf("Audio %d", index), values)
	}
	for index, values := range technical.Text {
		writeMap(fmt.Sprintf("Text %d", index), values)
	}
	writeMap("Chapters", technical.Chapters)
	writeMap("Image", technical.Image)
	writeMap("Menu", technical.Menu)
	return strings.TrimSpace(output.String())
}

func (application *Application) canReview() bool {
	return !application.busy && len(application.selectedRows) == 1 &&
		application.selected >= 0 && application.selected < len(application.files) &&
		application.files[application.selected].Path != "" &&
		application.files[application.selected].Status != media.Unsupported
}

func (application *Application) canRemove() bool {
	return !application.busy && application.selected >= 0 && application.selected < len(application.files)
}

func (application *Application) contextActions() (rename, organize, metadata, review, remove *fyne.MenuItem) {
	renameItem := fyne.NewMenuItem("Rename", application.confirmRename)
	renameItem.Disabled = !application.canRename()
	organizeItem := fyne.NewMenuItem("Organize", application.confirmOrganize)
	organizeItem.Disabled = !application.canOrganize()
	metadataItem := fyne.NewMenuItem("Write Metadata", application.writeMetadata)
	metadataItem.Disabled = application.busy || len(application.metadataFiles()) == 0
	reviewItem := fyne.NewMenuItem("Review", application.reviewSelected)
	reviewItem.Disabled = !application.canReview()
	removeItem := fyne.NewMenuItem("Remove", application.removeSelected)
	removeItem.Disabled = !application.canRemove()
	return renameItem, organizeItem, metadataItem, reviewItem, removeItem
}

func (application *Application) updateFileArea() {
	if len(application.files) == 0 {
		application.table.Hide()
		application.empty.Show()
		return
	}
	application.empty.Hide()
	application.table.Show()
}

func (application *Application) updateDetails() {
	if application.selected < 0 || application.selected >= len(application.files) {
		application.details.Hide()
		application.window.Content().Refresh()
		return
	}
	file := application.files[application.selected]
	details := file.Path
	if details == "" {
		details = fmt.Sprintf(
			"%s S%02dE%02d",
			file.Candidate.Title,
			file.Candidate.Season,
			file.Candidate.Episode,
		)
	}
	details += " — " + application.statusText(file)
	if tip := application.statusTip(file); tip != "" {
		details += " — " + tip
	} else if file.Message != "" {
		details += " — " + file.Message
	}
	application.details.SetText(details)
	application.details.Show()
	application.window.Content().Refresh()
}

func (application *Application) setStatus(value string) {
	application.status.SetText(value)
}

func setEnabled(button *widget.Button, enabled bool) {
	if enabled {
		button.Enable()
	} else {
		button.Disable()
	}
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func matchSummary(files []media.File) string {
	counts := make(map[media.Status]int)
	for _, file := range files {
		if unchanged(file) {
			if file.MetadataPending {
				counts[media.Ready]++
			}
			continue
		}
		counts[file.Status]++
	}
	return fmt.Sprintf(
		"Matching complete: %d ready, %d need review, %d unmatched, %d errors.",
		counts[media.Ready], counts[media.Review], counts[media.Unmatched], counts[media.Error]+counts[media.Unsupported],
	)
}

func unchanged(file media.File) bool {
	return file.Status == media.Ready && filepath.Base(file.Path) == file.Proposed
}

func rowStatus(file media.File) media.Status {
	if unchanged(file) && file.MetadataPending {
		return media.Metadata
	}
	if unchanged(file) {
		return media.SameName
	}
	return file.Status
}

func sortMatchedFiles(files []media.File) {
	sort.SliceStable(files, func(left, right int) bool {
		return matchedFileRank(files[left]) < matchedFileRank(files[right])
	})
}

func matchedFileRank(file media.File) int {
	if unchanged(file) && !file.MetadataPending {
		return 3
	}
	switch file.Status {
	case media.Unmatched:
		return 0
	case media.Review:
		return 1
	case media.Ready:
		return 2
	default:
		return 4
	}
}

func reviewParsed(kind, query, year, season, episode string) (media.Parsed, error) {
	parsed := media.Parsed{Kind: media.Movie, Query: strings.TrimSpace(query)}
	if parsed.Query == "" {
		return parsed, fmt.Errorf("search text is required")
	}
	if kind == "TV episode" {
		parsed.Kind = media.Episode
	}
	var err error
	if parsed.Year, err = parseOptionalNumber("year", year); err != nil {
		return parsed, err
	}
	if parsed.Kind == media.Episode {
		if parsed.Season, err = parseRequiredNumber("season", season); err != nil {
			return parsed, err
		}
		if parsed.Episode, err = parseRequiredNumber("episode", episode); err != nil {
			return parsed, err
		}
	}
	return parsed, nil
}

func manualSearchParsed(
	title, year, kind, season, episode, id string,
	original media.Parsed,
) (media.Parsed, int, error) {
	parsed := media.Parsed{Query: strings.TrimSpace(title)}
	var err error
	switch kind {
	case "Movie":
		parsed.Kind = media.Movie
	case "TV series":
		if parsed, err = withEpisodeNumbers(original, season, episode); err != nil {
			return parsed, 0, err
		}
		parsed.Query, parsed.Year = strings.TrimSpace(title), 0
	default:
		return parsed, 0, fmt.Errorf("type is required")
	}
	tmdbID := 0
	if strings.TrimSpace(id) != "" {
		if tmdbID, err = parseRequiredNumber("ID", id); err != nil || tmdbID == 0 {
			return parsed, 0, fmt.Errorf("the ID must be a positive number")
		}
		return parsed, tmdbID, nil
	}
	if parsed.Query == "" {
		return parsed, 0, fmt.Errorf("title is required")
	}
	if parsed.Year, err = parseOptionalNumber("year", year); err != nil {
		return parsed, 0, err
	}
	return parsed, 0, nil
}

// withEpisodeNumbers returns original as an episode with the entered numbers.
// Blank numbers keep a show-wide episode number, which Resolve converts.
func withEpisodeNumbers(original media.Parsed, season, episode string) (media.Parsed, error) {
	parsed := original
	parsed.Kind = media.Episode
	if original.ShowEpisode > 0 && strings.TrimSpace(season+episode) == "" {
		return parsed, nil
	}
	var err error
	if parsed.Season, err = parseRequiredNumber("season", season); err != nil {
		return parsed, err
	}
	parsed.ShowEpisode = 0
	if len(original.Episodes) > 0 && strings.TrimSpace(episode) == episodeNumbers(original) {
		return parsed, nil
	}
	if parsed.Episode, err = parseRequiredNumber("episode", episode); err != nil || parsed.Episode == 0 {
		return parsed, fmt.Errorf("episode must be a positive number")
	}
	parsed.Episodes, parsed.MultiEpisode = nil, false
	return parsed, nil
}

// episodeNumbers formats the episodes of a file, such as "3" or "1+2".
func episodeNumbers(parsed media.Parsed) string {
	if len(parsed.Episodes) == 0 {
		return optionalNumber(parsed.Episode)
	}
	numbers := make([]string, len(parsed.Episodes))
	for index, number := range parsed.Episodes {
		numbers[index] = strconv.Itoa(number)
	}
	return strings.Join(numbers, "+")
}

func reviewCandidates(candidates []media.Candidate) []media.Candidate {
	limit := len(candidates)
	if limit > 10 && candidates[0].Kind == media.Episode {
		limit = 10
	}
	return append([]media.Candidate(nil), candidates[:limit]...)
}

func truncate(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

func parseOptionalNumber(name, value string) (int, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	return parseRequiredNumber(name, value)
}

func parseRequiredNumber(name, value string) (int, error) {
	number, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || number < 0 {
		return 0, fmt.Errorf("%s must be a non-negative number", name)
	}
	return number, nil
}

func optionalNumber(value int) string {
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value)
}

func optionalDateYear(value string) string {
	year := dateYear(value)
	if year == 0 {
		return "unknown year"
	}
	return strconv.Itoa(year)
}

func statusRowColor(status media.Status, background color.Color) color.Color {
	dark := isDarkColor(background)
	switch status {
	case media.Expected:
		if dark {
			return color.NRGBA{R: 0x24, G: 0x34, B: 0x48, A: 0xff}
		}
		return color.NRGBA{R: 0xe8, G: 0xf1, B: 0xfc, A: 0xff}
	case media.Ready:
		if dark {
			return color.NRGBA{R: 0x17, G: 0x3c, B: 0x2b, A: 0xff}
		}
		return color.NRGBA{R: 0xe9, G: 0xf7, B: 0xef, A: 0xff}
	case media.Metadata:
		if dark {
			return color.NRGBA{R: 0x24, G: 0x31, B: 0x4f, A: 0xff}
		}
		return color.NRGBA{R: 0xe8, G: 0xed, B: 0xff, A: 0xff}
	case media.Review, media.Unmatched:
		if dark {
			return color.NRGBA{R: 0x47, G: 0x38, B: 0x17, A: 0xff}
		}
		return color.NRGBA{R: 0xff, G: 0xf4, B: 0xd6, A: 0xff}
	case media.Conflict, media.Error:
		if dark {
			return color.NRGBA{R: 0x48, G: 0x24, B: 0x24, A: 0xff}
		}
		return color.NRGBA{R: 0xfc, G: 0xe8, B: 0xe6, A: 0xff}
	case media.Unsupported, media.SameName:
		if dark {
			return color.NRGBA{R: 0x2d, G: 0x30, B: 0x35, A: 0xff}
		}
		return color.NRGBA{R: 0xef, G: 0xf1, B: 0xf3, A: 0xff}
	default:
		return color.Transparent
	}
}

func isDarkColor(value color.Color) bool {
	red, green, blue, _ := value.RGBA()
	return (red*299+green*587+blue*114)/1000 < 0x8000
}

type fileTable struct {
	widget.Table
	modifiers    fyne.KeyModifier
	contextClick bool
	dragPosition fyne.Position
	dragging     bool
	drewRow      bool
	onDrop       func(int)
	menu         func() (rename, organize, metadata, review, remove *fyne.MenuItem)
}

func newFileTable(
	length func() (int, int),
	create func() fyne.CanvasObject,
	update func(widget.TableCellID, fyne.CanvasObject),
) *fileTable {
	table := &fileTable{}
	table.Length = length
	table.CreateCell = create
	table.UpdateCell = update
	table.ExtendBaseWidget(table)
	return table
}

// refreshRows redraws the table and brings the rows back into view when the list
// shrank above the scroll position. Fyne keeps the old offset in that case, so the
// remaining rows, and any added later, would stay hidden until the user interacts.
func (table *fileTable) refreshRows() {
	table.drewRow = false
	table.Refresh()
	// A minimized window has no room for rows; keep its scroll position.
	if table.drewRow || table.Size().Height < table.MinSize().Height {
		return
	}
	rows, _ := table.Length()
	table.ScrollToTop()
	table.ScrollTo(widget.TableCellID{Row: rows - 1})
}

func (table *fileTable) Tapped(event *fyne.PointEvent) {
	table.modifiers = 0
	defer func() { table.modifiers = 0 }()
	if driver, ok := fyne.CurrentApp().Driver().(desktop.Driver); ok {
		table.modifiers = driver.CurrentKeyModifiers()
	}
	if table.modifiers&(fyne.KeyModifierShortcutDefault|fyne.KeyModifierShift) != 0 {
		table.Table.UnselectAll()
	}
	table.Table.Tapped(event)
}

func (table *fileTable) TypedKey(event *fyne.KeyEvent) {
	table.modifiers = 0
	table.Table.TypedKey(event)
}

func (table *fileTable) Dragged(event *fyne.DragEvent) {
	table.dragging = true
	table.dragPosition = event.Position
}

func (table *fileTable) DragEnd() {
	if !table.dragging || table.onDrop == nil {
		table.dragging = false
		return
	}
	table.dragging = false
	table.contextClick = true
	original := table.OnSelected
	table.OnSelected = func(id widget.TableCellID) {
		table.OnSelected = original
		table.contextClick = false
		table.Unselect(id)
		table.onDrop(id.Row - 1)
	}
	table.Table.Tapped(&fyne.PointEvent{Position: table.dragPosition, AbsolutePosition: table.dragPosition})
	if table.contextClick {
		table.OnSelected = original
		table.contextClick = false
	}
}

func (table *fileTable) TappedSecondary(event *fyne.PointEvent) {
	table.contextClick = true
	table.modifiers = 0
	table.Table.Tapped(event)
	table.contextClick = false
	if table.menu == nil {
		return
	}
	renameItem, organizeItem, metadataItem, reviewItem, removeItem := table.menu()
	widget.ShowPopUpMenuAtPosition(
		fyne.NewMenu("", renameItem, organizeItem, metadataItem, reviewItem, fyne.NewMenuItemSeparator(), removeItem),
		fyne.CurrentApp().Driver().CanvasForObject(table),
		event.AbsolutePosition,
	)
}

type fileTableLayout struct {
	table *fileTable
}

func (layout *fileTableLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	statusWidth := fileStatusColumnWidth()
	separators := theme.Padding() * 2
	filenameWidth := max((size.Width-statusWidth-separators)/2, 220)
	layout.table.SetColumnWidth(0, filenameWidth)
	layout.table.SetColumnWidth(1, statusWidth)
	layout.table.SetColumnWidth(2, filenameWidth)
	objects[0].Resize(size)
}

func (layout *fileTableLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(440+fileStatusColumnWidth()+theme.Padding()*2, 220)
}

func fileStatusColumnWidth() float32 {
	status := widget.NewLabel(metadataWriteFailedStatus)
	status.SizeName = theme.SizeNameCaptionText
	header := widget.NewLabelWithStyle("Status", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	header.SizeName = theme.SizeNameCaptionText
	return max(status.MinSize().Width, header.MinSize().Width) + theme.Padding()*2
}

type tipLabel struct {
	widget.Label
	tip   string
	popup *widget.PopUp
}

func newTipLabel() *tipLabel {
	label := &tipLabel{}
	label.ExtendBaseWidget(label)
	return label
}

func (label *tipLabel) SetTip(tip string) {
	if tip != label.tip {
		label.MouseOut()
	}
	label.tip = tip
}

func (label *tipLabel) MouseIn(event *desktop.MouseEvent) {
	if label.tip == "" {
		return
	}
	canvas := fyne.CurrentApp().Driver().CanvasForObject(label)
	if canvas == nil {
		return
	}
	label.MouseOut()
	content := widget.NewLabel(label.tip)
	content.Wrapping = fyne.TextWrapWord
	label.popup = widget.NewPopUp(content, canvas)
	label.popup.ShowAtPosition(event.AbsolutePosition.Add(fyne.NewPos(12, 12)))
}

func (label *tipLabel) MouseMoved(*desktop.MouseEvent) {}

func (label *tipLabel) MouseOut() {
	if label.popup == nil {
		return
	}
	label.popup.Hide()
	label.popup = nil
}
