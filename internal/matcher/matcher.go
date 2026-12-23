package matcher

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/mediainfo"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tv"
)

var nonAlphanumeric = regexp.MustCompile(`[^\pL\pN]+`)

type Matcher struct {
	client      *tmdb.Client // movies, and details only TMDB has
	tvProviders []TVProvider
}

// New returns a matcher that takes series from TMDB or, when the settings or a
// match name one of them, from others.
func New(client *tmdb.Client, others ...TVProvider) *Matcher {
	return &Matcher{client: client, tvProviders: append([]TVProvider{client}, others...)}
}

func (matcher *Matcher) Match(ctx context.Context, input []media.File, options settings.Settings) []media.File {
	files := append([]media.File(nil), input...)
	semaphore := make(chan struct{}, 4)
	var wait sync.WaitGroup

	links := matcher.linkIdentifiers(ctx, files, options, semaphore)

	var tvGroups [][]int
	var movieIndices []int
	var hintedIndices []int
	var reviewedIndices []int
	settled := make(map[int]bool) // files whose title does not come from a search
	grouped := make(map[int]bool)
	for index := range files {
		if files[index].Imported || files[index].Status == media.Unsupported {
			continue
		}
		if files[index].Reviewed.ID != 0 {
			reviewedIndices = append(reviewedIndices, index)
			settled[index] = true
			continue
		}
		identifier, hinted := media.IDHint(files[index].Path)
		provider := options.TVProvider
		if files[index].Parsed.Kind == media.Movie {
			provider = media.ProviderTMDB
		}
		if _, linked := links[identifier]; hinted && (linked && files[index].Parsed.Kind == media.Episode ||
			ownIDs(identifier.Source, provider)) {
			hintedIndices = append(hintedIndices, index)
			settled[index] = true
			continue
		}
		if files[index].Parsed.Kind == media.Episode {
			if !grouped[index] {
				group := relatedEpisodeIndices(files, index)
				tvGroups = append(tvGroups, group)
				for _, member := range group {
					grouped[member] = true
				}
			}
			continue
		}
		movieIndices = append(movieIndices, index)
	}

	for _, index := range movieIndices {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			withLimit(ctx, semaphore, func() {
				candidates, err := matcher.Search(ctx, files[index].Parsed, options)
				if err != nil {
					setError(&files[index], err)
					return
				}
				applyCandidates(ctx, &files[index], candidates, options, matcher)
			})
		}(index)
	}

	for _, indices := range tvGroups {
		wait.Add(1)
		go func(indices []int) {
			defer wait.Done()
			// Files that only share a folder may be different shows, so each title
			// is searched on its own unless an earlier match covers it.
			for len(indices) > 0 {
				titled, others := splitByTitle(files, indices)
				candidates, selected, matchedParsed, automatic, err := matcher.searchEpisodeGroup(ctx, files, titled, options, semaphore)
				if automatic {
					var members []int
					members, others = splitByCandidate(files, indices, titled[0], selected, seasonFolderHints)
					for _, index := range members {
						if settled[index] {
							continue
						}
						files[index].Parsed.Query = matchedParsed.Query
						files[index].Parsed.Year = matchedParsed.Year
						withLimit(ctx, semaphore, func() {
							files[index] = matcher.Resolve(ctx, files[index], selected, options)
						})
					}
				} else {
					for _, index := range titled {
						if settled[index] {
							continue
						}
						files[index].Candidates = candidates
						if err == nil && files[index].Parsed.UnnumberedSpecial() {
							setUnnumberedSpecial(&files[index])
						} else if len(candidates) > 0 {
							files[index].Status = media.Review
							files[index].Message = "choose a " + options.TVProvider.Label() + " series"
						} else if err != nil {
							setError(&files[index], err)
						} else {
							files[index].Status = media.Unmatched
							files[index].Message = "no " + options.TVProvider.Label() + " results"
						}
					}
				}
				indices = others
			}
		}(indices)
	}

	wait.Wait()

	// Groups read their settled members, so these change only once groups are done.
	for _, index := range hintedIndices {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			withLimit(ctx, semaphore, func() {
				identifier, _ := media.IDHint(files[index].Path)
				candidate, linked := links[identifier]
				var err error
				if !linked || files[index].Parsed.Kind != media.Episode {
					candidate, err = matcher.LookupIdentifier(ctx, files[index].Parsed, identifier, options)
				}
				if err != nil {
					setError(&files[index], err)
					return
				}
				files[index] = matcher.Resolve(ctx, files[index], candidate, options)
			})
		}(index)
	}
	for _, index := range reviewedIndices {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			withLimit(ctx, semaphore, func() {
				files[index] = matcher.refreshReviewed(ctx, files[index], options)
			})
		}(index)
	}
	wait.Wait()
	return files
}

