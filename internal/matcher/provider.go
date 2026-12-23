package matcher

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tv"
)

// TVProvider is a source of series and episodes. The language and the adult
// filter are wishes: a provider without them ignores them.
type TVProvider interface {
	// Provider names the source of the IDs that the other methods use.
	Provider() media.Provider
	SearchTV(ctx context.Context, query string, year int, language string, adult bool) ([]tv.Show, error)
	ShowDetails(ctx context.Context, id int, language string) (tv.Show, error)
	ShowSeasons(ctx context.Context, id int, language string) ([]tv.Season, error)
	SeasonEpisodes(ctx context.Context, id, season int, language string) ([]tv.Episode, error)
}

// aliasSource is a provider whose search finds shows by names that its results
// leave out.
type aliasSource interface {
	ShowAliases(ctx context.Context, id int) ([]string, error)
}

func (matcher *Matcher) tvProvider(wanted media.Provider) (TVProvider, error) {
	for _, provider := range matcher.tvProviders {
		if provider.Provider() == wanted {
			return provider, nil
		}
	}
	return nil, fmt.Errorf("TV provider %s is not available", wanted.Label())
}

// searchShows returns the shows that provider finds, as candidates for parsed.
func searchShows(
	ctx context.Context, provider TVProvider, parsed media.Parsed, options settings.Settings,
) ([]media.Candidate, error) {
	results, err := provider.SearchTV(ctx, parsed.Query, parsed.Year, options.Language, options.IncludeAdult)
	if err != nil {
		return nil, err
	}
	candidates := make([]media.Candidate, 0, len(results))
	for _, result := range results {
		candidates = append(candidates, showCandidate(result, parsed, options))
	}
	return candidates, nil
}

// aliasSource returns the selected TV provider if its shows have aliases.
func (matcher *Matcher) aliasSource(wanted media.Provider) (aliasSource, bool) {
	provider, err := matcher.tvProvider(wanted)
	if err != nil {
		return nil, false
	}
	source, ok := provider.(aliasSource)
	return source, ok
}

// addAliases completes the candidates of an automatic search for parsed with
// their other names when none has the wanted title, since that takes a request
// for each of them. It leaves out shows of another year than the wanted one,
// which no alias can make a match. It adds the rest all or none: an alias only
// settles a match if no other show is known to share it.
func (matcher *Matcher) addAliases(
	ctx context.Context, parsed media.Parsed, candidates []media.Candidate, options settings.Settings,
) {
	source, ok := matcher.aliasSource(options.TVProvider)
	if !ok || slices.ContainsFunc(candidates, func(candidate media.Candidate) bool {
		return candidateMatches(parsed, candidate)
	}) {
		return
	}
	aliases := make([][]string, len(candidates))
	for index, candidate := range candidates {
		if !yearMatches(parsed, candidate) {
			continue
		}
		var err error
		if aliases[index], err = source.ShowAliases(ctx, candidate.ID); err != nil {
			return
		}
	}
	for index := range candidates {
		candidates[index].Aliases = aliases[index]
	}
}

// WithAliases completes the show chosen in Review with its other names, which
// EpisodeGroupIndices compares with related files. searched are the titles that
// led to candidates. Like in an automatic search, aliases only count if none of
// the candidates has such a title. The choice stays as it is if they fail to load.
func (matcher *Matcher) WithAliases(
	ctx context.Context, choice media.Candidate, candidates []media.Candidate, searched []media.Parsed,
) media.Candidate {
	source, ok := matcher.aliasSource(choice.Provider)
	if !ok || choice.Kind != media.Episode || len(choice.Aliases) > 0 || len(searched) == 0 {
		return choice
	}
	for _, parsed := range searched {
		if slices.ContainsFunc(candidates, func(candidate media.Candidate) bool {
			return candidateMatches(parsed, candidate)
		}) {
			return choice
		}
	}
	if aliases, err := source.ShowAliases(ctx, choice.ID); err == nil {
		choice.Aliases = aliases
	}
	return choice
}

// linker is a provider that links its shows to other databases.
type linker interface {
	ShowExternalIDs(ctx context.Context, id int) (tv.ExternalIDs, error)
	// LookupShow finds the show with an IMDb or TheTVDB ID, if there is one.
	LookupShow(ctx context.Context, identifier media.Identifier, language string) (tv.Show, bool, error)
}

// ownIDs reports which IDs in a path the selected provider resolves itself. TMDB
// also finds IMDb and TheTVDB ones, and reports those it does not know.
func ownIDs(source media.IDSource, provider media.Provider) bool {
	return (source == media.TVMAZE) == (provider == media.ProviderTVmaze)
}

// linkIdentifiers finds the shows that foreign IDs in the paths of episodes lead
// to at the selected provider, looking up each ID once. An ID is left out when
// that fails for any reason; its files are then searched by title.
func (matcher *Matcher) linkIdentifiers(
	ctx context.Context, files []media.File, options settings.Settings, semaphore chan struct{},
) map[media.Identifier]media.Candidate {
	links := make(map[media.Identifier]media.Candidate)
	started := make(map[media.Identifier]bool)
	var mutex sync.Mutex
	var wait sync.WaitGroup
	for _, file := range files {
		identifier, hinted := media.IDHint(file.Path)
		if !hinted || started[identifier] || ownIDs(identifier.Source, options.TVProvider) ||
			file.Parsed.Kind != media.Episode || file.Imported || file.Reviewed.ID != 0 {
			continue
		}
		started[identifier] = true
		wait.Go(func() {
			withLimit(ctx, semaphore, func() {
				if show, found := matcher.linkShow(ctx, identifier, options); found {
					mutex.Lock()
					defer mutex.Unlock()
					links[identifier] = showCandidate(show, media.Parsed{}, options)
				}
			})
		})
	}
	wait.Wait()
	return links
}

// linkShow finds the show of a foreign ID at the selected provider. An ID of
// another TV provider goes through the external IDs listed there.
func (matcher *Matcher) linkShow(
	ctx context.Context, identifier media.Identifier, options settings.Settings,
) (tv.Show, bool) {
	target, ok := matcher.linker(options.TVProvider)
	if !ok {
		return tv.Show{}, false
	}
	identifiers := []media.Identifier{identifier}
	if identifier.Source == media.TMDB || identifier.Source == media.TVMAZE {
		origin, ok := matcher.linker(media.ParseProvider(string(identifier.Source)))
		id, err := strconv.Atoi(identifier.Value)
		if !ok || err != nil {
			return tv.Show{}, false
		}
		external, err := origin.ShowExternalIDs(ctx, id)
		if err != nil {
			return tv.Show{}, false
		}
		identifiers = nil
		if external.IMDB != "" {
			identifiers = append(identifiers, media.Identifier{Source: media.IMDB, Value: external.IMDB})
		}
		if external.TVDB != 0 {
			identifiers = append(identifiers, media.Identifier{Source: media.TVDB, Value: strconv.Itoa(external.TVDB)})
		}
	}
	for _, identifier := range identifiers {
		if show, found, err := target.LookupShow(ctx, identifier, options.Language); err == nil && found {
			return show, true
		}
	}
	return tv.Show{}, false
}

func (matcher *Matcher) linker(wanted media.Provider) (linker, bool) {
	provider, err := matcher.tvProvider(wanted)
	if err != nil {
		return nil, false
	}
	found, ok := provider.(linker)
	return found, ok
}
