package media

import "slices"

// Provider is the metadata source that gave a title and its ID. IDs of two
// providers are never comparable. The zero value is TMDB, the default.
type Provider string

const (
	ProviderTMDB   Provider = ""
	ProviderTVmaze Provider = "tvmaze"
)

// Providers lists the sources of TV metadata, the default first.
func Providers() []Provider {
	return []Provider{ProviderTMDB, ProviderTVmaze}
}

// ParseProvider reads what Key returns. An unknown key gives a provider that
// Known refuses.
func ParseProvider(key string) Provider {
	if key == ProviderTMDB.Key() {
		return ProviderTMDB
	}
	return Provider(key)
}

// Known reports whether FileGot has this provider.
func (provider Provider) Known() bool {
	return slices.Contains(Providers(), provider)
}

// Key is the name used in filenames and stored settings.
func (provider Provider) Key() string {
	if provider == ProviderTMDB {
		return "tmdb"
	}
	return string(provider)
}

// Label is the name shown to the user.
func (provider Provider) Label() string {
	switch provider {
	case ProviderTMDB:
		return "TMDB"
	case ProviderTVmaze:
		return "TVmaze"
	}
	return string(provider)
}

// TitleID returns the identity of the movie or series, not of the episode.
func (candidate Candidate) TitleID() TitleID {
	return TitleID{Provider: candidate.Provider, ID: candidate.ID, Kind: candidate.Kind}
}
