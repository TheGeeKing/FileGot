package media

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// Only the plural takes an E, since Today's Special E05 is a show.
	specialNumberPattern = regexp.MustCompile(`(?i)^(.*?)(?:^|[\s._-]+)(?:special[\s._-]*#?|specials[\s._-]*[#e]?)(\d{1,3})`)
	specialLabelPattern  = regexp.MustCompile(`(?i)^(.*?)[\s._]-[\s._]+specials?`)
	seasonZeroPattern    = regexp.MustCompile(`(?i)[\s._-]+s00(?:$|[\s._-]+)`)
	labelDashPattern     = regexp.MustCompile(`^[\s._]+-(?:$|[\s._])`)
	joinedFolderPattern  = regexp.MustCompile(`(?i)^(.*[^\s._-])[\s._]+-[\s._]+specials`)
	specialsTitlePattern = regexp.MustCompile(`(?i)^(?:(.*\S)\s+)?specials$`)
)

// parseSpecial reads the specials, season 0, that no SxxExx or 1x02 marker
// identifies: those with a Special label, and any file of a specials folder.
// Without a number the episode is left at 0, for Review.
func parseSpecial(path, base string) (Parsed, bool) {
	season, inSeason := parentSeason(path)
	inSpecials := inSeason && season == 0

	if parsed, ok := parseSpecialLabel(path, base, inSpecials); ok {
		return parsed, true
	}
	if !inSpecials {
		return Parsed{}, false
	}

	if match := showEpisodePattern.FindStringSubmatchIndex(base); match != nil {
		query, year := episodeTitleAndYear(base[match[2]:match[3]], 0)
		return numberedSpecial(path, query, year, base[match[4]:match[5]], base[match[5]:]), true
	}
	if match := bareEpisodePattern.FindStringSubmatch(base); match != nil {
		return numberedSpecial(path, "", 0, match[1], ""), true
	}
	// An ID in the filename tells which movie it is.
	if _, identified := identifierIn(base); identified {
		return Parsed{}, false
	}
	query, year := parentFallback(path, "", 0)
	if query == "" {
		query, year = filenameTitleAndYear(base)
	}
	return Parsed{Kind: Episode, Query: query, Year: year}, true
}

// parseSpecialLabel reads a label such as Special 1 or S00. Special is also an
// ordinary title word, so it is a label only where a title is unlikely.
func parseSpecialLabel(path, base string, inSpecials bool) (Parsed, bool) {
	marker := showEpisodePattern.FindStringSubmatchIndex(base)
	// In Show E05 - Special 1, the marker is the number.
	afterMarker := func(label int) bool { return marker != nil && marker[4] < label }

	seasonZero := seasonZeroPattern.FindStringIndex(base)
	if match := specialNumberPattern.FindStringSubmatchIndex(base); match != nil && !afterMarker(match[3]) {
		title, number, rest := base[:match[3]], base[match[4]:match[5]], base[match[5]:]
		apart := labelDashPattern.MatchString(base[match[3]:])
		label := strings.ToLower(base[match[3]:match[4]])
		allowed := true
		if seasonZero != nil && seasonZero[0] < match[4] {
			// As in Show S00 Special 1, unlike Show S00 Christmas Special 1.
			apart = true
			allowed = seasonZero[1] >= match[3]
			title = base[:seasonZero[0]]
		}
		query, year := filenameTitleAndYear(title)
		if inSpecials {
			// In Show - Christmas Special 2, the number only counts those.
			allowed = allowed && (query == "" || apart || namesFolderShow(path, query))
		} else {
			// Special 26 and Today's Special 2 are movies.
			marked := apart || number[0] == '0' || strings.Contains(label, "specials") || strings.Contains(label, "#")
			allowed = allowed && marked && query != "" && !hasYear(rest)
		}
		if allowed && !startsAlphanumeric(rest) && (number[0] == '0' || endsLabel(rest)) {
			return numberedSpecial(path, query, year, number, rest), true
		}
	}

	if seasonZero != nil && !afterMarker(seasonZero[0]) {
		if query, year := filenameTitleAndYear(base[:seasonZero[0]]); query != "" {
			return Parsed{Kind: Episode, Query: query, Year: year}, true
		}
	}
	if match := specialLabelPattern.FindStringSubmatchIndex(base); match != nil && !afterMarker(match[3]) {
		rest := base[match[1]:]
		query, year := filenameTitleAndYear(base[:match[3]])
		// Movie (1991) - Special may be an edition of the movie.
		edition := year > 0 && !labelDashPattern.MatchString(rest) || hasYear(rest)
		if query != "" && endsLabel(rest) && (inSpecials || !edition) {
			return Parsed{Kind: Episode, Query: query, Year: year}, true
		}
	}
	return Parsed{}, false
}

