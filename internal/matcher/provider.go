package matcher

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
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
	if source, ok := provider.(aliasSource); ok {
		addAliases(ctx, source, parsed, candidates)
	}
	return candidates, nil
}

// addAliases completes candidates with their other names when none has the
// wanted title, since that takes a request for each of them. It adds all or
// none: an alias only settles a match if no other show is known to share it.
func addAliases(ctx context.Context, source aliasSource, parsed media.Parsed, candidates []media.Candidate) {
	aliases := make([][]string, len(candidates))
	for _, candidate := range candidates {
		if candidateMatches(parsed, candidate) {
			return
		}
	}
	for index, candidate := range candidates {
		var err error
		if aliases[index], err = source.ShowAliases(ctx, candidate.ID); err != nil {
			return
		}
	}
	for index := range candidates {
		candidates[index].Aliases = aliases[index]
	}
}

// linkSource is a provider that knows the IDs its shows have in other databases.
type linkSource interface {
	LookupShow(ctx context.Context, identifier media.Identifier) (tv.Show, bool, error)
}

// link is the show an ID from a path leads to at the selected provider.
type link struct {
	candidate media.Candidate
	found     bool
	err       error
}

// linkIdentifiers looks up the foreign IDs in the paths of episodes, once each,
// when the selected provider is not the one that resolves them itself. An ID
// that leads nowhere is not found; its files are searched by title instead.
func (matcher *Matcher) linkIdentifiers(
	ctx context.Context, files []media.File, options settings.Settings, semaphore chan struct{},
) map[media.Identifier]link {
	links := make(map[media.Identifier]link)
	provider, err := matcher.tvProvider(options.TVProvider)
	source, ok := provider.(linkSource)
	if err != nil || !ok {
		return links
	}
	var mutex sync.Mutex
	var wait sync.WaitGroup
	for _, file := range files {
		identifier, hinted := media.IDHint(file.Path)
		if !hinted || identifier.Source == media.TVMAZE || file.Parsed.Kind != media.Episode ||
			file.Imported || file.Reviewed.ID != 0 {
			continue
		}
		mutex.Lock()
		_, started := links[identifier]
		if !started {
			links[identifier] = link{err: context.Canceled} // until it is looked up
		}
		mutex.Unlock()
		if started {
			continue
		}
		wait.Go(func() {
			withLimit(ctx, semaphore, func() {
				show, found, err := matcher.linkShow(ctx, source, identifier)
				mutex.Lock()
				defer mutex.Unlock()
				links[identifier] = link{showCandidate(show, media.Parsed{}, options), found, err}
			})
		})
	}
	wait.Wait()
	return links
}

// linkShow finds the show of identifier at source. A TMDB ID goes through the
// IDs that TMDB lists for the show, which takes a token.
func (matcher *Matcher) linkShow(
	ctx context.Context, source linkSource, identifier media.Identifier,
) (tv.Show, bool, error) {
	identifiers := []media.Identifier{identifier}
	if identifier.Source == media.TMDB {
		id, err := strconv.Atoi(identifier.Value)
		if err != nil {
			return tv.Show{}, false, nil
		}
		external, err := matcher.client.ShowExternalIDs(ctx, id)
		var refusal *tmdb.Error
		if errors.Is(err, tmdb.ErrNoToken) || errors.As(err, &refusal) && refusal.StatusCode == http.StatusNotFound {
			return tv.Show{}, false, nil
		}
		if err != nil {
			return tv.Show{}, false, err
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
		if show, found, err := source.LookupShow(ctx, identifier); found || err != nil {
			return show, found, err
		}
	}
	return tv.Show{}, false, nil
}

// checkIdentifier refuses a TVmaze ID from a path where TMDB is in use.
func checkIdentifier(kind media.Kind, options settings.Settings) error {
	if kind == media.Movie {
		return errors.New("the path has a TVmaze ID, but movies are matched with TMDB; choose the match in Review")
	}
	if options.TVProvider != media.ProviderTVmaze {
		return fmt.Errorf("the path has a TVmaze ID, but the selected TV provider is %s; "+
			"change the provider in Settings or choose the show in Review", options.TVProvider.Label())
	}
	return nil
}