// refreshReviewed applies the current settings, such as the language, to the
// match chosen in Review, which stays with its provider. A failure only leaves a message on the file.
func (matcher *Matcher) refreshReviewed(ctx context.Context, file media.File, options settings.Settings) media.File {
	parsed := file.Parsed
	parsed.Kind = file.Reviewed.Kind
	if parsed.Kind == media.Episode {
		options.TVProvider = file.Reviewed.Provider
	}
	candidate, err := matcher.Lookup(ctx, parsed, file.Reviewed.ID, options)
	if err != nil {
		file.Message = "could not refresh the reviewed match: " + err.Error()
		return file
	}
	refreshed := matcher.Resolve(ctx, file, candidate, options)
	if refreshed.Status == media.Review {
		file.Message = refreshed.Message
		return file
	}
	if refreshed.Status != media.Ready {
		file.Message = "could not refresh the reviewed match: " + refreshed.Message
		return file
	}
	return refreshed
}

// Search returns the titles that a provider finds, without their aliases.
func (matcher *Matcher) Search(ctx context.Context, parsed media.Parsed, options settings.Settings) ([]media.Candidate, error) {
	switch parsed.Kind {
	case media.Movie:
		results, err := matcher.client.SearchMovies(ctx, parsed.Query, parsed.Year, options.Language, options.IncludeAdult)
		if err != nil {
			return nil, err
		}
		candidates := make([]media.Candidate, 0, len(results))
		for _, result := range results {
			candidates = append(candidates, movieCandidate(result, options))
		}
		return candidates, nil
	case media.Episode:
		provider, err := matcher.tvProvider(options.TVProvider)
		if err != nil {
			return nil, err
		}
		return searchShows(ctx, provider, parsed, options)
	default:
		return nil, fmt.Errorf("unsupported media kind %q", parsed.Kind)
	}
}

// Lookup returns the title with an ID of the provider that options select for
// its kind.
func (matcher *Matcher) Lookup(
	ctx context.Context,
	parsed media.Parsed,
	id int,
	options settings.Settings,
) (media.Candidate, error) {
	switch parsed.Kind {
	case media.Movie:
		result, err := matcher.client.MovieDetails(ctx, id, options.Language)
		return movieCandidate(result, options), err
	case media.Episode:
		provider, err := matcher.tvProvider(options.TVProvider)
		if err != nil {
			return media.Candidate{}, err
		}
		result, err := provider.ShowDetails(ctx, id, options.Language)
		return showCandidate(result, parsed, options), err
	default:
		return media.Candidate{}, fmt.Errorf("unsupported media kind %q", parsed.Kind)
	}
}

func (matcher *Matcher) LookupIdentifier(
	ctx context.Context,
	parsed media.Parsed,
	identifier media.Identifier,
	options settings.Settings,
) (media.Candidate, error) {
	if identifier.Source == media.TMDB || identifier.Source == media.TVMAZE {
		id, err := strconv.Atoi(identifier.Value)
		if err != nil {
			return media.Candidate{}, fmt.Errorf("invalid %s ID %q", identifier.Source, identifier.Value)
		}
		return matcher.Lookup(ctx, parsed, id, options)
	}
	source := "imdb_id"
	switch identifier.Source {
	case media.TVDB:
		source = "tvdb_id"
	case media.IMDB:
	default:
		return media.Candidate{}, fmt.Errorf("unsupported ID source %q", identifier.Source)
	}
	movies, shows, err := matcher.client.Find(ctx, identifier.Value, source, options.Language)
	if err != nil {
		return media.Candidate{}, err
	}
	if parsed.Kind == media.Movie && len(movies) > 0 {
		return movieCandidate(movies[0], options), nil
	}
	if parsed.Kind == media.Episode && len(shows) > 0 {
		return showCandidate(shows[0], parsed, options), nil
	}
	return media.Candidate{}, fmt.Errorf("%s ID %s has no matching %s", identifier.Source, identifier.Value, parsed.Kind)
}

