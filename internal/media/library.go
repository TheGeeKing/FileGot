package media

import "fmt"

// LibraryFolders returns the folders, outermost first, that hold candidate below
// its library root: "Title (Year)" for a movie, and "Series (Year)" then
// "Season NN" for an episode. A year that is unknown is left out.
func LibraryFolders(candidate Candidate) ([]string, error) {
	year := candidate.Year
	if candidate.Kind == Episode {
		year = candidate.SeriesYear
	}
	if Sanitize(candidate.Title, 0) == "" {
		return nil, fmt.Errorf("no usable folder name for title %q", candidate.Title)
	}
	// Shorten the title alone so that a long one does not lose the year, but
	// sanitize both together: "Inc." only loses its dot at the end of a name.
	name := candidate.Title
	if runes := []rune(name); len(runes) > 200 {
		name = string(runes[:200])
	}
	if year != 0 {
		name = fmt.Sprintf("%s (%d)", name, year)
	}
	name = Sanitize(name, 240)
	switch candidate.Kind {
	case Movie:
		return []string{name}, nil
	case Episode:
		return []string{name, fmt.Sprintf("Season %02d", candidate.Season)}, nil
	default:
		return nil, fmt.Errorf("unsupported media kind %q", candidate.Kind)
	}
}
