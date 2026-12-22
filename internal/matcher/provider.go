package matcher

import (
	"context"
	"fmt"
	"strings"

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
		candidates = append(candidates, showCandidate(provider.Provider(), result, parsed, options))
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

// checkIdentifier refuses an ID from a path that the provider in use for that
// kind does not know. Translating it, or using the other provider, would guess.
func checkIdentifier(kind media.Kind, identifier media.Identifier, options settings.Settings) error {
	ofTVmaze := identifier.Source == media.TVMAZE
	source := strings.ToUpper(string(identifier.Source))
	if ofTVmaze {
		source = media.ProviderTVmaze.Label()
	}
	switch {
	case kind == media.Movie && ofTVmaze:
		return fmt.Errorf("the path has a %s ID, but movies are matched with TMDB; choose the match in Review", source)
	case kind == media.Episode && ofTVmaze != (options.TVProvider == media.ProviderTVmaze):
		return fmt.Errorf(
			"the path has a %s ID, which the selected TV provider %s cannot use; "+
				"change the provider in Settings or choose the show in Review",
			source, options.TVProvider.Label())
	}
	return nil
}