func movieCandidate(result tmdb.Movie, options settings.Settings) media.Candidate {
	return media.Candidate{
		ID: result.ID, Kind: media.Movie, Title: chooseTitle(result.Title, result.OriginalTitle, options.PreferOriginalTitle),
		OriginalTitle: result.OriginalTitle, Year: dateYear(result.ReleaseDate),
		PosterPath: result.PosterPath, Overview: result.Overview,
		ReleaseDate: result.ReleaseDate,
	}
}

func showCandidate(result tv.Show, parsed media.Parsed, options settings.Settings) media.Candidate {
	return media.Candidate{
		Provider: result.Provider,
		ID:       result.ID, Kind: media.Episode, Title: chooseTitle(result.Name, result.OriginalName, options.PreferOriginalTitle),
		OriginalTitle: result.OriginalName, SeriesYear: dateYear(result.FirstAirDate),
		PosterPath: result.PosterPath, Overview: result.Overview,
		Season: parsed.Season, Episode: parsed.Episode,
		OriginalLanguage: result.OriginalLanguage,
	}
}

// ResolveGroup applies a candidate chosen in Review to the files at indices.
func (matcher *Matcher) ResolveGroup(
	ctx context.Context,
	input []media.File,
	indices []int,
	candidate media.Candidate,
	options settings.Settings,
) []media.File {
	files := append([]media.File(nil), input...)
	for _, index := range indices {
		if ctx.Err() != nil {
			return input
		}
		files[index] = matcher.Resolve(ctx, files[index], candidate, options)
		// Kept on failure too, so that a later match tries this choice again.
		files[index].Reviewed = candidate.TitleID()
	}
	if ctx.Err() != nil {
		return input
	}
	return files
}

// EpisodeGroupIndices returns the files that choosing candidate for selected
// also applies to: those with the same title, and those whose own title or
// folder names the candidate. A file whose path has an ID follows that ID,
// unless selected has the same one, and a file reviewed earlier keeps its
// choice, unless selected shares it. Any other ready file with another title
// keeps its match unless it is in a season folder of the candidate.
func EpisodeGroupIndices(files []media.File, selected int, candidate media.Candidate) []int {
	members, _ := splitByCandidate(files, relatedEpisodeIndices(files, selected), selected, candidate, media.ParentHints)
	title := parsedKey(files[selected].Parsed)
	selectedID, _ := media.IDHint(files[selected].Path)
	return slices.DeleteFunc(members, func(index int) bool {
		file := files[index]
		identifier, hinted := media.IDHint(file.Path)
		if hinted && identifier != selectedID ||
			file.Reviewed.ID != 0 && file.Reviewed != files[selected].Reviewed {
			return true
		}
		return !hinted && file.Reviewed.ID == 0 && file.Status == media.Ready &&
			hasFilenameTitle(file) && parsedKey(file.Parsed) != title &&
			!namesCandidate(file, candidate, seasonFolderHints)
	})
}

// namesCandidate reports whether the title of file, or one that folderHints
// returns for it, is candidate's.
func namesCandidate(file media.File, candidate media.Candidate, folderHints func(path string) []media.Parsed) bool {
	return slices.ContainsFunc(append(folderHints(file.Path), file.Parsed), func(parsed media.Parsed) bool {
		return candidateMatches(parsed, candidate)
	})
}

// splitByTitle separates the files with the same title as the first one.
func splitByTitle(files []media.File, indices []int) (titled, others []int) {
	title := parsedKey(files[indices[0]].Parsed)
	for position, index := range indices {
		if position == 0 || title != "" && parsedKey(files[index].Parsed) == title {
			titled = append(titled, index)
		} else {
			others = append(others, index)
		}
	}
	return titled, others
}

// splitByCandidate separates the files that are episodes of candidate, given
// that selected is one. folderHints returns the folder titles that may claim a
// file whatever its own title is.
func splitByCandidate(
	files []media.File,
	indices []int,
	selected int,
	candidate media.Candidate,
	folderHints func(path string) []media.Parsed,
) (members, others []int) {
	named := make(map[int]bool)
	titles := make(map[string]bool)
	for _, index := range indices {
		named[index] = index == selected || namesCandidate(files[index], candidate, folderHints)
		if named[index] {
			titles[parsedKey(files[index].Parsed)] = true
		}
	}
	delete(titles, "")
	for _, index := range indices {
		if named[index] || titles[parsedKey(files[index].Parsed)] {
			members = append(members, index)
		} else {
			others = append(others, index)
		}
	}
	return members, others
}

