package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/TheGeeKing/FileGot/internal/matcher"
	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func TestMainWindowPresentation(t *testing.T) {
	application := newTestApplication(t)

	prompt := findLabelWithText(application.window.Content(), "Drop video files or a folder here")
	if prompt == nil || !application.empty.Visible() || application.table.Visible() {
		t.Fatal("empty window should show the drop prompt instead of the table")
	}
	application.files = []media.File{
		{
			Path:     `C:\media\a filename long enough to require truncation.mkv`,
			Status:   media.Ready,
			Proposed: "Matched name.mkv",
		},
		{
			Path:    `C:\media\review.mkv`,
			Status:  media.Review,
			Message: "choose a TMDB match",
		},
		{Path: `C:\media\error.mkv`, Status: media.Error},
		{Path: `C:\media\unsupported.txt`, Status: media.Unsupported},
	}
	application.refresh()
	if application.empty.Visible() || !application.table.Visible() {
		t.Fatal("file table should replace the empty prompt after files are added")
	}

	application.window.Show()
	t.Cleanup(application.window.Close)
	application.window.Content().Resize(fyne.NewSize(700, 400))
	canvas.Refresh(application.window.Content())
	application.table.Resize(fyne.NewSize(700, 300))
	application.table.Refresh()
	application.table.Select(widget.TableCellID{Row: 2, Col: 0})
	wantDetails := `C:\media\review.mkv — review — choose a TMDB match`
	if findLabelWithText(application.window.Content(), wantDetails) == nil {
		t.Fatalf("selected row details not shown; want %q", wantDetails)
	}
	canvas.Refresh(application.window.Content())
	if application.details.Position().Y+application.details.MinSize().Height > application.status.Position().Y {
		t.Fatal("selected row details should not overlap the global status line")
	}
}

func TestMediaDetailsRequireSelectedLocalFile(t *testing.T) {
	application := newTestApplication(t)
	if application.mediaDetailsButton == nil || !application.mediaDetailsButton.Disabled() {
		t.Fatal("media details should be disabled without a selected local file")
	}

	application.files = []media.File{{Path: "movie.mkv", Status: media.Review}}
	application.selected = 0
	application.selectedRows[0] = true
	application.updateButtons()
	if application.mediaDetailsButton.Disabled() {
		t.Fatal("media details should be enabled for a selected local file")
	}
}

func TestTableColumnsSort(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{Path: "zeta.mkv", Status: media.Review, Proposed: "beta.mkv"},
		{Path: "Alpha.mkv", Status: media.Ready, Proposed: "zeta.mkv"},
		{Path: "middle.mkv", Status: media.Error, Proposed: "alpha.mkv"},
	}

	application.table.Select(widget.TableCellID{Row: 0, Col: 0})
	if got := []string{
		filepath.Base(application.files[0].Path),
		filepath.Base(application.files[1].Path),
		filepath.Base(application.files[2].Path),
	}; !slices.Equal(got, []string{"Alpha.mkv", "middle.mkv", "zeta.mkv"}) {
		t.Fatalf("original file ascending = %v", got)
	}
	header := application.table.CreateCell()
	application.table.UpdateCell(widget.TableCellID{Row: 0, Col: 0}, header)
	_, label := fileCellParts(header)
	if label.Text != "Original File ▲" {
		t.Fatalf("ascending header = %q", label.Text)
	}

	application.table.Select(widget.TableCellID{Row: 0, Col: 0})
	if got := filepath.Base(application.files[0].Path); got != "zeta.mkv" {
		t.Fatalf("original file descending starts with %q", got)
	}
	application.table.UpdateCell(widget.TableCellID{Row: 0, Col: 0}, header)
	if label.Text != "Original File ▼" {
		t.Fatalf("descending header = %q", label.Text)
	}

	application.table.Select(widget.TableCellID{Row: 0, Col: 1})
	if got := []media.Status{
		application.files[0].Status,
		application.files[1].Status,
		application.files[2].Status,
	}; !slices.Equal(got, []media.Status{media.Error, media.Ready, media.Review}) {
		t.Fatalf("status ascending = %v", got)
	}

	application.table.Select(widget.TableCellID{Row: 0, Col: 2})
	if got := []string{
		application.files[0].Proposed,
		application.files[1].Proposed,
		application.files[2].Proposed,
	}; !slices.Equal(got, []string{"alpha.mkv", "beta.mkv", "zeta.mkv"}) {
		t.Fatalf("proposed name ascending = %v", got)
	}
}

func TestSortMatchedFilesByStatus(t *testing.T) {
	files := []media.File{
		{Path: "same.mkv", Status: media.Ready, Proposed: "same.mkv"},
		{Path: "ready.mkv", Status: media.Ready, Proposed: "renamed.mkv"},
		{Path: "review.mkv", Status: media.Review},
		{Path: "unmatched.mkv", Status: media.Unmatched},
	}

	sortMatchedFiles(files)
	got := []string{files[0].Path, files[1].Path, files[2].Path, files[3].Path}
	if !slices.Equal(got, []string{"unmatched.mkv", "review.mkv", "ready.mkv", "same.mkv"}) {
		t.Fatalf("matched file order = %v", got)
	}
}

func TestFileSelectionTransitions(t *testing.T) {
	application := &Application{selected: -1, selectionAnchor: -1}

	application.selectRow(1, 0)
	application.selectRow(3, fyne.KeyModifierControl)
	if got := application.selectedIndices(); !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("Ctrl-click selection = %v, want [1 3]", got)
	}

	application.selectRow(1, fyne.KeyModifierControl)
	if got := application.selectedIndices(); !slices.Equal(got, []int{3}) {
		t.Fatalf("Ctrl-click deselection = %v, want [3]", got)
	}

	application.selectRow(0, 0)
	application.selectRow(3, fyne.KeyModifierShift)
	if got := application.selectedIndices(); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Fatalf("Shift-click selection = %v, want [0 1 2 3]", got)
	}

	application.selectRow(2, 0)
	if got := application.selectedIndices(); !slices.Equal(got, []int{2}) {
		t.Fatalf("plain-click selection = %v, want [2]", got)
	}
	application.selectRow(0, fyne.KeyModifierControl)
	application.selectRow(3, fyne.KeyModifierShift)
	if got := application.selectedIndices(); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Fatalf("Shift-click after anchor change = %v, want [0 1 2 3]", got)
	}
}

func TestContextActionsFollowSelection(t *testing.T) {
	application := &Application{
		files: []media.File{
			{Path: filepath.Join("media", "old.mkv"), Status: media.Ready, Proposed: "new.mkv", Candidate: media.Candidate{ID: 1}},
			{Path: filepath.Join("media", "review.mkv"), Status: media.Review},
		},
		selected:        0,
		selectionAnchor: 0,
		selectedRows:    map[int]bool{0: true},
	}

	renameItem, _, metadataItem, reviewItem, removeItem := application.contextActions()
	if renameItem.Disabled || metadataItem.Disabled || reviewItem.Disabled || removeItem.Disabled {
		t.Fatal("single ready row should expose Rename, Write Metadata, Review, and Remove")
	}

	application.selectRow(1, fyne.KeyModifierControl)
	renameItem, _, metadataItem, reviewItem, removeItem = application.contextActions()
	if renameItem.Disabled {
		t.Fatal("selection containing a ready row should expose Rename")
	}
	if !reviewItem.Disabled {
		t.Fatal("Review should be unavailable for multiple rows")
	}
	if metadataItem.Disabled {
		t.Fatal("Write Metadata should be available for the ready row")
	}
	if removeItem.Disabled {
		t.Fatal("Remove should be available for multiple rows")
	}
	if operations := application.renameOperations(); len(operations) != 1 ||
		operations[0].From != application.files[0].Path {
		t.Fatalf("batch rename operations = %#v, want only selected ready rows", operations)
	}
	if remaining := remainingAfterRename(application.files, application.renameOperations()); len(remaining) != 1 ||
		remaining[0].Path != application.files[1].Path {
		t.Fatalf("remaining rows = %#v, want the unrenamed selection retained", remaining)
	}
}

func TestRowsStayVisibleWhenScrolledListShrinks(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		remaining int
		added     int
		wantRows  []int
	}{
		{name: "all files renamed before a new drop", added: 3, wantRows: []int{1, 2, 3}},
		{name: "some files remain", remaining: 30, wantRows: []int{25, 30}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application := newTestApplication(t)
			application.window.Resize(fyne.NewSize(1100, 650))
			files := func(prefix string, count int) []media.File {
				result := make([]media.File, count)
				for index := range result {
					result[index].Path = fmt.Sprintf("%s%d.mkv", prefix, index)
				}
				return result
			}
			application.files = files("old", 100)
			application.refresh()
			application.table.ScrollTo(widget.TableCellID{Row: 100})

			application.files = application.files[:testCase.remaining]
			application.refresh()

			drawn := make(map[int]bool)
			update := application.table.UpdateCell
			application.table.UpdateCell = func(id widget.TableCellID, object fyne.CanvasObject) {
				drawn[id.Row] = true
				update(id, object)
			}
			application.files = append(application.files, files("new", testCase.added)...)
			application.refresh()

			for _, row := range testCase.wantRows {
				if !drawn[row] {
					t.Fatalf("drawn rows = %v, want them to include %v", drawn, testCase.wantRows)
				}
			}
		})
	}
}

