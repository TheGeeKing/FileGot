package ui

import (
	"strings"

	"github.com/TheGeeKing/FileGot/internal/matcher"
	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

// tvProvider returns the client that the settings select for series.
func (application *Application) tvProvider(options settings.Settings) matcher.TVProvider {
	if options.TVProvider == media.ProviderTVmaze {
		return application.tvmaze
	}
	return application.tmdbClient(options.TMDBToken)
}

// matcher returns an engine that knows every provider, since a match keeps its
// own whatever the settings select.
func (application *Application) matcher(options settings.Settings) *matcher.Matcher {
	return matcher.New(application.tmdbClient(options.TMDBToken), application.tvmaze)
}

func providerLabels() []string {
	var labels []string
	for _, provider := range media.Providers() {
		labels = append(labels, provider.Label())
	}
	return labels
}

func providerLabeled(label string) media.Provider {
	for _, provider := range media.Providers() {
		if provider.Label() == label {
			return provider
		}
	}
	return media.ProviderTMDB
}

// posterURL completes the path of a TMDB poster. TVmaze gives complete URLs.
func posterURL(path string) string {
	if strings.HasPrefix(path, "https://") {
		return path
	}
	return "https://image.tmdb.org/t/p/w154" + path
}