// relatedEpisodeIndices returns the episodes linked to selected by a title or a
// folder. They are not necessarily from the same show.
func relatedEpisodeIndices(files []media.File, selected int) []int {
	if selected < 0 || selected >= len(files) || files[selected].Parsed.Kind != media.Episode {
		return nil
	}
	group := []int{selected}
	seen := map[int]bool{selected: true}
	keys := episodeKeys(files[selected])

	// ponytail: O(n²) grouping is fine for review-sized batches; index keys if imports grow past thousands.
	for changed := true; changed; {
		changed = false
		for index, file := range files {
			if seen[index] || file.Imported || file.Status == media.Unsupported || file.Parsed.Kind != media.Episode {
				continue
			}
			if !sharesKey(keys, episodeKeys(file)) {
				continue
			}
			seen[index] = true
			group = append(group, index)
			for key := range episodeKeys(file) {
				keys[key] = struct{}{}
			}
			changed = true
		}
	}
	return group
}

func (matcher *Matcher) searchEpisodeGroup(
	ctx context.Context,
	files []media.File,
	indices []int,
	options settings.Settings,
	semaphore chan struct{},
) ([]media.Candidate, media.Candidate, media.Parsed, bool, error) {
	type searchResult struct {
		candidates []media.Candidate
		err        error
	}
	searched := make(map[string]searchResult)
	search := func(parsed media.Parsed) ([]media.Candidate, error) {
		key := parsedKey(parsed)
		result, done := searched[key]
		if !done {
			withLimit(ctx, semaphore, func() {
				result.candidates, result.err = matcher.Search(ctx, parsed, options)
				matcher.addAliases(ctx, parsed, result.candidates, options)
			})
			searched[key] = result
		}
		return result.candidates, result.err
	}
	seenQueries := make(map[string]struct{})
	seenCandidates := make(map[media.TitleID]struct{})
	var fromFolders, fromFilenames []media.Candidate
	var lastErr error
	for _, index := range indices {
		folders := media.ParentHints(files[index].Path)
		for position, parsed := range append(folders, files[index].Parsed) {
			parsed.Kind = media.Episode
			parsed.Season = files[index].Parsed.Season
			parsed.Episode = files[index].Parsed.Episode
			key := parsedKey(parsed)
			if key == "" {
				continue
			}
			if _, seen := seenQueries[key]; seen {
				continue
			}
			seenQueries[key] = struct{}{}
			var found []media.Candidate
			found, lastErr = search(parsed)
			if lastErr != nil {
				continue
			}
			if full, ok := media.FullSpecialsTitle(files[index].Path, parsed); ok && position == len(folders) {
				if others, err := search(full); err == nil {
					if selected, automatic := automaticCandidate(full, others); automatic {
						return others, selected, full, true, nil
					}
				}
			}
			if selected, automatic := automaticCandidate(parsed, found); automatic &&
				(position == len(folders) || !filenameDisagrees(files[index], parsed, selected, search)) {
				return found, selected, parsed, true, nil
			}
			for _, candidate := range found {
				if _, seen := seenCandidates[candidate.TitleID()]; !seen {
					seenCandidates[candidate.TitleID()] = struct{}{}
					if position < len(folders) {
						fromFolders = append(fromFolders, candidate)
					} else {
						fromFilenames = append(fromFilenames, candidate)
					}
				}
			}
		}
	}
	candidates := interleave(fromFilenames, fromFolders)
	if len(seasonFolderHints(files[indices[0]].Path)) > 0 {
		candidates = interleave(fromFolders, fromFilenames)
	}
	return candidates, media.Candidate{}, media.Parsed{}, false, lastErr
}

// interleave alternates between two lists, so that a long one does not push the
// other out of the few candidates a review shows.
func interleave(first, second []media.Candidate) []media.Candidate {
	var merged []media.Candidate
	for position := range max(len(first), len(second)) {
		if position < len(first) {
			merged = append(merged, first[position])
		}
		if position < len(second) {
			merged = append(merged, second[position])
		}
	}
	return merged
}

