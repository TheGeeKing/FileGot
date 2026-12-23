// Package tv holds the series metadata that every TV provider returns.
package tv

import "github.com/TheGeeKing/FileGot/internal/media"

// Show is a series. The JSON names are those of TMDB, whose client decodes into
// these types directly; other clients convert their own responses.
type Show struct {
	// Provider is the source of ID.
	Provider     media.Provider `json:"-"`
	ID           int            `json:"id"`
	Name         string         `json:"name"`
	OriginalName string         `json:"original_name"`
	FirstAirDate string         `json:"first_air_date"`
	// PosterPath is a path below the TMDB image server, or a complete URL.
	PosterPath       string  `json:"poster_path"`
	Overview         string  `json:"overview"`
	OriginalLanguage string  `json:"original_language"`
	Genres           []Genre `json:"genres"`
}

// ExternalIDs are the IDs a show has in other databases, empty when unknown.
type ExternalIDs struct {
	IMDB string `json:"imdb_id"`
	TVDB int    `json:"tvdb_id"`
}

type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Season struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	SeasonNumber int    `json:"season_number"`
	EpisodeCount int    `json:"episode_count"`
}

type Episode struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	OriginalName  string `json:"original_name"`
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	ShowEpisode   int    `json:"-"`
	AirDate       string `json:"air_date"`
	Overview      string `json:"overview"`
}
