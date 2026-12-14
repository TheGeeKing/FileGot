package media

import (
	"fmt"
	"strings"
)

// LibraryFolders returns the folders, outermost first, that hold candidate below
// its library root: "Title (Year)" for a movie, and "Series (Year)" then
// "Season NN" for an episode. A year that is unknown is left out.
func LibraryFolders(candidate Candidate) ([]string, error) {
	year := candidate.Year
	if candidate.Kind == Episode {
		year = candidate.SeriesYear
	}
	// Truncate the title first so that a long one does not lose the year.
	name := Sanitize(candidate.Title, 200)
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("no usable folder name for title %q", candidate.Title)
	}
	if year != 0 {
		name = fmt.Sprintf("%s (%d)", name, year)
	}
	switch candidate.Kind {
	case Movie:
		return []string{name}, nil
	case Episode:
		return []string{name, fmt.Sprintf("Season %02d", candidate.Season)}, nil
	default:
		return nil, fmt.Errorf("unsupported media kind %q", candidate.Kind)
	}
}