// seasonFolderHints returns the folder titles of a file in a season folder. That
// layout marks a show folder, so its title is trusted over the filename's. Several
// shows may share a Specials folder.
func seasonFolderHints(path string) []media.Parsed {
	if folder := filepath.Dir(path); !media.IsSeasonFolder(folder) || media.IsSpecialsFolder(folder) {
		return nil
	}
	return media.ParentHints(path)
}

// hasFilenameTitle reports whether the filename itself holds a title. Without
// one, the parsed title comes from a folder.
func hasFilenameTitle(file media.File) bool {
	parsed := media.Parse(filepath.Base(file.Path))
	return parsed.Kind == media.Episode && normalize(parsed.Query) != ""
}

// filenameDisagrees reports whether the filename's own title points to a show
// other than selected, which was found from the title of a folder.
func filenameDisagrees(
	file media.File,
	folder media.Parsed,
	selected media.Candidate,
	search func(media.Parsed) ([]media.Candidate, error),
) bool {
	own := file.Parsed
	sameTitle := normalize(own.Query) == normalize(folder.Query) && (own.Year == 0 || own.Year == folder.Year)
	if !hasFilenameTitle(file) || sameTitle || len(seasonFolderHints(file.Path)) > 0 {
		return false
	}
	found, err := search(own)
	if err != nil {
		return true
	}
	if exact, automatic := automaticCandidate(own, found); automatic {
		return exact.TitleID() != selected.TitleID()
	}
	return len(found) > 0 && !slices.ContainsFunc(found, func(candidate media.Candidate) bool {
		return candidate.TitleID() == selected.TitleID()
	})
}

func episodeKeys(file media.File) map[string]struct{} {
	keys := make(map[string]struct{})
	if key := parsedKey(file.Parsed); key != "" {
		keys[key] = struct{}{}
	}
	hints := media.ParentHints(file.Path)
	if len(hints) > 0 {
		hint := hints[0]
		if key := parsedKey(hint); key != "" {
			keys[key] = struct{}{}
		}
	}
	return keys
}

func parsedKey(parsed media.Parsed) string {
	query := normalize(parsed.Query)
	if query == "" {
		return ""
	}
	return query + "/" + strconv.Itoa(parsed.Year)
}

func sharesKey(left, right map[string]struct{}) bool {
	for key := range left {
		if _, found := right[key]; found {
			return true
		}
	}
	return false
}

