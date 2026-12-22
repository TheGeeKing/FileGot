package media

import (
	"regexp"
	"strings"
)

var (
	// Only the plural takes an E, since Today's Special E05 is a show.
	specialNumberPattern = regexp.MustCompile(`(?i)^(.*?)(?:^|[\s._-]+)(?:special[\s._-]*#?|specials[\s._-]*[#e]?)(\d{1,3})`)
	specialLabelPattern  = regexp.MustCompile(`(?i)^(.*?)(?:[\s._]-[\s._]+specials?|[\s._-]+s00(?:$|[\s._-]))`)
	labelEndPattern      = regexp.MustCompile(`^[\s._]+-(?:$|[\s._])`)
	specialsTitlePattern = regexp.MustCompile(`(?i)^(?:(.*\S)\s+)?specials$`)
)

// parseSpecial reads the specials, season 0, that no SxxExx or 1x02 marker
// identifies: those with a numbered Special label, and any file of a specials
// folder. Special is also an ordinary title word, so without a number only a
// label set apart, as in Show - Special - Title, or S00 makes a file a special.
// Its episode is then left at 0, for Review.
func parseSpecial(path, base string) (Parsed, bool) {
	season, inSeason := parentSeason(path)
	inSpecials := inSeason && season == 0

	if match := specialNumberPattern.FindStringSubmatchIndex(base); match != nil {
		number, rest := base[match[4]:match[5]], base[match[5]:]
		query, year := filenameTitleAndYear(base[match[2]:match[3]])
		// Without a title before it, as in Special 26, the label is one itself.
		if (query != "" || inSpecials) && !startsAlphanumeric(rest) && (number[0] == '0' || endsLabel(rest)) {
			return numberedSpecial(path, query, year, number, rest), true
		}
	}
	if match := specialLabelPattern.FindStringSubmatchIndex(base); match != nil {
		s00 := !strings.Contains(strings.ToLower(base[match[3]:match[1]]), "special")
		query, year := filenameTitleAndYear(base[match[2]:match[3]])
		if query != "" && (s00 || endsLabel(base[match[1]:])) {
			return Parsed{Kind: Episode, Query: query, Year: year}, true
		}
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
	if labelEndPattern.MatchString(rest) {
		return true
	}
	if startsAlphanumeric(rest) {
		return false
	}
	title, _ := titleAndYear(rest)
	return title == ""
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