func TestRefreshWhileMinimizedKeepsScrollPosition(t *testing.T) {
	application := newTestApplication(t)
	application.window.Resize(fyne.NewSize(1100, 650))
	application.files = make([]media.File, 100)
	for index := range application.files {
		application.files[index].Path = fmt.Sprintf("%d.mkv", index)
	}
	application.refresh()
	size := application.table.Size()

	application.table.Resize(fyne.NewSize(0, 0))
	application.refresh()
	application.table.Resize(size)

	drawn := make(map[int]bool)
	update := application.table.UpdateCell
	application.table.UpdateCell = func(id widget.TableCellID, object fyne.CanvasObject) {
		drawn[id.Row] = true
		update(id, object)
	}
	application.refresh()
	if !drawn[1] {
		t.Fatalf("drawn rows = %v, want the list still at the top", drawn)
	}
}

func TestRemoveSelectedRows(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{Path: "first.mkv"},
		{Path: "second.mkv"},
		{Path: "third.mkv"},
	}
	application.selected = 0
	application.selectionAnchor = 0
	application.selectedRows = map[int]bool{0: true, 2: true}

	application.removeSelected()
	if len(application.files) != 1 || application.files[0].Path != "second.mkv" {
		t.Fatalf("remaining files = %#v, want only second.mkv", application.files)
	}
	if len(application.selectedRows) != 0 || application.selected != -1 {
		t.Fatal("Remove should clear the selection")
	}
}

func TestRightClickSelectsRowAndPreservesSelectedRows(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{Path: "first.mkv", Status: media.Ready, Proposed: "new-first.mkv"},
		{Path: "second.mkv", Status: media.Ready, Proposed: "new-second.mkv"},
	}
	application.table.Resize(fyne.NewSize(500, 300))
	application.table.CreateRenderer().Layout(application.table.Size())

	rowHeight := application.table.CreateCell().MinSize().Height + theme.Padding()
	application.table.TappedSecondary(&fyne.PointEvent{
		Position:         fyne.NewPos(10, rowHeight+1),
		AbsolutePosition: fyne.NewPos(10, rowHeight+1),
	})
	if got := application.selectedIndices(); !slices.Equal(got, []int{0}) {
		t.Fatalf("right-click selection = %v, want [0]", got)
	}

	application.selectRow(1, fyne.KeyModifierControl)
	application.table.TappedSecondary(&fyne.PointEvent{
		Position:         fyne.NewPos(10, rowHeight+1),
		AbsolutePosition: fyne.NewPos(10, rowHeight+1),
	})
	if got := application.selectedIndices(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("right-click selected row changed selection to %v", got)
	}
}

func TestReviewParsed(t *testing.T) {
	parsed, err := reviewParsed("TV episode", "The Last of Us", "2023", "1", "3")
	if err != nil {
		t.Fatal(err)
	}
	want := media.Parsed{Kind: media.Episode, Query: "The Last of Us", Year: 2023, Season: 1, Episode: 3}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("reviewParsed() = %#v, want %#v", parsed, want)
	}

	if _, err := reviewParsed("TV episode", "Show", "", "", "2"); err == nil {
		t.Fatal("missing season should fail")
	}
}

func TestReviewCandidatesLimitsTVResults(t *testing.T) {
	candidates := make([]media.Candidate, 12)
	for index := range candidates {
		candidates[index].Kind = media.Episode
	}
	if got := reviewCandidates(candidates); len(got) != 10 {
		t.Fatalf("TV candidates = %d, want 10", len(got))
	}

	for index := range candidates {
		candidates[index].Kind = media.Movie
	}
	if got := reviewCandidates(candidates); len(got) != 12 {
		t.Fatalf("movie candidates = %d, want unchanged", len(got))
	}
}