func (matcher *Matcher) Resolve(ctx context.Context, file media.File, candidate media.Candidate, options settings.Settings) media.File {
	file.Candidates = nil
	candidate.Season = file.Parsed.Season
	candidate.Episode = file.Parsed.Episode
	candidate.Episodes = file.Parsed.Episodes

	if candidate.Kind == media.Episode {
		if file.Parsed.UnnumberedSpecial() {
			setUnnumberedSpecial(&file)
			return file
		}
		// The provider of the match, which may not be the selected one.
		provider, err := matcher.tvProvider(candidate.Provider)
		if err != nil {
			setError(&file, err)
			return file
		}
		if file.Parsed.ShowEpisode > 0 {
			season, episodeNumber, err := canonicalEpisode(ctx, provider, candidate.ID, file.Parsed.ShowEpisode, options.Language)
			if err != nil {
				setError(&file, err)
				return file
			}
			file.Parsed.Season = season
			file.Parsed.Episode = episodeNumber
			candidate.Season = season
			candidate.Episode = episodeNumber
		}
		episodes, err := provider.SeasonEpisodes(ctx, candidate.ID, candidate.Season, options.Language)
		if err != nil {
			setError(&file, err)
			return file
		}
		numbers := candidate.Episodes
		if len(numbers) == 0 {
			numbers = []int{candidate.Episode}
		}
		var titles, originalTitles, overviews []string
		for position, number := range numbers {
			index := slices.IndexFunc(episodes, func(episode tv.Episode) bool {
				return number > 0 && episode.EpisodeNumber == number
			})
			if index < 0 {
				setError(&file, fmt.Errorf("%s season %d has no episode %d", candidate.Provider.Label(), candidate.Season, number))
				return file
			}
			episode := episodes[index]
			title := chooseTitle(episode.Name, episode.OriginalName, options.PreferOriginalTitle)
			if title == "" {
				title = fmt.Sprintf("Episode %02d", number)
			}
			originalTitle := episode.OriginalName
			if options.WriteEmbeddedMetadata && candidate.Provider == media.ProviderTMDB &&
				originalTitle == "" && candidate.OriginalLanguage != "" {
				original, err := matcher.client.EpisodeDetails(
					ctx, candidate.ID, candidate.Season, number, candidate.OriginalLanguage,
				)
				if err == nil {
					originalTitle = original.OriginalName
				}
			}
			titles = append(titles, title)
			if originalTitle != "" {
				originalTitles = append(originalTitles, originalTitle)
			}
			if position == 0 {
				if candidate.Provider == media.ProviderTMDB {
					candidate.EpisodeTMDBID = episode.ID
				}
				candidate.AirDate = episode.AirDate
			}
			if episode.Overview != "" {
				overviews = append(overviews, episode.Overview)
			}
		}
		// A single TMDB episode ID would misidentify a file holding several.
		if len(numbers) > 1 {
			candidate.EpisodeTMDBID = 0
		}
		candidate.EpisodeTitle = strings.Join(titles, " + ")
		candidate.Overview = strings.Join(overviews, " ")
		candidate.OriginalEpisodeTitle = ""
		if len(originalTitles) == len(numbers) {
			candidate.OriginalEpisodeTitle = strings.Join(originalTitles, " + ")
		}
		if options.WriteEmbeddedMetadata {
			enrichEpisodeEmbedded(ctx, provider, matcher.client, &candidate, options)
		}
	}
	if candidate.Kind == media.Movie && options.WriteEmbeddedMetadata {
		enrichMovieEmbedded(ctx, matcher.client, &candidate, options)
	} else if candidate.Kind == media.Movie && options.SetFileDates {
		dates, err := matcher.client.MovieReleaseDates(ctx, candidate.ID, localeCountry(options.Language))
		if err == nil {
			setRegionalReleaseDate(&candidate, dates)
		}
	}

	if options.NamingMode == settings.NamingAdvanced &&
		media.AdvancedTemplateUsesTechnicalMetadata(templateFor(candidate.Kind, options)) {
		if file.Path == "" {
			setError(&file, fmt.Errorf("technical metadata requires a local media file"))
			return file
		}
		technical, err := mediainfo.Probe(ctx, options.MediaInfoExecutable, file.Path)
		if err != nil {
			setError(&file, err)
			return file
		}
		file.Technical = technical
	}
	proposed, err := options.FormatNameWithMetadata(file.Path, candidate, file.Technical)
	if err != nil {
		setError(&file, err)
		return file
	}
	file.Candidate = candidate
	file.Proposed = proposed
	file.Status = media.Ready
	file.Message = ""
	return file
}

func canonicalEpisode(
	ctx context.Context,
	provider TVProvider,
	seriesID, showEpisode int,
	language string,
) (int, int, error) {
	seasons, err := provider.ShowSeasons(ctx, seriesID, language)
	if err != nil {
		return 0, 0, err
	}
	sort.Slice(seasons, func(left, right int) bool {
		return seasons[left].SeasonNumber < seasons[right].SeasonNumber
	})

	label := provider.Provider().Label()
	remaining := showEpisode
	seen := make(map[int]struct{}, len(seasons))
	for _, season := range seasons {
		if season.SeasonNumber <= 0 {
			continue
		}
		if _, duplicate := seen[season.SeasonNumber]; duplicate {
			return 0, 0, fmt.Errorf("%s returned duplicate season %d", label, season.SeasonNumber)
		}
		seen[season.SeasonNumber] = struct{}{}

		episodes, err := provider.SeasonEpisodes(ctx, seriesID, season.SeasonNumber, language)
		if err != nil {
			return 0, 0, err
		}
		if season.EpisodeCount > 0 && len(episodes) != season.EpisodeCount {
			return 0, 0, fmt.Errorf(
				"%s season %d returned %d of %d episodes; cannot map show-wide episode %d",
				label, season.SeasonNumber, len(episodes), season.EpisodeCount, showEpisode,
			)
		}
		sort.Slice(episodes, func(left, right int) bool {
			return episodes[left].EpisodeNumber < episodes[right].EpisodeNumber
		})
		if remaining <= len(episodes) {
			episode := episodes[remaining-1]
			if episode.EpisodeNumber <= 0 {
				return 0, 0, fmt.Errorf("%s season %d has an invalid episode sequence", label, season.SeasonNumber)
			}
			return season.SeasonNumber, episode.EpisodeNumber, nil
		}
		remaining -= len(episodes)
	}
	return 0, 0, fmt.Errorf("%s series has no show-wide episode %d", label, showEpisode)
}

