package media

import "fmt"

// DefaultSpecialsFolder holds the specials of a show unless another of
// SpecialsFolders is chosen.
const DefaultSpecialsFolder = "Season 00"

// SpecialsFolders returns the names that the folder of a show's specials can
// have. The parser reads all of them as season 0.
func SpecialsFolders() []string {
	return []string{DefaultSpecialsFolder, "Season 0", "Specials"}
}

// LibraryFolders returns the folders, outermost first, that hold candidate below
// its library root: "Title (Year)" for a movie, and "Series (Year)" then
// "Season NN" for an episode, or specialsFolder for a special. A year that is
// unknown is left out.
func LibraryFolders(candidate Candidate, specialsFolder string) ([]string, error) {
	name, err := libraryTitle(candidate, "")
	if err != nil {
		return nil, err
	}
	switch candidate.Kind {
	case Movie:
		return []string{name}, nil
	case Episode:
		if candidate.Season == 0 {
			return []string{name, specialsFolder}, nil
		}
		return []string{name, fmt.Sprintf("Season %02d", candidate.Season)}, nil
	default:
		return nil, fmt.Errorf("unsupported media kind %q", candidate.Kind)
	}
}

// libraryTitle is the sanitized "Title (Year)" of a movie or series, followed
// by suffix.
func libraryTitle(candidate Candidate, suffix string) (string, error) {
	if Sanitize(candidate.Title, 0) == "" {
		return "", fmt.Errorf("no usable folder name for title %q", candidate.Title)
	}
	return Sanitize(titleWithYear(candidate)+suffix, 240), nil
}

// titleWithYear is "Title (Year)", still to be sanitized with what follows it:
// "Inc." only loses its dot at the end of a name. The title alone is shortened,
// so that a long one does not lose the rest.
func titleWithYear(candidate Candidate) string {
	year := candidate.Year
	if candidate.Kind == Episode {
		year = candidate.SeriesYear
	}
	name := candidate.Title
	if runes := []rune(name); len(runes) > 200 {
		name = string(runes[:200])
	}
	if year != 0 {
		name = fmt.Sprintf("%s (%d)", name, year)
	}
	return name
}