func TestManualReviewSearchMovieAndEpisode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/search/movie":
			if request.URL.Query().Get("query") != "Dune" || request.URL.Query().Get("year") != "2024" {
				t.Fatalf("movie query = %q", request.URL.RawQuery)
			}
			_, _ = writer.Write([]byte(`{"results":[{"id":1,"title":"Dune","release_date":"2024-01-01"}]}`))
		case "/search/tv":
			if request.URL.Query().Get("query") != "The Last of Us" ||
				request.URL.Query().Get("first_air_date_year") != "2023" {
				t.Fatalf("TV query = %q", request.URL.RawQuery)
			}
			_, _ = writer.Write([]byte(`{"results":[{"id":2,"name":"The Last of Us","first_air_date":"2023-01-15"}]}`))
		case "/movie/99":
			_, _ = writer.Write([]byte(`{"id":99,"title":"Exact Movie","release_date":"2020-01-01"}`))
		case "/tv/88":
			_, _ = writer.Write([]byte(`{"id":88,"name":"Exact Show","first_air_date":"2021-01-01"}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()

	options := settings.Defaults()
	engine := matcher.New(tmdb.NewWithHTTPClient("token", server.URL, server.Client()))
	movie, id, err := manualSearchParsed("Dune", "2024", "Movie", "", "", "", media.Parsed{})
	if err != nil {
		t.Fatal(err)
	}
	if id != 0 {
		t.Fatalf("search ID = %d, want 0", id)
	}
	movies, err := engine.Search(context.Background(), movie, options)
	if err != nil || len(movies) != 1 || movies[0].Kind != media.Movie {
		t.Fatalf("movie search = %#v, %v", movies, err)
	}

	file := media.File{
		Path: "The.Last.of.Us.S01E03.mkv", Status: media.Unmatched,
		Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 3},
	}
	episode, id, err := manualSearchParsed("The Last of Us", "2023", "TV series", "1", "3", "", file.Parsed)
	if err != nil {
		t.Fatal(err)
	}
	shows, err := engine.Search(context.Background(), episode, options)
	if err != nil || len(shows) != 1 || shows[0].Season != 1 || shows[0].Episode != 3 {
		t.Fatalf("TV search = %#v, %v", shows, err)
	}
	exact, id, err := manualSearchParsed("", "ignored", "TV series", "1", "3", "88", file.Parsed)
	if err != nil || id != 88 {
		t.Fatalf("exact request = %#v, %d, %v", exact, id, err)
	}
	candidate, err := engine.Lookup(context.Background(), exact, id, options)
	if err != nil || candidate.ID != 88 || candidate.Season != 1 || candidate.Episode != 3 {
		t.Fatalf("exact TV lookup = %#v, %v", candidate, err)
	}
	exact, id, err = manualSearchParsed("", "", "Movie", "", "", "99", media.Parsed{})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err = engine.Lookup(context.Background(), exact, id, options)
	if err != nil || candidate.ID != 99 || candidate.Kind != media.Movie {
		t.Fatalf("exact movie lookup = %#v, %v", candidate, err)
	}
}

func TestManualReviewSearchRequiresTitle(t *testing.T) {
	if _, _, err := manualSearchParsed("", "bad", "Movie", "", "", "", media.Parsed{}); err == nil {
		t.Fatal("empty title should fail validation")
	}
}

func TestExpectedEpisodeImportPairsAndDeduplicates(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{{
		Path:   filepath.Join("media", "Show.S01E01.MKV"),
		Parsed: media.Parsed{Kind: media.Episode, Query: "Show", Season: 1, Episode: 1},
	}}
	show := tmdb.Show{ID: 42, Name: "Show", FirstAirDate: "2024-01-01"}

	added, err := application.importEpisodes(show, []tmdb.Episode{
		{ID: 101, Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
		{ID: 102, Name: "Second", SeasonNumber: 1, EpisodeNumber: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if added != 2 || len(application.files) != 2 {
		t.Fatalf("added=%d files=%#v", added, application.files)
	}
	paired := application.files[0]
	if !paired.IsEpisodePairing() || paired.Status != media.Ready || paired.Proposed != "Show - S01E01 - Pilot.MKV" {
		t.Fatalf("paired row = %#v", paired)
	}
	expected := application.files[1]
	if !expected.IsExpectedEpisode() || expected.Proposed != "Show - S01E02 - Second" {
		t.Fatalf("expected row = %#v", expected)
	}

	added, err = application.importEpisodes(show, []tmdb.Episode{
		{ID: 101, Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
		{ID: 102, Name: "Second", SeasonNumber: 1, EpisodeNumber: 2},
	})
	if err != nil || added != 0 || len(application.files) != 2 {
		t.Fatalf("duplicate import added=%d err=%v files=%#v", added, err, application.files)
	}
}

func TestExpectedEpisodeImportPairsShowWideNumbersToCanonicalPlacement(t *testing.T) {
	for _, testCase := range []struct {
		name string
		path string
	}{
		{name: "e prefix", path: filepath.Join("media", "Show.E3.mkv")},
		{name: "bare number", path: filepath.Join("media", "03.mkv")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{{Path: testCase.path, Parsed: media.Parse(testCase.path)}}

			_, err := application.importEpisodes(tmdb.Show{ID: 42, Name: "Show"}, []tmdb.Episode{
				{ID: 11, Name: "One", SeasonNumber: 1, EpisodeNumber: 1},
				{ID: 12, Name: "Two", SeasonNumber: 1, EpisodeNumber: 2},
				{ID: 21, Name: "Three", SeasonNumber: 2, EpisodeNumber: 1},
			})
			if err != nil {
				t.Fatal(err)
			}

			if len(application.files) != 3 {
				t.Fatalf("files = %#v", application.files)
			}
			paired := application.files[0]
			if !paired.IsEpisodePairing() || paired.Candidate.Season != 2 || paired.Candidate.Episode != 1 {
				t.Fatalf("show-wide pairing = %#v", paired)
			}
			if paired.Proposed != "Show - S02E01 - Three.mkv" {
				t.Fatalf("proposal = %q, want canonical season and episode", paired.Proposed)
			}
		})
	}
}

func TestSeasonTwoImportPairsThreeDigitShowWidePrefix(t *testing.T) {
	application := newTestApplication(t)
	path := filepath.Join("media", "Masters of the universe 1983 S02 CUSTOM MULTi 1080p Bluray HDLight x264", "066-MU066(1).mkv")
	application.files = []media.File{{Path: path, Parsed: media.Parse(path)}}

	episodes := assignShowEpisodeNumbers(
		[]tmdb.Episode{{ID: 201, Name: "The Cat and the Spider", SeasonNumber: 2, EpisodeNumber: 1}},
		[]tmdb.Season{
			{SeasonNumber: 1, EpisodeCount: 65},
			{SeasonNumber: 2, EpisodeCount: 65},
		},
	)
	_, err := application.importEpisodes(tmdb.Show{ID: 42, Name: "Masters of the Universe"}, episodes)
	if err != nil {
		t.Fatal(err)
	}

	if len(application.files) != 1 || !application.files[0].IsEpisodePairing() {
		t.Fatalf("season-two show-wide file remained unmatched: %#v", application.files)
	}
	paired := application.files[0]
	if paired.Candidate.Season != 2 || paired.Candidate.Episode != 1 ||
		paired.Proposed != "Masters of the Universe - S02E01 - The Cat and the Spider.mkv" {
		t.Fatalf("show-wide pairing = %#v", paired)
	}
}

func TestImportEpisodesPairsLocalFile(t *testing.T) {
	const season = "Masters of the universe 1983 S01 REPACK CUSTOM MULTi 1080p Bluray HDLight x264"
	for _, testCase := range []struct {
		name    string
		path    string
		episode tmdb.Episode
	}{
		{
			name:    "exact normalized title",
			path:    filepath.Join("media", "MU001-The cosmic comet.mkv"),
			episode: tmdb.Episode{Name: "The Cosmic Comet", SeasonNumber: 1, EpisodeNumber: 20},
		},
		{
			name:    "title before parenthesized suffix",
			path:    filepath.Join("media", season, "02-MU006-Teela's Quest(1).mkv"),
			episode: tmdb.Episode{Name: "Teela's Quest", SeasonNumber: 1, EpisodeNumber: 6},
		},
		{
			name:    "unique leading episode number",
			path:    filepath.Join("media", season, "01-MU004-Diamond Ray of Disappearance.mkv"),
			episode: tmdb.Episode{Name: "Le rayon de la disparition", SeasonNumber: 1, EpisodeNumber: 1},
		},
		{
			name:    "title with different case and separators",
			path:    filepath.Join("media", "prefix_THE.cosmic_COMET_suffix.mkv"),
			episode: tmdb.Episode{Name: "The Cosmic Comet", SeasonNumber: 1, EpisodeNumber: 20},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{{Path: testCase.path, Parsed: media.Parse(testCase.path)}}

			importTestEpisodes(t, application, 42, "Show", testCase.episode)

			if len(application.files) != 1 || !application.files[0].IsEpisodePairing() ||
				application.files[0].Candidate.Episode != testCase.episode.EpisodeNumber {
				t.Fatalf("files = %#v, want one paired row", application.files)
			}
		})
	}
}

func TestImportEpisodesLeavesAmbiguousFilesUnpaired(t *testing.T) {
	comet := tmdb.Episode{Name: "The Cosmic Comet", SeasonNumber: 1, EpisodeNumber: 20}
	for _, testCase := range []struct {
		name     string
		files    []string
		episodes []tmdb.Episode
	}{
		{
			name:  "episode number repeated across seasons",
			files: []string{"01-MU004-English title.mkv"},
			episodes: []tmdb.Episode{
				{Name: "Titre français un", SeasonNumber: 1, EpisodeNumber: 1},
				{Name: "Titre français deux", SeasonNumber: 2, EpisodeNumber: 1},
			},
		},
		{
			name:     "competing leading episode numbers",
			files:    []string{"01-MU004-English title.mkv", "01-MU999-Another title.mkv"},
			episodes: []tmdb.Episode{{Name: "Titre français", SeasonNumber: 1, EpisodeNumber: 1}},
		},
		{
			name:     "competing titles",
			files:    []string{"first-The cosmic comet.mkv", "second-The cosmic comet.mkv"},
			episodes: []tmdb.Episode{comet},
		},
		{
			name:     "partial title",
			files:    []string{"MU001-Cosmic comet.mkv"},
			episodes: []tmdb.Episode{comet},
		},
		{
			name:     "different punctuation",
			files:    []string{"Show-Rock Roll.mkv"},
			episodes: []tmdb.Episode{{Name: "Rock & Roll", SeasonNumber: 1, EpisodeNumber: 1}},
		},
		{
			name:  "duplicate expected titles",
			files: []string{"Show-Pilot.mkv"},
			episodes: []tmdb.Episode{
				{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
				{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 2},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application := newTestApplication(t)
			for _, name := range testCase.files {
				application.files = append(application.files, media.File{Path: filepath.Join("media", name)})
			}

			importTestEpisodes(t, application, 42, "Show", testCase.episodes...)

			for _, file := range application.files {
				if file.IsEpisodePairing() {
					t.Fatalf("file should remain unpaired: %#v", application.files)
				}
			}
		})
	}
}

func TestNumberInTitleDoesNotOverrideEpisodeIdentifier(t *testing.T) {
	for name, episode := range map[string]tmdb.Episode{
		"24.S01E03.mkv":         {Name: "Midnight", SeasonNumber: 2, EpisodeNumber: 24},
		"100.Things.S01E03.mkv": {Name: "Later", SeasonNumber: 2, EpisodeNumber: 7, ShowEpisode: 100},
	} {
		t.Run(name, func(t *testing.T) {
			application := newTestApplication(t)
			path := filepath.Join("media", name)
			application.files = []media.File{{Path: path, Parsed: media.Parse(path)}}

			importTestEpisodes(t, application, 42, "Show", episode)

			if application.files[0].IsEpisodePairing() {
				t.Fatalf("S01E03 was paired with S%02dE%02d", application.files[0].Candidate.Season, application.files[0].Candidate.Episode)
			}
		})
	}
}

func TestEpisodeIdentifierPairingPrecedesConflictingExactTitle(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{{
		Path:   filepath.Join("media", "Show.S01E01.Second.mkv"),
		Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
	}}

	_, err := application.importEpisodes(tmdb.Show{ID: 42, Name: "Show"}, []tmdb.Episode{
		{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
		{Name: "Second", SeasonNumber: 1, EpisodeNumber: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !application.files[0].IsEpisodePairing() || application.files[0].Candidate.Episode != 1 {
		t.Fatalf("identifier did not take precedence: %#v", application.files)
	}
}

func TestAutomaticPairingRefusesAmbiguousExpectedEpisodes(t *testing.T) {
	application := newTestApplication(t)
	episode := []tmdb.Episode{{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1}}
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "First"}, episode); err != nil {
		t.Fatal(err)
	}
	if _, err := application.importEpisodes(tmdb.Show{ID: 2, Name: "Second"}, episode); err != nil {
		t.Fatal(err)
	}
	application.files = append(application.files, media.File{
		Path: filepath.Join("media", "S01E01.mkv"),
		Parsed: media.Parsed{
			Kind: media.Episode, Season: 1, Episode: 1,
		},
	})

	application.reconcileExpectedEpisodes()

	if application.files[2].Imported || application.files[2].Status == media.Ready {
		t.Fatalf("ambiguous file should remain unpaired: %#v", application.files)
	}
}

func TestAutomaticPairingHandlesMultipleFilesAddedAfterImport(t *testing.T) {
	application := newTestApplication(t)
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
		{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
		{Name: "Second", SeasonNumber: 1, EpisodeNumber: 2},
	}); err != nil {
		t.Fatal(err)
	}
	application.files = append(application.files,
		media.File{Path: filepath.Join("media", "Show.S01E01.mkv"), Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1}},
		media.File{Path: filepath.Join("media", "Show.S01E02.mkv"), Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 2}},
	)

	application.reconcileExpectedEpisodes()

	paired := 0
	for _, file := range application.files {
		if file.IsEpisodePairing() {
			paired++
		}
	}
	if paired != 2 {
		t.Fatalf("paired %d rows: %#v", paired, application.files)
	}
}

func TestAutomaticPairingRefusesAmbiguousLocalFiles(t *testing.T) {
	application := newTestApplication(t)
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
		{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
	}); err != nil {
		t.Fatal(err)
	}
	parsed := media.Parsed{Kind: media.Episode, Season: 1, Episode: 1}
	application.files = append(application.files,
		media.File{Path: `C:\media\first.mkv`, Parsed: parsed},
		media.File{Path: `C:\media\second.mkv`, Parsed: parsed},
	)

	application.reconcileExpectedEpisodes()

	for _, file := range application.files {
		if file.IsEpisodePairing() {
			t.Fatalf("ambiguous local files should remain unpaired: %#v", application.files)
		}
	}
}

func TestManualExpectedPairingCanChangeAndRemove(t *testing.T) {
	application := newTestApplication(t)
	episode := []tmdb.Episode{{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1}}
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "First"}, episode); err != nil {
		t.Fatal(err)
	}
	if _, err := application.importEpisodes(tmdb.Show{ID: 2, Name: "Second"}, episode); err != nil {
		t.Fatal(err)
	}
	application.files = append(application.files, media.File{
		Path:   `C:\media\Unknown.S01E01.mkv`,
		Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
	})

	if err := application.pairExpected(2, 0); err != nil {
		t.Fatal(err)
	}
	paired, other := expectedRows(application.files)
	if paired < 0 || other < 0 || application.files[paired].Candidate.ID != 1 {
		t.Fatalf("first manual pairing = %#v", application.files)
	}
	if err := application.pairExpected(paired, other); err != nil {
		t.Fatal(err)
	}
	paired, other = expectedRows(application.files)
	if paired < 0 || other < 0 || application.files[paired].Candidate.ID != 2 ||
		application.files[other].Candidate.ID != 1 {
		t.Fatalf("changed manual pairing = %#v", application.files)
	}
	if err := application.unpairExpected(paired); err != nil {
		t.Fatal(err)
	}
	expectedCount, localCount := 0, 0
	for _, file := range application.files {
		if file.IsExpectedEpisode() {
			expectedCount++
		}
		if !file.Imported && file.Path != "" {
			localCount++
		}
	}
	if expectedCount != 2 || localCount != 1 {
		t.Fatalf("removed manual pairing = %#v", application.files)
	}
}

func TestRemovingManualPairingRestoresParsedIdentity(t *testing.T) {
	for _, test := range []struct {
		name     string
		episodes []int
	}{
		{name: "single pairing", episodes: []int{3}},
		{name: "changed pairing", episodes: []int{3, 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			application := newTestApplication(t)
			if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
				{Name: "Three", SeasonNumber: 1, EpisodeNumber: 3},
				{Name: "Four", SeasonNumber: 1, EpisodeNumber: 4},
			}); err != nil {
				t.Fatal(err)
			}
			path := `C:\media\Show.S01E05.mkv`
			original := media.Parsed{Kind: media.Episode, Query: "Show", Season: 1, Episode: 5}
			application.files = append(application.files, media.File{Path: path, Parsed: original})
			localIndex := func() int {
				return slices.IndexFunc(application.files, func(file media.File) bool { return file.Path == path })
			}

			for _, episode := range test.episodes {
				expected := slices.IndexFunc(application.files, func(file media.File) bool {
					return file.IsExpectedEpisode() && file.Candidate.Episode == episode
				})
				if err := application.pairExpected(localIndex(), expected); err != nil {
					t.Fatal(err)
				}
			}
			if err := application.unpairExpected(localIndex()); err != nil {
				t.Fatal(err)
			}
			if got := application.files[localIndex()].Parsed; !reflect.DeepEqual(got, original) {
				t.Errorf("parsed identity after removing the pairing = %#v, want %#v", got, original)
			}

			application.reconcileExpectedEpisodes()
			if file := application.files[localIndex()]; file.IsEpisodePairing() {
				t.Errorf("file was paired again with S%02dE%02d", file.Candidate.Season, file.Candidate.Episode)
			}
			waiting := []int{}
			for _, file := range application.files {
				if file.IsExpectedEpisode() {
					waiting = append(waiting, file.Parsed.Episode)
				}
			}
			slices.Sort(waiting)
			if !slices.Equal(waiting, []int{3, 4}) {
				t.Errorf("expected episodes = %v, want [3 4]", waiting)
			}
		})
	}
}

func TestRemovingPairingAfterRenameUsesTheNewFilename(t *testing.T) {
	application := newTestApplication(t)
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
		{Name: "Three", SeasonNumber: 1, EpisodeNumber: 3},
		{Name: "Five", SeasonNumber: 1, EpisodeNumber: 5},
	}); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join("media", "Show.S01E05.mkv")
	destination := filepath.Join("media", "Show - S01E03 - Three.mkv")
	application.files = append(application.files, media.File{Path: source, Parsed: media.Parse(source)})
	if err := application.pairExpected(2, 0); err != nil {
		t.Fatal(err)
	}

	application.files = filesAfterSuccessfulRename(application.files,
		[]rename.Operation{{From: source, To: destination}},
		map[string]error{source: errors.New("write failed")})
	localIndex := func() int {
		return slices.IndexFunc(application.files, func(file media.File) bool { return file.Path == destination })
	}
	if err := application.unpairExpected(localIndex()); err != nil {
		t.Fatal(err)
	}
	application.reconcileExpectedEpisodes()

	file := application.files[localIndex()]
	if !file.IsEpisodePairing() || file.Candidate.Season != 1 || file.Candidate.Episode != 3 {
		t.Fatalf("renamed file is paired with S%02dE%02d as %q, want S01E03",
			file.Candidate.Season, file.Candidate.Episode, file.Proposed)
	}
}

func TestReleasedExpectedEpisodeKeepsItsShowWideNumber(t *testing.T) {
	application := newTestApplication(t)
	path := filepath.Join("media", "Show.E05.mkv")
	application.files = []media.File{{Path: path, Parsed: media.Parse(path)}}
	var episodes []tmdb.Episode
	for number := 1; number <= 5; number++ {
		episodes = append(episodes, tmdb.Episode{
			Name: fmt.Sprintf("Title %d", number), SeasonNumber: 1, EpisodeNumber: number,
		})
	}
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, episodes); err != nil {
		t.Fatal(err)
	}
	localIndex := func() int {
		return slices.IndexFunc(application.files, func(file media.File) bool { return file.Path == path })
	}
	if file := application.files[localIndex()]; !file.IsEpisodePairing() || file.Candidate.Episode != 5 {
		t.Fatalf("file was not paired with S01E05 on import: %#v", file)
	}

	third := slices.IndexFunc(application.files, func(file media.File) bool {
		return file.IsExpectedEpisode() && file.Candidate.Episode == 3
	})
	if err := application.pairExpected(localIndex(), third); err != nil {
		t.Fatal(err)
	}
	if err := application.unpairExpected(localIndex()); err != nil {
		t.Fatal(err)
	}
	application.reconcileExpectedEpisodes()

	if file := application.files[localIndex()]; !file.IsEpisodePairing() || file.Candidate.Episode != 5 {
		t.Fatalf("file was not paired with S01E05 again: %#v", file)
	}
}

func TestBulkExpectedAlignmentPreservesSelectionOrder(t *testing.T) {
	application := newTestApplication(t)
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
		{Name: "One", SeasonNumber: 1, EpisodeNumber: 1},
		{Name: "Two", SeasonNumber: 1, EpisodeNumber: 2},
		{Name: "Three", SeasonNumber: 1, EpisodeNumber: 3},
	}); err != nil {
		t.Fatal(err)
	}
	application.files = append(application.files,
		media.File{Path: "b.mkv", Parsed: media.Parsed{Kind: media.Episode}},
		media.File{Path: "a.mkv", Parsed: media.Parsed{Kind: media.Episode}},
	)

	preview, err := application.expectedAlignmentPreview([]int{3, 4}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(preview, []string{"b.mkv → S01E02 Two", "a.mkv → S01E03 Three"}) {
		t.Fatalf("preview = %#v", preview)
	}
	if err := application.alignExpectedEpisodes([]int{3, 4}, 1); err != nil {
		t.Fatal(err)
	}

	paired := map[string]int{}
	for _, file := range application.files {
		if file.IsEpisodePairing() {
			paired[file.Path] = file.Candidate.Episode
		}
	}
	if paired["b.mkv"] != 2 || paired["a.mkv"] != 3 {
		t.Fatalf("bulk pairings = %#v", paired)
	}
}

func TestBulkExpectedAlignmentRefusesOccupiedRangeWithoutChanges(t *testing.T) {
	application := newTestApplication(t)
	if _, err := application.importEpisodes(tmdb.Show{ID: 1, Name: "Show"}, []tmdb.Episode{
		{Name: "One", SeasonNumber: 1, EpisodeNumber: 1},
		{Name: "Two", SeasonNumber: 1, EpisodeNumber: 2},
		{Name: "Three", SeasonNumber: 1, EpisodeNumber: 3},
	}); err != nil {
		t.Fatal(err)
	}
	application.files = append(application.files,
		media.File{Path: "occupied.mkv", Parsed: media.Parsed{Kind: media.Episode}},
		media.File{Path: "first.mkv", Parsed: media.Parsed{Kind: media.Episode}},
		media.File{Path: "second.mkv", Parsed: media.Parsed{Kind: media.Episode}},
	)
	if err := application.pairExpected(3, 1); err != nil {
		t.Fatal(err)
	}
	before := append([]media.File(nil), application.files...)
	target := -1
	locals := []int{}
	for index, file := range application.files {
		if file.IsExpectedEpisode() && file.Candidate.Episode == 1 {
			target = index
		}
		if file.Path == "first.mkv" || file.Path == "second.mkv" {
			locals = append(locals, index)
		}
	}
	if err := application.alignExpectedEpisodes(locals, target); err == nil {
		t.Fatal("alignment across an occupied episode should fail")
	}
	if !reflect.DeepEqual(application.files, before) {
		t.Fatal("failed alignment changed files")
	}
}

func TestRenameIgnoresAndRetainsUnpairedExpectedEpisodes(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{
			Path: `C:\media\Show.S01E01.mkv`, Imported: true, Status: media.Ready,
			Proposed: "Show - S01E01 - Pilot.mkv",
		},
		{Imported: true, Status: media.Expected, Proposed: "Show - S01E02 - Second"},
	}

	if !application.canRename() {
		t.Fatal("unpaired expected episode should not block a ready rename")
	}
	operations := application.renameOperations()
	if len(operations) != 1 || operations[0].From == "" {
		t.Fatalf("rename operations = %#v", operations)
	}
	remaining := remainingAfterRename(application.files, operations)
	if len(remaining) != 1 || remaining[0].Path != "" || remaining[0].Status != media.Expected {
		t.Fatalf("remaining rows = %#v", remaining)
	}
}

func TestEmbeddedMetadataUsesMovieAndEpisodeFields(t *testing.T) {
	fields := metadata.AllWriteFields()
	movie := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Localized", OriginalTitle: "Original",
		ReleaseDate: "2024-02-03", Overview: "Movie overview",
		Genre: "Action", LawRating: "PG-13", Directors: []string{"Dir"}, Actors: []string{"Star"},
	}}, fields)
	if movie.Title != "Localized" || movie.OriginalTitle != "Original" ||
		movie.Date != "2024-02-03" || movie.TMDBID != 1 || movie.Overview != "Movie overview" ||
		movie.Genre != "Action" || movie.LawRating != "PG-13" ||
		len(movie.Directors) != 1 || movie.Directors[0] != "Dir" {
		t.Fatalf("movie metadata = %#v", movie)
	}

	episode := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 2, EpisodeTMDBID: 24, Kind: media.Episode, Title: "Series", EpisodeTitle: "Localized episode",
		OriginalEpisodeTitle: "Original episode", AirDate: "2024-04-05",
		Season: 3, Episode: 4, Overview: "Episode overview", Genre: "Drama",
	}}, fields)
	if episode.Title != "Localized episode" || episode.OriginalTitle != "Original episode" ||
		episode.Date != "2024-04-05" || episode.Series != "Series" ||
		episode.Season != 3 || episode.Episode != 4 || episode.TMDBID != 24 ||
		episode.Genre != "Drama" || !episode.IsEpisode {
		t.Fatalf("episode metadata = %#v", episode)
	}

	titleOnly := fields
	titleOnly.OriginalTitle = false
	titleOnly.Comment = false
	titleOnly.DateReleased = false
	titleOnly.Genre = false
	titleOnly.LawRating = false
	titleOnly.Directors = false
	titleOnly.Writers = false
	titleOnly.Actors = false
	titleOnly.TMDBID = false
	titleOnly.SeriesInfo = false
	filtered := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Localized", OriginalTitle: "Original",
		ReleaseDate: "2024-02-03", Overview: "Movie overview", Genre: "Action",
	}}, titleOnly)
	if filtered.Title != "Localized" || filtered.Overview != "" || filtered.Genre != "" ||
		filtered.Date != "" || filtered.TMDBID != 0 {
		t.Fatalf("title-only metadata = %#v", filtered)
	}
}

func TestImportedEpisodeKeepsItsOwnMetadata(t *testing.T) {
	application := newTestApplication(t)
	path := filepath.Join("media", "Show.S01E01.mkv")
	application.files = []media.File{{Path: path, Parsed: media.Parse(path)}}
	if _, err := application.importEpisodes(
		tmdb.Show{ID: 42, Name: "Show", FirstAirDate: "2008-01-20"},
		[]tmdb.Episode{{
			ID: 77, Name: "Pilot", OriginalName: "Pilote", SeasonNumber: 1, EpisodeNumber: 1,
			AirDate: "2010-05-06", Overview: "Story",
		}},
	); err != nil {
		t.Fatal(err)
	}

	got := embeddedMetadata(application.files[0], metadata.AllWriteFields())
	if got.Date != "2010-05-06" || got.TMDBID != 77 || got.Overview != "Story" || got.OriginalTitle != "Pilote" {
		t.Fatalf("imported episode metadata = %#v", got)
	}
}

func TestEmbeddedMetadataFallsBackToYearWhenDateMissing(t *testing.T) {
	fields := metadata.AllWriteFields()
	movie := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Movie", Year: 2024,
	}}, fields)
	if movie.Date != "2024" {
		t.Fatalf("movie date fallback = %q, want 2024", movie.Date)
	}

	episode := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 2, EpisodeTMDBID: 9, Kind: media.Episode, Title: "Show",
		EpisodeTitle: "Pilot", Season: 1, Episode: 1, SeriesYear: 2013,
	}}, fields)
	if episode.Date != "2013" {
		t.Fatalf("episode date fallback = %q, want 2013", episode.Date)
	}

	withDate := embeddedMetadata(media.File{Candidate: media.Candidate{
		ID: 1, Kind: media.Movie, Title: "Movie", Year: 2024, ReleaseDate: "2024-06-01",
	}}, fields)
	if withDate.Date != "2024-06-01" {
		t.Fatalf("full date should win over year: %q", withDate.Date)
	}
}

func TestSameNameFileCanWritePendingMetadata(t *testing.T) {
	application := &Application{
		files: []media.File{{
			Path: "same.mkv", Proposed: "same.mkv", Status: media.Ready,
			Candidate:       media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie"},
			MetadataPending: true,
		}},
		selectedRows: map[int]bool{0: true},
	}
	files := application.metadataFiles()
	if len(files) != 1 || files[0].Path != "same.mkv" {
		t.Fatalf("metadata files = %#v", files)
	}
	if rowStatus(application.files[0]) != media.Metadata {
		t.Fatalf("row status = %q", rowStatus(application.files[0]))
	}
	if tip := application.statusTip(application.files[0]); tip != metadataPendingTip {
		t.Fatalf("metadata pending tip = %q", tip)
	}
	application.files[0].MetadataPending = false
	if rowStatus(application.files[0]) != media.SameName {
		t.Fatalf("written same-name row status = %q", rowStatus(application.files[0]))
	}
	if tip := application.statusTip(application.files[0]); tip != "" {
		t.Fatalf("same-name tip = %q", tip)
	}
}

func TestRenameOperationsQueueMetadataForSupportedContainers(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.WriteEmbeddedMetadata = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{{
		Path: `C:\media\Show.S01E01.mkv`, Proposed: "Show - S01E01 - Pilot.mkv", Status: media.Ready,
		Candidate: media.Candidate{ID: 1, Kind: media.Episode, Title: "Show", EpisodeTitle: "Pilot", Season: 1, Episode: 1},
	}, {
		Path: `C:\media\Movie.2024.mp4`, Proposed: "Movie (2024).mp4", Status: media.Ready,
		Candidate: media.Candidate{ID: 2, Kind: media.Movie, Title: "Movie", ReleaseDate: "2024-01-01"},
	}}
	application.selectedRows = map[int]bool{0: true, 1: true}
	operations := application.renameOperations()
	if len(operations) != 2 {
		t.Fatalf("operations = %#v", operations)
	}
	pending := application.metadataBeforeRename(operations)
	if len(pending) != 2 {
		t.Fatalf("pending metadata should cover both MKV and MP4: %#v", pending)
	}
}

func TestMarkMetadataPendingRespectsSetting(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.WriteEmbeddedMetadata = false
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	files := []media.File{{
		Path: "movie.mkv", Status: media.Ready, Proposed: "Movie.mkv",
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie"}, MetadataPending: true,
	}}
	application.markMetadataPending(files)
	if files[0].MetadataPending {
		t.Fatal("MetadataPending should clear when embedded metadata is disabled")
	}
}

func TestMarkMetadataPendingOnProbeError(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.WriteEmbeddedMetadata = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	files := []media.File{{
		Path: filepath.Join(t.TempDir(), "missing.mkv"), Status: media.Ready, Proposed: "Movie.mkv",
		Candidate: media.Candidate{ID: 1, Kind: media.Movie, Title: "Movie"},
	}}
	application.markMetadataPending(files)
	if !files[0].MetadataPending {
		t.Fatal("probe failure should keep MetadataPending true")
	}
}

func TestApplyEmbeddedMetadataAfterRenameWritesDestination(t *testing.T) {
	var wrote []string
	operations := []rename.Operation{
		{From: "old.mkv", To: "new.mkv"},
		{From: "skip.mkv", To: "skipped.mkv"},
	}
	pending := map[string]metadata.Values{
		"old.mkv": {Title: "New"},
	}
	failures, errs := applyEmbeddedMetadataAfterRename(
		func(path string, values metadata.Values) error {
			wrote = append(wrote, path)
			if values.Title != "New" {
				t.Fatalf("values = %#v", values)
			}
			return errors.New("write failed")
		},
		operations,
		pending,
	)
	if len(wrote) != 1 || wrote[0] != "new.mkv" {
		t.Fatalf("wrote = %#v, want destination path", wrote)
	}
	if failures["old.mkv"] == nil || len(errs) != 1 {
		t.Fatalf("failures = %#v errs = %#v", failures, errs)
	}
}

func TestFilesAfterSuccessfulRenameKeepMetadataWriteFailures(t *testing.T) {
	files := []media.File{
		{Path: "old-a.mkv", Proposed: "new-a.mkv", Status: media.Ready},
		{Path: "old-b.mkv", Proposed: "new-b.mkv", Status: media.Ready},
		{Path: "keep.mkv", Proposed: "keep.mkv", Status: media.Review},
	}
	operations := []rename.Operation{
		{From: "old-a.mkv", To: filepath.Join("media", "new-a.mkv")},
		{From: "old-b.mkv", To: filepath.Join("media", "new-b.mkv")},
	}
	failures := map[string]error{"old-a.mkv": errors.New("mkvpropedit failed")}

	remaining := filesAfterSuccessfulRename(files, operations, failures)
	if len(remaining) != 2 {
		t.Fatalf("remaining = %#v", remaining)
	}
	if remaining[0].Path != operations[0].To || remaining[0].Proposed != "new-a.mkv" {
		t.Fatalf("failed metadata row = %#v", remaining[0])
	}
	if remaining[0].Status != media.Ready || !isMetadataWriteFailure(remaining[0]) {
		t.Fatalf("failed metadata status/message = %q / %q", remaining[0].Status, remaining[0].Message)
	}
	if remaining[0].MetadataPending != true {
		t.Fatal("failed metadata row should stay pending for Write Metadata retry")
	}
	if remaining[1].Path != "keep.mkv" {
		t.Fatalf("unrenamed row = %#v", remaining[1])
	}

	application := newTestApplication(t)
	if got := application.statusText(remaining[0]); got != metadataWriteFailedStatus {
		t.Fatalf("status text = %q", got)
	}
	if tip := application.statusTip(remaining[0]); tip != remaining[0].Message {
		t.Fatalf("status tip = %q, want %q", tip, remaining[0].Message)
	}
}

func TestApplyMetadataWriteResultsMarksFailuresPerRow(t *testing.T) {
	files := []media.File{
		{Path: "ok.mkv", Status: media.Ready, Message: metadataWriteFailedPrefix + ": old", MetadataPending: true},
		{Path: "bad.mkv", Status: media.Ready, MetadataPending: false},
		{Path: "other.mkv", Status: media.Ready, Message: "unrelated"},
	}
	applyMetadataWriteResults(
		files,
		map[string]bool{pathKey("ok.mkv"): true},
		map[string]error{pathKey("bad.mkv"): errors.New("ffmpeg failed")},
	)
	if files[0].MetadataPending || files[0].Message != "" {
		t.Fatalf("success should clear pending failure: %#v", files[0])
	}
	if !files[1].MetadataPending || !isMetadataWriteFailure(files[1]) {
		t.Fatalf("failure row = %#v", files[1])
	}
	if files[2].Message != "unrelated" || files[2].MetadataPending {
		t.Fatalf("untouched row = %#v", files[2])
	}
}

func TestUnsupportedContainerKeepsReadyRenameWithStatusLabel(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	options.WriteEmbeddedMetadata = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{
		{Path: "selected.avi", Status: media.Ready, Proposed: "selected-new.avi"},
		{Path: "other.mkv", Status: media.Ready, Proposed: "other-new.mkv"},
	}
	application.selectedRows = map[int]bool{0: true}

	if application.files[0].Status != media.Ready {
		t.Fatalf("status = %q, want ready", application.files[0].Status)
	}
	if got := application.statusText(application.files[0]); got != "ready (unsupported metadata)" {
		t.Fatalf("status text = %q", got)
	}
	if tip := application.statusTip(application.files[0]); tip == "" {
		t.Fatal("expected status tip explaining unsupported metadata still allows rename")
	}
	if application.renameCandidateCount() != 1 {
		t.Fatalf("rename candidates = %d, want 1", application.renameCandidateCount())
	}
	if ops := application.renameOperations(); len(ops) != 1 || ops[0].From != "selected.avi" {
		t.Fatalf("rename operations = %#v", ops)
	}
	if pending := application.metadataBeforeRename(application.renameOperations()); len(pending) != 0 {
		t.Fatalf("unsupported container must skip metadata write: %#v", pending)
	}

	options.WriteEmbeddedMetadata = false
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	if got := application.statusText(application.files[0]); got != string(media.Ready) {
		t.Fatalf("status text with metadata off = %q", got)
	}
	if tip := application.statusTip(application.files[0]); tip != "" {
		t.Fatalf("tip with metadata off = %q", tip)
	}
}

func TestUnchangedFileIsNeutralAndSkipped(t *testing.T) {
	application := newTestApplication(t)
	application.files = []media.File{
		{Path: filepath.Join("media", "old.mkv"), Status: media.Ready, Proposed: "new.mkv"},
		{Path: filepath.Join("media", "same.mkv"), Status: media.Ready, Proposed: "same.mkv"},
	}

	cell := application.table.CreateCell()
	application.table.UpdateCell(widget.TableCellID{Row: 2, Col: 0}, cell)
	background, _ := fileCellParts(cell)
	neutral := statusRowColor(
		media.SameName,
		theme.ColorForWidget(theme.ColorNameBackground, application.table),
	)
	if rgba(background.FillColor) != rgba(neutral) {
		t.Fatal("unchanged file should use the neutral row color")
	}
	if operations := application.renameOperations(); len(operations) != 1 || operations[0].From != application.files[0].Path {
		t.Fatalf("rename operations = %#v, want only the changed file", operations)
	}
	if got := matchSummary(application.files); got != "Matching complete: 1 ready, 0 need review, 0 unmatched, 0 errors." {
		t.Fatalf("match summary = %q", got)
	}
	application.table.Select(widget.TableCellID{Row: 0, Col: 1})
	application.table.Select(widget.TableCellID{Row: 0, Col: 1})
	if !unchanged(application.files[0]) {
		t.Fatal("descending status sort should put neutral rows before ready rows")
	}
	application.files = application.files[:1]
	if application.canRename() {
		t.Fatal("unchanged file should not enable Rename")
	}
}

func TestNamingPatternRefreshesExpectedAndPairedRows(t *testing.T) {
	application := newTestApplication(t)
	options := application.settings.Load()
	application.files = []media.File{{
		Path:   filepath.Join("media", "Show.S01E01.mp4"),
		Parsed: media.Parsed{Kind: media.Episode, Season: 1, Episode: 1},
	}}
	show := tmdb.Show{ID: 42, Name: "Show"}
	if _, err := application.importEpisodes(show, []tmdb.Episode{
		{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
		{Name: "Second", SeasonNumber: 1, EpisodeNumber: 2},
	}); err != nil {
		t.Fatal(err)
	}
	options.EpisodePattern = "{series}.S{season}E{episode}.{episode_title}"
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}

	if err := application.refreshProposedNames(); err != nil {
		t.Fatal(err)
	}

	if application.files[0].Proposed != "Show.S01E01.Pilot.mp4" ||
		application.files[1].Proposed != "Show.S01E02.Second" {
		t.Fatalf("refreshed names = %#v", application.files)
	}
}

func TestSavedNamingAppliesToMatchedRows(t *testing.T) {
	application := newTestApplication(t)
	episode := media.Candidate{ID: 1, Kind: media.Episode, Title: "Show", Season: 1, Episode: 1, EpisodeTitle: "Pilot"}
	application.files = []media.File{
		{Path: filepath.Join("media", "matched.mkv"), Candidate: episode, Status: media.Ready, Proposed: "old.mkv"},
		{Path: filepath.Join("media", "review.mkv"), Status: media.Review, Message: "choose a TMDB series"},
		{Path: filepath.Join("media", "unmatched.mkv"), Status: media.Error, Message: "TMDB is down"},
	}
	options := application.settings.Load()
	options.EpisodePattern = "{series}.S{season}E{episode}"
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}

	application.refreshNames()
	application.tasks.Wait()

	if got := application.files[0]; got.Proposed != "Show.S01E01.mkv" || got.Status != media.Ready {
		t.Errorf("matched row = %s %q, want the new pattern", got.Status, got.Proposed)
	}
	for _, file := range application.files[1:] {
		if file.Status == media.Ready || file.Proposed != "" || file.Message == "" {
			t.Errorf("row without a match changed: %#v", file)
		}
	}
}

func TestSavedNamingClearsNamingErrors(t *testing.T) {
	application := newTestApplication(t)
	episode := media.Candidate{ID: 1, Kind: media.Episode, Title: "Show", Season: 1, Episode: 1, EpisodeTitle: "Pilot"}
	application.files = []media.File{
		{Path: filepath.Join("media", "missing.mkv"), Imported: true, Candidate: episode, Status: media.Ready, Proposed: "a.mkv"},
		{Path: filepath.Join("media", "missing.mkv"), Candidate: episode, Status: media.Ready, Proposed: "b.mkv"},
		{Imported: true, Candidate: episode, Status: media.Expected, Proposed: "c"},
	}
	save := func(mode, template string) {
		t.Helper()
		options := application.settings.Load()
		options.NamingMode, options.EpisodeTemplate = mode, template
		if err := application.settings.Save(options); err != nil {
			t.Fatal(err)
		}
		application.refreshNames()
		application.tasks.Wait()
	}

	// The media cannot be probed, so a template that needs it fails.
	save(settings.NamingAdvanced, "{n} {vf}")
	for _, file := range application.files[:2] {
		if file.Status != media.Error || file.Message == "" {
			t.Fatalf("row should report the naming error: %#v", file)
		}
	}
	if file := application.files[2]; !file.IsExpectedEpisode() {
		t.Fatalf("expected episode has no media to probe: %#v", file)
	}

	save(settings.NamingSimple, "{n}")
	for index, want := range []media.Status{media.Ready, media.Ready, media.Expected} {
		if file := application.files[index]; file.Status != want || file.Proposed == "" {
			t.Errorf("row %d = %s %q, want %s", index, file.Status, file.Proposed, want)
		}
	}
}

func TestAllSeasonImportFiltersSpecialsAndFailsAtomically(t *testing.T) {
	seasons := []tmdb.Season{
		{Name: "Specials", SeasonNumber: 0},
		{Name: "Season 1", SeasonNumber: 1},
	}
	if got := selectedSeasonNumbers(seasons, true); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("with specials = %v", got)
	}
	if got := selectedSeasonNumbers(seasons, false); !slices.Equal(got, []int{1}) {
		t.Fatalf("without specials = %v", got)
	}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/tv/42/season/0" {
			_, _ = writer.Write([]byte(`{"episodes":[{"name":"Special","season_number":0,"episode_number":1}]}`))
			return
		}
		http.Error(writer, `{"status_message":"season unavailable"}`, http.StatusBadRequest)
	}))
	defer server.Close()
	client := tmdb.NewWithHTTPClient("token", server.URL, server.Client())

	episodes, err := loadShowEpisodes(context.Background(), client, 42, []int{0, 1}, "en-US")
	if err == nil || episodes != nil {
		t.Fatalf("partial import should return no episodes: episodes=%#v err=%v", episodes, err)
	}
}

func TestNamingReferenceTablesCoverCompatibleSyntax(t *testing.T) {
	movie := namingReferenceRows(settings.NamingAdvanced, media.Movie)
	episode := namingReferenceRows(settings.NamingAdvanced, media.Episode)

	for _, syntax := range []string{"{n}", "{ny}", "{y}", "{primaryTitle}", "{tmdbid}"} {
		if !hasNamingSyntax(movie, syntax) {
			t.Errorf("movie reference is missing %s", syntax)
		}
	}
	for _, syntax := range []string{"{n}", "{ny}", "{y}", "{s}", "{e}", "{sxe}", "{s00e00}", "{t}", "{primaryTitle}", "{tmdbid}"} {
		if !hasNamingSyntax(episode, syntax) {
			t.Errorf("episode reference is missing %s", syntax)
		}
	}
	for _, method := range media.AdvancedTemplateMethods() {
		for kind, rows := range map[string][]namingSyntaxRow{"movie": movie, "episode": episode} {
			if !slices.ContainsFunc(rows, func(row namingSyntaxRow) bool {
				return strings.Contains(row.Syntax, "."+method+"(")
			}) {
				t.Errorf("%s reference is missing %s", kind, method)
			}
		}
	}
	for _, syntax := range []string{
		`{" ($y)"}`,
		`$y or ${y}`,
		`{n.space('.').lower()}`,
		`{y ? " ($y)" : ""}`,
		`!  &&  ||  ==  !=`,
		`'text' or "text"`,
		`/pattern/`,
		`3`,
	} {
		if !hasNamingSyntax(movie, syntax) || !hasNamingSyntax(episode, syntax) {
			t.Errorf("advanced references are missing %s", syntax)
		}
	}

	if !hasNamingSyntax(namingReferenceRows(settings.NamingSimple, media.Movie), "{title}") {
		t.Error("simple movie reference is missing {title}")
	}
	if !hasNamingSyntax(namingReferenceRows(settings.NamingSimple, media.Episode), "{series}") {
		t.Error("simple episode reference is missing {series}")
	}

	table := newNamingReferenceTable(func() []namingSyntaxRow { return movie })
	rows, columns := table.Length()
	if rows != len(movie) || columns != 4 || !table.ShowHeaderRow || table.StickyRowCount != 0 {
		t.Fatalf("reference table = %dx%d, header %t, sticky rows %d", rows, columns, table.ShowHeaderRow, table.StickyRowCount)
	}
	header := table.CreateHeader()
	table.UpdateHeader(widget.TableCellID{Row: -1, Col: 0}, header)
	if header.(*widget.Label).Text != "Syntax" {
		t.Fatalf("first header = %q", header.(*widget.Label).Text)
	}
}

func TestAdvancedTemplateEntryAcceptsAndDismissesCompletions(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Advanced template")
	entry := newAdvancedTemplateEntry(media.Movie, func() bool { return true })
	window.SetContent(entry)
	window.Show()
	t.Cleanup(window.Close)

	test.Type(entry, "{n.")
	if entry.Text != "{n." || len(entry.completions) != len(media.AdvancedTemplateMethods()) {
		t.Fatalf("typing changed text or missed completions: text=%q completions=%d", entry.Text, len(entry.completions))
	}
	if entry.popup == nil || !entry.popup.Visible() ||
		!strings.Contains(entry.completionButtons[0].Text, "String") ||
		!strings.Contains(entry.completionButtons[0].Text, "{n.acronym()}") {
		t.Fatal("completion popup should show return type and compact example")
	}

	for range 8 {
		entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	}
	if entry.completionScroll == nil || entry.completionScroll.Offset.Y == 0 {
		t.Fatal("keyboard navigation should scroll the selected completion into view")
	}
	for range 8 {
		entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	}
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if entry.Text != "{n.after()" || entry.CursorTextOffset() != len([]rune("{n.after(")) {
		t.Fatalf("accepted completion = %q at %d", entry.Text, entry.CursorTextOffset())
	}
	if entry.signature == nil || entry.signature.Name != "after" || entry.signature.ActiveParameter != 0 {
		t.Fatalf("signature after completion = %#v", entry.signature)
	}

	entry.SetText("{n.")
	entry.CursorColumn = len([]rune(entry.Text))
	entry.refreshAssist()
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if entry.Text != "{n." || entry.popup != nil || len(entry.completions) != 0 {
		t.Fatalf("escape changed text or kept popup: text=%q completions=%d", entry.Text, len(entry.completions))
	}

	entry.SetText("prefix {pr} suffix")
	entry.CursorColumn = 10
	entry.refreshAssist()
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if entry.Text != "prefix {primaryTitle} suffix" {
		t.Fatalf("completion replaced unrelated text: %q", entry.Text)
	}
}

func TestAdvancedTemplateEntryAcceptsFocusedCanvasTyping(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Advanced template")
	entry := newAdvancedTemplateEntry(media.Movie, func() bool { return true })
	window.SetContent(entry)
	window.Show()
	t.Cleanup(window.Close)

	mouse := &desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: fyne.NewPos(1, 1)},
		Button:     desktop.MouseButtonPrimary,
	}
	entry.MouseDown(mouse)
	entry.MouseUp(mouse)
	if window.Canvas().Focused() != entry {
		t.Fatal("clicking the template entry did not focus it")
	}
	window.Canvas().Focused().TypedRune('{')
	if window.Canvas().Focused() == nil {
		t.Fatal("opening completions stole focus from the template entry")
	}
	window.Canvas().Focused().TypedRune('n')
	window.Canvas().Focused().TypedRune('.')

	if entry.Text != "{n." {
		t.Fatalf("focused canvas typing = %q, want %q", entry.Text, "{n.")
	}
}

func TestAdvancedTemplateEntryMouseCompletionPlacesCursor(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Advanced template")
	entry := newAdvancedTemplateEntry(media.Movie, func() bool { return true })
	window.SetContent(entry)
	window.Show()
	t.Cleanup(window.Close)

	var cursorMoves []int
	entry.Entry.OnCursorChanged = func() {
		cursorMoves = append(cursorMoves, entry.CursorTextOffset())
		entry.cursorChanged()
	}
	test.Type(entry, "{n.acr")
	cursorMoves = nil
	test.Tap(entry.completionButtons[0])
	if entry.Text != "{n.acronym()" || entry.CursorTextOffset() != len([]rune("{n.acronym()")) {
		t.Fatalf("no-argument completion = %q at %d", entry.Text, entry.CursorTextOffset())
	}
	if len(cursorMoves) == 0 || cursorMoves[len(cursorMoves)-1] != entry.CursorTextOffset() {
		t.Fatalf("rendered cursor did not move to accepted no-argument completion: %v", cursorMoves)
	}

	entry.SetText("{n.aft")
	entry.CursorColumn = len([]rune(entry.Text))
	entry.refreshAssist()
	cursorMoves = nil
	test.Tap(entry.completionButtons[0])
	if entry.Text != "{n.after()" || entry.CursorTextOffset() != len([]rune("{n.after(")) {
		t.Fatalf("argument completion = %q at %d", entry.Text, entry.CursorTextOffset())
	}
	if len(cursorMoves) == 0 || cursorMoves[len(cursorMoves)-1] != entry.CursorTextOffset() {
		t.Fatalf("rendered cursor did not move inside accepted argument completion: %v", cursorMoves)
	}

	entry.SetText(`{" ($y.`)
	entry.CursorColumn = len([]rune(entry.Text))
	entry.refreshAssist()
	replace := slices.IndexFunc(entry.completions, func(completion media.AdvancedTemplateCompletion) bool {
		return completion.Name == "replace"
	})
	if replace < 0 {
		t.Fatal("replace completion missing from integer interpolation")
	}
	test.Tap(entry.completionButtons[replace])
	if entry.Text != `{" ($y.replace()` || entry.signature == nil || entry.signature.Name != "replace" {
		t.Fatalf("interpolation completion = %q with signature %#v", entry.Text, entry.signature)
	}
}

func TestAdvancedTemplateEntryFiltersAndTracksSignatureParameters(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Advanced template")
	entry := newAdvancedTemplateEntry(media.Movie, func() bool { return true })
	window.SetContent(entry)
	window.Show()
	t.Cleanup(window.Close)

	test.Type(entry, "{n.repl")
	names := make([]string, len(entry.completions))
	for index, completion := range entry.completions {
		names[index] = completion.Name
	}
	if !slices.Equal(names, []string{"replace", "replaceAll"}) {
		t.Fatalf("filtered completions = %v", names)
	}

	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyTab})
	if entry.Text != "{n.replace()" || entry.CursorTextOffset() != len([]rune("{n.replace(")) {
		t.Fatalf("tab completion = %q at %d", entry.Text, entry.CursorTextOffset())
	}
	test.Type(entry, "'old', ")
	if entry.signature == nil || entry.signature.Name != "replace" || entry.signature.ActiveParameter != 1 {
		t.Fatalf("second parameter signature = %#v", entry.signature)
	}
	if len(entry.completions) != 0 {
		t.Fatalf("literal should not offer completions: %#v", entry.completions)
	}
	if entry.popup == nil || !strings.Contains(entry.signatureLabel.Text, "new") ||
		!strings.Contains(entry.signatureLabel.Text, "required") {
		t.Fatal("signature popup should highlight the required new parameter")
	}
	beforeEscape := entry.Text
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if entry.Text != beforeEscape || entry.popup != nil || entry.signature != nil {
		t.Fatal("escape should dismiss signature help without changing text")
	}
}