func enrichMovieEmbedded(ctx context.Context, client *tmdb.Client, candidate *media.Candidate, options settings.Settings) {
	country := localeCountry(options.Language)
	if details, err := client.MovieDetails(ctx, candidate.ID, options.Language); err == nil {
		candidate.Genre = joinGenreNames(details.Genres)
	}
	if dates, err := client.MovieReleaseDates(ctx, candidate.ID, country); err == nil {
		for _, release := range dates {
			if candidate.LawRating == "" && release.Certification != "" {
				candidate.LawRating = release.Certification
			}
		}
		setRegionalReleaseDate(candidate, dates)
	}
	if credits, err := client.MovieCredits(ctx, candidate.ID); err == nil {
		candidate.Directors, candidate.Writers, candidate.Actors = creditNames(credits, 5)
	}
}

// setRegionalReleaseDate prefers the regional theatrical date. Any other regional
// date only fills a gap: a country may list nothing but a much later disc.
func setRegionalReleaseDate(candidate *media.Candidate, dates []tmdb.ReleaseDate) {
	theatrical := slices.DeleteFunc(slices.Clone(dates), func(date tmdb.ReleaseDate) bool {
		return date.Type != 2 && date.Type != 3
	})
	if regional := preferredMovieReleaseDate(theatrical); regional != "" {
		candidate.ReleaseDate = regional
	} else if candidate.ReleaseDate == "" {
		candidate.ReleaseDate = preferredMovieReleaseDate(dates)
	}
}

func preferredMovieReleaseDate(dates []tmdb.ReleaseDate) string {
	bestDate := ""
	bestRank := -1
	for _, release := range dates {
		date := release.Date
		if len(date) >= 10 {
			date = date[:10]
		}
		if date == "" {
			continue
		}
		rank := movieReleaseDateRank(release.Type)
		if bestDate == "" || rank > bestRank || (rank == bestRank && date < bestDate) {
			bestDate = date
			bestRank = rank
		}
	}
	return bestDate
}

func movieReleaseDateRank(releaseType int) int {
	switch releaseType {
	case 3: // Theatrical
		return 6
	case 2: // Theatrical (limited)
		return 5
	case 4: // Digital
		return 4
	case 1: // Premiere
		return 3
	case 5: // Physical
		return 2
	case 6: // TV
		return 1
	default:
		return 0
	}
}

func enrichEpisodeEmbedded(
	ctx context.Context,
	provider TVProvider,
	client *tmdb.Client,
	candidate *media.Candidate,
	options settings.Settings,
) {
	if show, err := provider.ShowDetails(ctx, candidate.ID, options.Language); err == nil {
		candidate.Genre = joinGenreNames(show.Genres)
	}
	// Ratings and credits only come from TMDB, which needs an ID of its own.
	if candidate.Provider != media.ProviderTMDB {
		return
	}
	country := localeCountry(options.Language)
	if rating, err := client.ShowContentRatings(ctx, candidate.ID, country); err == nil {
		candidate.LawRating = rating
	}
	numbers := candidate.Episodes
	if len(numbers) == 0 {
		numbers = []int{candidate.Episode}
	}
	var crew tmdb.Credits
	for _, number := range numbers {
		if credits, err := client.EpisodeCredits(ctx, candidate.ID, candidate.Season, number); err == nil {
			crew.Crew = append(crew.Crew, credits.Crew...)
		}
	}
	candidate.Directors, candidate.Writers, _ = creditNames(crew, 0)
	if showCredits, err := client.ShowCredits(ctx, candidate.ID); err == nil {
		_, _, actors := creditNames(showCredits, 5)
		candidate.Actors = actors
	}
}

func joinGenreNames(genres []tmdb.Genre) string {
	names := make([]string, 0, len(genres))
	for _, genre := range genres {
		if name := strings.TrimSpace(genre.Name); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, "; ")
}

