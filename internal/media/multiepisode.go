package media

import (
	"regexp"
	"strings"
)

// maxEpisodesPerFile bounds a range so that a typo such as E01-E90 never turns
// into a large metadata request.
const maxEpisodesPerFile = 10

var (
	episodeMarkerPattern = regexp.MustCompile(`(?i)s(\d{1,2})[\s._-]*e(\d{1,4})|(?:^|[^a-z0-9])(\d{1,2})x(\d{1,3})`)

	// The following patterns continue a marker and are anchored where it ends.
	nextEpisodePattern  = regexp.MustCompile(`(?i)^([\s._-]*)(?:s(\d{1,2})[\s._-]*)?e(\d{1,4})`)
	rangeEndPattern     = regexp.MustCompile(`^(-)()(\d{2,3})`)
	nextXEpisodePattern = regexp.MustCompile(`(?i)^([\s._]*-[\s._]*)(\d{1,2})x(\d{1,3})`)
	brokenPattern       = regexp.MustCompile(`(?i)^(?:-?e(?:$|[\s._-])|\s*(?:[^\pL\pN\s._-]|to\s)\s*(?:s\d{1,2})?e\d|-\d{1,2}x\d)`)
	brokenXPattern      = regexp.MustCompile(`(?i)^(?:x\d|-\d{2,3}(?:$|[^a-z0-9])|[^\pL\pN]+\d{1,2}x\d{2}(?:$|[^a-z0-9]))`)
)

type multiEpisode struct {
	start    int // where the marker begins in the name
	season   int
	episodes []int
	problem  string // why the file cannot be matched
}

// findMultiEpisode looks for a marker naming several episodes: a chain such as
// S01E01E02, or an inclusive range such as S01E01-E03, S01E01-03 or 1x01-1x03.
func findMultiEpisode(name string) (multiEpisode, bool) {
	for _, marker := range episodeMarkerPattern.FindAllStringSubmatchIndex(name, -1) {
		xForm := marker[2] < 0
		seasonAt, episodeAt := 2, 4
		if xForm {
			seasonAt, episodeAt = 6, 8
		}
		found := multiEpisode{
			start:    marker[0],
			season:   atoi(name[marker[seasonAt]:marker[seasonAt+1]]),
			episodes: []int{atoi(name[marker[episodeAt]:marker[episodeAt+1]])},
		}
		if found.continueFrom(name[marker[1]:], xForm) {
			return found, true
		}
	}
	return multiEpisode{}, false
}

// continueFrom reads the episodes following the first one and reports whether
// the marker names more than a single episode.
func (found *multiEpisode) continueFrom(rest string, xForm bool) bool {
	first, last := found.episodes[0], 0
	ranged, several := false, false
	fail := func(problem string) bool {
		found.episodes, found.problem = nil, problem
		return true
	}
	for {
		var match []string
		if xForm {
			match = nextXEpisodePattern.FindStringSubmatch(rest)
		} else {
			match = nextEpisodePattern.FindStringSubmatch(rest)
			if match == nil {
				// A bare number such as -03 must end there, unlike -720p.
				match = rangeEndPattern.FindStringSubmatch(rest)
				if match != nil && startsAlphanumeric(rest[len(match[0]):]) {
					match = nil
				}
			}
		}
		if match == nil {
			broken := brokenPattern
			if xForm {
				broken = brokenXPattern
			}
			if broken.MatchString(rest) {
				return fail("malformed multi-episode numbering")
			}
			break
		}
		several = true
		rest = rest[len(match[0]):]
		if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
			return fail("malformed multi-episode numbering")
		}
		if match[2] != "" && atoi(match[2]) != found.season {
			return fail("episodes from different seasons in one file are not supported")
		}
		isRange := strings.Contains(match[1], "-")
		// A file holds either a chain or one range, never both.
		if ranged || isRange && len(found.episodes) > 1 {
			return fail("malformed multi-episode numbering")
		}
		if isRange {
			ranged, last = true, atoi(match[3])
		} else {
			found.episodes = append(found.episodes, atoi(match[3]))
		}
	}
	if !several {
		return false
	}
	if first < 1 {
		return fail("malformed multi-episode numbering")
	}
	count := len(found.episodes)
	if ranged {
		if last <= first {
			return fail("multi-episode range does not ascend")
		}
		count = last - first + 1
	}
	if count > maxEpisodesPerFile {
		return fail("too many episodes in one file")
	}
	for episode := first + 1; ranged && episode <= last; episode++ {
		found.episodes = append(found.episodes, episode)
	}
	for index := 1; index < len(found.episodes); index++ {
		if found.episodes[index] <= found.episodes[index-1] {
			return fail("chained episodes do not ascend")
		}
	}
	return true
}

func startsAlphanumeric(value string) bool {
	if value == "" {
		return false
	}
	character := value[0] | 0x20
	return character >= 'a' && character <= 'z' || value[0] >= '0' && value[0] <= '9'
}