func hasNamingSyntax(rows []namingSyntaxRow, syntax string) bool {
	return slices.ContainsFunc(rows, func(row namingSyntaxRow) bool {
		return row.Syntax == syntax && row.Description != "" && row.Example != "" && row.Type != ""
	})
}

// newTestApplication builds an application with a configured TMDB token and
// its own rename journal.
func newTestApplication(t *testing.T) *Application {
	t.Helper()
	app := test.NewApp()
	t.Cleanup(app.Quit)
	store := settings.NewStore(app.Preferences())
	options := settings.Defaults()
	options.TMDBToken = "token"
	if err := store.Save(options); err != nil {
		t.Fatal(err)
	}
	return New(app, store, rename.NewManager(filepath.Join(t.TempDir(), "rename.json")))
}

func importTestEpisodes(t *testing.T, application *Application, showID int, name string, episodes ...tmdb.Episode) {
	t.Helper()
	if _, err := application.importEpisodes(tmdb.Show{ID: showID, Name: name}, episodes); err != nil {
		t.Fatal(err)
	}
}

func expectedRows(files []media.File) (paired, unpaired int) {
	paired, unpaired = -1, -1
	for index, file := range files {
		if file.IsEpisodePairing() {
			paired = index
		}
		if file.IsExpectedEpisode() {
			unpaired = index
		}
	}
	return paired, unpaired
}