func creditNames(credits tmdb.Credits, actorLimit int) (directors, writers, actors []string) {
	seenDirector := map[string]bool{}
	seenWriter := map[string]bool{}
	for _, member := range credits.Crew {
		name := strings.TrimSpace(member.Name)
		if name == "" {
			continue
		}
		switch member.Job {
		case "Director":
			if !seenDirector[name] {
				seenDirector[name] = true
				directors = append(directors, name)
			}
		case "Writer", "Screenplay", "Story":
			if !seenWriter[name] {
				seenWriter[name] = true
				writers = append(writers, name)
			}
		}
	}
	for _, member := range credits.Cast {
		name := strings.TrimSpace(member.Name)
		if name == "" {
			continue
		}
		actors = append(actors, name)
		if actorLimit > 0 && len(actors) >= actorLimit {
			break
		}
	}
	return directors, writers, actors
}

func templateFor(kind media.Kind, options settings.Settings) string {
	if kind == media.Episode {
		return options.EpisodeTemplate
	}
	return options.MovieTemplate
}

func localeCountry(language string) string {
	if index := strings.LastIndex(language, "-"); index >= 0 {
		return strings.ToUpper(language[index+1:])
	}
	return ""
}

func applyCandidates(ctx context.Context, file *media.File, candidates []media.Candidate, options settings.Settings, matcher *Matcher) {
	file.Candidates = candidates
	selected, automatic := automaticCandidate(file.Parsed, candidates)
	if !automatic {
		if len(candidates) == 0 {
			file.Status = media.Unmatched
			file.Message = "no TMDB results"
		} else {
			file.Status = media.Review
			file.Message = "choose a TMDB match"
		}
		return
	}
	*file = matcher.Resolve(ctx, *file, selected, options)
}

func automaticCandidate(parsed media.Parsed, candidates []media.Candidate) (media.Candidate, bool) {
	var exact []media.Candidate
	for _, candidate := range candidates {
		if candidateMatches(parsed, candidate) {
			exact = append(exact, candidate)
		}
	}
	return first(exact), len(exact) == 1
}

func candidateMatches(parsed media.Parsed, candidate media.Candidate) bool {
	query := normalize(parsed.Query)
	if query == "" {
		return false
	}
	titleMatches := normalize(candidate.Title) == query || normalize(candidate.OriginalTitle) == query ||
		slices.ContainsFunc(candidate.Aliases, func(alias string) bool { return normalize(alias) == query })
	return titleMatches && yearMatches(parsed, candidate)
}

func yearMatches(parsed media.Parsed, candidate media.Candidate) bool {
	year := candidate.Year
	if parsed.Kind == media.Episode {
		year = candidate.SeriesYear
	}
	return parsed.Year == 0 || year == parsed.Year
}

func normalize(value string) string {
	value = strings.ToLower(nonAlphanumeric.ReplaceAllString(value, " "))
	return strings.Join(strings.Fields(value), " ")
}

func dateYear(value string) int {
	if len(value) < 4 {
		return 0
	}
	year, _ := strconv.Atoi(value[:4])
	return year
}

func chooseTitle(localized, original string, preferOriginal bool) string {
	if preferOriginal && original != "" {
		return original
	}
	if localized != "" {
		return localized
	}
	return original
}

func setError(file *media.File, err error) {
	file.Status = media.Error
	file.Message = err.Error()
	file.Proposed = ""
	// An imported row keeps the episode it stands for.
	if !file.Imported {
		file.Candidate = media.Candidate{}
	}
}

// setUnnumberedSpecial leaves the episode number to the user. Without candidates,
// Review asks for it, and lets the user choose a movie instead.
func setUnnumberedSpecial(file *media.File) {
	file.Candidate = media.Candidate{}
	file.Candidates = nil
	file.Proposed = ""
	file.Status = media.Review
	file.Message = "special without an episode number: enter it in Review"
}

func first(candidates []media.Candidate) media.Candidate {
	if len(candidates) == 0 {
		return media.Candidate{}
	}
	return candidates[0]
}

func withLimit(ctx context.Context, semaphore chan struct{}, work func()) {
	select {
	case semaphore <- struct{}{}:
		defer func() { <-semaphore }()
		work()
	case <-ctx.Done():
	}
}

func Destination(file media.File) string {
	return filepath.Join(filepath.Dir(file.Path), file.Proposed)
}