func namesFolderShow(path, title string) bool {
	hints := ParentHints(path)
	return len(hints) > 0 && strings.EqualFold(hints[0].Query, title)
}

func hasYear(value string) bool {
	_, year := titleAndYear(value)
	return year > 0
}

// numberedSpecial is the special with the given number. rest is what follows the
// number in the name, which may hold more episodes.
func numberedSpecial(path, query string, year int, number, rest string) Parsed {
	query, year = parentFallback(path, query, year)
	parsed := Parsed{Kind: Episode, Query: query, Year: year, Episode: atoi(number)}
	several := multiEpisode{episodes: []int{parsed.Episode}}
	if several.continueFrom(rest, false) {
		parsed.MultiEpisode, parsed.Episodes, parsed.Problem = true, several.episodes, several.problem
		if len(several.episodes) == 0 {
			parsed.Episode = 0
		}
	}
	return parsed
}

// endsLabel reports whether a label ends where rest starts: only release tags or
// a year follow, or a dash that introduces the episode title.
func endsLabel(rest string) bool {
	if labelDashPattern.MatchString(rest) {
		return true
	}
	if startsAlphanumeric(rest) {
		return false
	}
	title, _ := titleAndYear(rest)
	return title == ""
}

// IsSpecialsFolder reports whether a folder is named Specials alone. Unlike Season
// 0, it may hold the specials of several shows.
func IsSpecialsFolder(folder string) bool {
	return strings.EqualFold(trimAmbiguousTag(cleanTitle(filepath.Base(folder))), "specials")
}

// joinedSpecialsShow returns the first part of a folder name such as
// Show - Specials. Without the dash, Specials may belong to the title.
func joinedSpecialsShow(folder string) (string, bool) {
	name := filepath.Base(folder)
	match := joinedFolderPattern.FindStringSubmatchIndex(name)
	if match == nil || !endsLabel(name[match[1]:]) {
		return "", false
	}
	return name[:match[3]], true
}

func holdsSpecials(folder string) bool {
	_, joined := joinedSpecialsShow(folder)
	return joined || IsSpecialsFolder(folder)
}

// InRegularSeasonFolder reports whether path is directly inside a folder such as
// Season 1.
func InRegularSeasonFolder(path string) bool {
	season, ok := parentSeason(path)
	return ok && season > 0
}

// FullSpecialsTitle returns parsed with the word Specials that Parse dropped from
// the title in the filename, for a show whose title does end with it.
func FullSpecialsTitle(path string, parsed Parsed) (Parsed, bool) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	for _, pattern := range []*regexp.Regexp{seasonEpisodePattern, xEpisodePattern} {
		match := pattern.FindStringSubmatch(base)
		if match == nil {
			continue
		}
		title, _ := filenameTitleAndYear(match[1])
		if shortened, _ := episodeTitleAndYear(match[1], parsed.Season); shortened == "" || shortened == title {
			return parsed, false
		}
		parsed.Query = title
		return parsed, true
	}
	return parsed, false
}

// episodeTitleAndYear is filenameTitleAndYear for the name before an episode
// marker. It drops the Specials label of a special, as in Show - Specials - S00E01,
// but keeps it in a title such as The Specials.
func episodeTitleAndYear(value string, season int) (string, int) {
	title, year := filenameTitleAndYear(value)
	if season != 0 {
		return title, year
	}
	if match := specialsTitlePattern.FindStringSubmatch(title); match != nil && !strings.EqualFold(match[1], "the") {
		title = match[1]
	}
	return title, year
}