func fileCellParts(object fyne.CanvasObject) (*canvas.Rectangle, *widget.Label) {
	objects := object.(*fyne.Container).Objects
	switch label := objects[1].(type) {
	case *tipLabel:
		return objects[0].(*canvas.Rectangle), &label.Label
	case *widget.Label:
		return objects[0].(*canvas.Rectangle), label
	default:
		panic(fmt.Sprintf("unexpected file cell label type %T", objects[1]))
	}
}

func findLabelWithText(object fyne.CanvasObject, text string) *widget.Label {
	if label, ok := object.(*widget.Label); ok && label.Text == text {
		return label
	}
	container, ok := object.(*fyne.Container)
	if !ok {
		return nil
	}
	for _, child := range container.Objects {
		if label := findLabelWithText(child, text); label != nil {
			return label
		}
	}
	return nil
}

func rgba(value color.Color) [4]uint32 {
	red, green, blue, alpha := value.RGBA()
	return [4]uint32{red, green, blue, alpha}
}

func TestFilesAddedDuringMatchAreKept(t *testing.T) {
	application := newTestApplication(t)
	requested, release := make(chan struct{}, 8), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requested <- struct{}{}
		<-release
		_, _ = writer.Write([]byte(`{"results":[]}`))
	}))
	defer server.Close()
	application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	application.clientToken = "token"
	directory := t.TempDir()
	first, second := filepath.Join(directory, "First.mkv"), filepath.Join(directory, "Second.mkv")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	application.addPaths([]string{first})
	<-requested
	application.addPaths([]string{second})
	close(release)

	application.tasks.Wait()

	if application.busy || len(application.files) != 2 {
		t.Fatalf("busy = %v, files = %#v", application.busy, application.files)
	}
	for _, file := range application.files {
		if file.Message != "no TMDB results" {
			t.Errorf("%s was not matched: %#v", file.Path, file)
		}
	}
}

