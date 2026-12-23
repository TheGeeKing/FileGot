// Package plan turns matched files into the operations that rename or organize
// them. The window and the command line share it.
package plan

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/TheGeeKing/FileGot/internal/matcher"
	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

// Rename plans the renames of the matched files, leaving out those that already
// have their proposed name.
func Rename(files []media.File) []rename.Operation {
	operations := make([]rename.Operation, 0, len(files))
	for _, file := range files {
		if file.Path == "" || file.Status != media.Ready || filepath.Base(file.Path) == file.Proposed {
			continue
		}
		operations = append(operations, rename.Operation{
			From: file.Path, To: matcher.Destination(file),
			Provider: file.Candidate.Provider.Key(), ProviderID: file.Candidate.ID,
		})
	}
	return operations
}

// Organize plans the moves of the matched files into their libraries. skipped
// counts those that would move if their media type had a library folder.
func Organize(files []media.File, options settings.Settings) (operations []rename.Operation, skipped int, err error) {
	for _, file := range files {
		if file.Path == "" || file.Status != media.Ready || file.Candidate.ID == 0 || file.Proposed == "" {
			continue
		}
		root := options.LibraryRoot(file.Candidate.Kind)
		if root == "" {
			skipped++
			continue
		}
		folders, err := options.LibraryFolders(file.Candidate)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: %w", file.Path, err)
		}
		destination := filepath.Join(append(append([]string{root}, folders...), file.Proposed)...)
		// Already in place. Moving into the same folder cannot change the case of
		// its name, only that of the file.
		if rename.SamePath(filepath.Dir(file.Path), filepath.Dir(destination)) &&
			filepath.Base(file.Path) == file.Proposed {
			continue
		}
		operations = append(operations, rename.Operation{
			From: file.Path, To: destination, Root: filepath.Clean(root),
			Provider: file.Candidate.Provider.Key(), ProviderID: file.Candidate.ID,
		})
	}
	return operations, skipped, nil
}

// find returns the file that operation renames.
func find(files []media.File, operation rename.Operation) (media.File, bool) {
	for _, file := range files {
		if file.Path == operation.From {
			return file, true
		}
	}
	return media.File{}, false
}

// AddDates dates the operations when that is enabled, and returns how many have
// no usable date and so keep their timestamps.
func AddDates(operations []rename.Operation, files []media.File, options settings.Settings) int {
	if !options.SetFileDates {
		return 0
	}
	undated := 0
	for index := range operations {
		file, _ := find(files, operations[index])
		date := fileDate(file.Candidate)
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

// PendingMetadata returns the values to write into the renamed files when that
// is enabled, by original path.
func PendingMetadata(
	operations []rename.Operation, files []media.File, options settings.Settings,
) map[string]metadata.Values {
	if !options.WriteEmbeddedMetadata {
		return nil
	}
	pending := make(map[string]metadata.Values)
	for _, operation := range operations {
		if !metadata.Supported(operation.From) {
			continue
		}
		if file, ok := find(files, operation); ok {
			pending[operation.From] = EmbeddedMetadata(file, options.EmbeddedMetadataFields)
		}
	}
	return pending
}

// WriteMetadata writes the pending values into the renamed files, and returns
// the failures by original path. Once ctx is done, the rest fails.
func WriteMetadata(
	ctx context.Context,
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
		err := ctx.Err()
		if err == nil {
			err = write(operation.To, values)
		}
		if err != nil {
			failures[operation.From] = err
			writeErrors = append(writeErrors, fmt.Errorf("%s: %w", operation.To, err))
		}
	}
	return failures, writeErrors
}

// EmbeddedMetadata returns the values to write into a matched file.
func EmbeddedMetadata(file media.File, fields metadata.WriteFields) metadata.Values {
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