func TestAddingAFolderThenItsLinkAddsNothing(t *testing.T) {
	application := newTestApplication(t)
	root := t.TempDir()
	target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	movie := filepath.Join(target, "Movie.2024.mkv")
	if err := os.WriteFile(movie, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create junction: %v: %s", err, output)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(link) })

	application.addPaths([]string{target})
	application.addPaths([]string{link})
	application.tasks.Wait()
	if len(application.files) != 1 || application.files[0].Path != movie {
		t.Fatalf("files = %#v, want only %s", application.files, movie)
	}
	if want := "Added 0 video file(s). 1 already in the list."; application.status.Text != want {
		t.Errorf("status = %q, want %q", application.status.Text, want)
	}
}

func TestReviewedChoiceSurvivesManualAndAutomaticMatching(t *testing.T) {
	application := newTestApplication(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search/movie":
			_, _ = writer.Write([]byte(`{"results":[
				{"id":1,"title":"Heat","release_date":"1986-11-13"},
				{"id":2,"title":"Heat","release_date":"1986-03-14"}
			]}`))
		case "/movie/2":
			_, _ = writer.Write([]byte(`{"id":2,"title":"Heat","release_date":"1986-03-14"}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	application.clientToken = "token"
	directory := t.TempDir()
	first, second := filepath.Join(directory, "Heat (1986).mkv"), filepath.Join(directory, "Second.mkv")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	application.addPaths([]string{first})
	application.tasks.Wait()
	if application.files[0].Status != media.Review {
		t.Fatalf("first match = %#v, want review", application.files[0])
	}
	application.files = matcher.New(application.client).ResolveGroup(context.Background(), application.files, []int{0},
		application.files[0].Candidates[1], application.settings.Load())

	check := func(step string) {
		t.Helper()
		application.tasks.Wait()
		for _, file := range application.files {
			if file.Path == first && (file.Status != media.Ready || file.Candidate.ID != 2) {
				t.Errorf("%s: status = %s, candidate = %d, want the reviewed choice", step, file.Status, file.Candidate.ID)
			}
		}
	}
	reviewed := append([]media.File(nil), application.files...)
	application.matchOrCancel()
	check("manual match")

	application.files = reviewed
	application.addPaths([]string{second})
	check("automatic match")
	if len(application.files) != 2 {
		t.Fatalf("files = %#v, want both", application.files)
	}
}

func TestReviewOpenDuringMatchIsKept(t *testing.T) {
	t.Run("selected before the match ends", func(t *testing.T) { testReviewOpenDuringMatch(t, false) })
	t.Run("selected after the match ends", func(t *testing.T) { testReviewOpenDuringMatch(t, true) })
}

func testReviewOpenDuringMatch(t *testing.T, matchFirst bool) {
	t.Helper()
	application := newTestApplication(t)
	options := application.settings.Load()
	options.SortMatchedByStatus = true
	if err := application.settings.Save(options); err != nil {
		t.Fatal(err)
	}
	application.window.Show()
	t.Cleanup(application.window.Close)
	requested, release := make(chan struct{}, 8), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requested <- struct{}{}
		<-release
		if request.URL.Query().Get("query") == "Heat" {
			_, _ = writer.Write([]byte(`{"results":[
				{"id":1,"title":"Heat","release_date":"1986-11-13"},
				{"id":2,"title":"Heat","release_date":"1986-03-14"}
			]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"results":[]}`))
	}))
	defer server.Close()
	application.client = tmdb.NewWithHTTPClient("token", server.URL, server.Client())
	application.clientToken = "token"
	directory := t.TempDir()
	reviewed, added := filepath.Join(directory, "Heat (1986).mkv"), filepath.Join(directory, "Alien.mkv")
	if err := os.WriteFile(added, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	application.files = []media.File{{
		Path: reviewed, Parsed: media.Parse(reviewed), Status: media.Review,
		Candidates: []media.Candidate{
			{ID: 1, Kind: media.Movie, Title: "Heat", Year: 1986},
			{ID: 2, Kind: media.Movie, Title: "Heat", Year: 1986},
		},
	}}
	application.selected = 0
	application.selectedRows = map[int]bool{0: true}
	application.reviewSelected()

	application.addPaths([]string{added})
	<-requested
	if matchFirst {
		close(release)
		application.tasks.Wait()
	}
	test.Tap(overlayButton(t, application, "Select"))
	for deadline := time.Now().Add(5 * time.Second); application.window.Canvas().Overlays().Top() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("Review stayed open")
		}
		time.Sleep(time.Millisecond)
	}
	if !matchFirst {
		close(release)
	}
	application.tasks.Wait()

	if len(application.files) != 2 || application.files[0].Path != added || application.files[0].Status != media.Unmatched {
		t.Fatalf("files = %#v, want the unmatched file sorted first", application.files)
	}
	if file := application.files[1]; file.Path != reviewed || file.Status != media.Ready || file.Candidate.ID != 1 {
		t.Fatalf("%s: status = %s, candidate = %d, want the reviewed choice", file.Path, file.Status, file.Candidate.ID)
	}
}

func TestRenameOffersPendingRecoveryFirst(t *testing.T) {
	application := newTestApplication(t)
	application.window.Show()
	t.Cleanup(application.window.Close)
	directory := t.TempDir()
	original, staged := filepath.Join(directory, "old.mkv"), filepath.Join(directory, "filegot-1.tmp")
	if err := os.WriteFile(staged, []byte("movie"), 0o644); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "rename.json")
	content, err := json.Marshal(map[string]any{
		"version": 2, "state": "pending", "mode": "apply",
		"operations": []map[string]string{{"from": original, "temp": staged, "to": filepath.Join(directory, "new.mkv")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, content, 0o600); err != nil {
		t.Fatal(err)
	}
	application.renamer = rename.NewManager(journal)
	application.files = []media.File{{
		Path: filepath.Join(directory, "other.mkv"), Proposed: "Other.mkv", Status: media.Ready,
	}}

	application.showHistory()
	if !dialogShows(application, "interrupted rename") {
		t.Fatal("recovery was not offered before showing the history")
	}
	overlays := application.window.Canvas().Overlays()
	overlays.Remove(overlays.Top())

	application.confirmRename()

	if !dialogShows(application, "interrupted rename") {
		t.Fatal("recovery was not offered before renaming")
	}
	confirmDialog(t, application)
	if _, err := os.Stat(original); err != nil || application.renamer.HasPendingRecovery() {
		t.Fatalf("recovery did not restore the file: %v", err)
	}
}

// confirmDialog taps the highlighted button, whose text depends on the locale.
func confirmDialog(t *testing.T, application *Application) {
	t.Helper()
	overlay := application.window.Canvas().Overlays().Top()
	if overlay == nil {
		t.Fatal("no dialog is open")
	}
	for _, object := range test.LaidOutObjects(overlay) {
		if button, ok := object.(*widget.Button); ok && button.Importance == widget.HighImportance {
			test.Tap(button)
			return
		}
	}
	t.Fatal("dialog has no highlighted button")
}
