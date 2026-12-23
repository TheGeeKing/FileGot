package media

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	seasonEpisodePattern = regexp.MustCompile(`(?i)^(.*?)[\s._-]*s(\d{1,2})[\s._-]*e(\d{1,4})(?:\b|[\s._-])`)
	xEpisodePattern      = regexp.MustCompile(`(?i)^(.*?)[\s._-]+(\d{1,2})x(\d{1,3})(?:\b|[\s._-])`)
	showEpisodePattern   = regexp.MustCompile(`(?i)^(.*?)[\s._-]+e(\d{1,4})(?:$|[\s._-])`)
	bareEpisodePattern   = regexp.MustCompile(`^0*([1-9]\d{0,2})$`)
	leadingMarkerPattern = regexp.MustCompile(`(?i)^((\d{1,2})x(\d{1,3})|e0*([1-9]\d{0,3}))(?:\b|[\s._-])([\s._]*-)?`)
	yearPattern          = regexp.MustCompile(`(?:^|[\s._([{-])((?:19|20)\d{2})(?:$|[\s._)\]}-])`)
	seasonFolderPattern  = regexp.MustCompile(`(?i)^(?:(?:s(?:eason)?|saison)\s*(\d+)|(?:(?:s(?:eason)?|saison)\s*0+\s+)?specials)$`)
	bracketPattern       = regexp.MustCompile(`[\[\{][^\]\}]*[\]\}]`)
	emptyParenPattern    = regexp.MustCompile(`\(\s*\)`)
	idContainerPattern   = regexp.MustCompile(`\[[^\]]+\]|\{[^}]+\}|\([^)]*\)`)
	idMarkerPattern      = regexp.MustCompile(`(?i)^(?:(tmdb|tvdb|tvmaze)(?:id)?[-=]([1-9]\d*)|(?:imdb(?:id)?[-=])?(tt\d+))$`)
	spacePattern         = regexp.MustCompile(`\s+`)
)

type IDSource string

const (
	TMDB IDSource = "tmdb"
	TVDB IDSource = "tvdb"
	IMDB IDSource = "imdb"
	// TVMAZE is what {provider} writes for a TVmaze match.
	TVMAZE IDSource = "tvmaze"
)

type Identifier struct {
	Source IDSource
	Value  string
}

var releaseTags = map[string]struct{}{
	"2160p": {}, "1080p": {}, "720p": {}, "480p": {},
	"bluray": {}, "bdrip": {}, "brrip": {}, "webrip": {}, "webdl": {},
	"hdtv": {}, "dvdrip": {}, "remux": {}, "x264": {}, "x265": {}, "h264": {},
	"h265": {}, "hevc": {}, "av1": {}, "hdr": {}, "dv": {}, "aac": {}, "dts": {},
	"truehd": {}, "atmos": {},
	// Unambiguous scene language / audio tags (safe case-insensitive).
	"truefrench": {}, "vostfr": {}, "vof": {}, "vff": {}, "vfi": {}, "vfq": {}, "vf2": {},
	"dubbed": {}, "subbed": {},
}

// Release tags that are also ordinary title words, as in Madame Web or Dual.
// isAmbiguousTag decides from the context which one a token is.
var ambiguousTags = map[string]struct{}{"web": {}, "multi": {}, "dual": {}}

// Words that show the ambiguous tag before them is one, as in WEB-DL, Dual Audio
// or Web 10bit. They do not cut a title by themselves.
var ambiguousTagSuffixes = map[string]struct{}{
	"dl": {}, "rip": {}, "audio": {}, "sub": {}, "subs": {},
	"vf": {}, "vo": {}, "latino": {}, "uhd": {}, "4k": {}, "10bit": {}, "ac3": {},
}

// Language words that also appear in real titles. Only strip when the token is
// fully uppercase in the release name (e.g. FRENCH), not title case (French).
var uppercaseLanguageTags = map[string]struct{}{
	"french": {}, "english": {}, "german": {}, "italian": {}, "spanish": {},
	"japanese": {}, "korean": {}, "chinese": {}, "dutch": {}, "russian": {},
	"nordic": {}, "latin": {}, "portuguese": {}, "polish": {}, "swedish": {},
	"danish": {}, "norwegian": {}, "finnish": {}, "arabic": {}, "hindi": {},
}

func Parse(path string) Parsed {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

	if found, ok := findMultiEpisode(base); ok {
		query, year := episodeTitleAndYear(base[:found.start], found.season)
		query, year = parentFallback(path, query, year)
		parsed := Parsed{
			Kind: Episode, Query: query, Year: year, Season: found.season,
			Episodes: found.episodes, MultiEpisode: true, Problem: found.problem,
		}
		if len(found.episodes) > 0 {
			parsed.Episode = found.episodes[0]
		}
		return parsed
	}

	for _, pattern := range []*regexp.Regexp{seasonEpisodePattern, xEpisodePattern} {
		if match := pattern.FindStringSubmatch(base); match != nil {
			query, year := episodeTitleAndYear(match[1], atoi(match[2]))
			query, year = parentFallback(path, query, year)
			return Parsed{
				Kind:    Episode,
				Query:   query,
				Year:    year,
				Season:  atoi(match[2]),
				Episode: atoi(match[3]),
			}
		}
	}

	if parsed, ok := parseLeadingEpisode(path, base); ok {
		return parsed
	}

	if parsed, ok := parseSpecial(path, base); ok {
		return parsed
	}

	if match := showEpisodePattern.FindStringSubmatch(base); match != nil {
		query, year := filenameTitleAndYear(match[1])
		query, year = parentFallback(path, query, year)
		return Parsed{Kind: Episode, Query: query, Year: year, ShowEpisode: atoi(match[2])}
	}

	if match := bareEpisodePattern.FindStringSubmatch(base); match != nil {
		if hints := ParentHints(path); len(hints) > 0 {
			return Parsed{
				Kind: Episode, Query: hints[0].Query, Year: hints[0].Year,
				ShowEpisode: atoi(match[1]),
			}
		}
	}

	query, year := filenameTitleAndYear(base)
	return Parsed{Kind: Movie, Query: query, Year: year}
}

// parseLeadingEpisode reads a name that starts with its number, such as 1x02 or
// E05, and takes the show from the folder.
func parseLeadingEpisode(path, base string) (Parsed, bool) {
	match := leadingMarkerPattern.FindStringSubmatch(base)
	season, inSeason := parentSeason(path)
	hints := ParentHints(path)
	if match == nil || len(hints) == 0 && !inSeason {
		return Parsed{}, false
	}
	var show Parsed // unknown above a season folder without a parent
	if len(hints) > 0 {
		show = hints[0]
	}
	// A number that starts the title of the folder is a title, as in 10x10.
	if startsWithWord(show.Query, match[1]) {
		return Parsed{}, false
	}
	if dashed := match[5] != ""; !dashed {
		// So is one followed by a year or an ID, as in 10x10 (2018), or by the
		// real episode number, as in 3x3 Eyes E02.
		_, year := titleAndYear(base)
		_, identified := identifierIn(base)
		numbered := match[4] == "" && showEpisodePattern.MatchString(base)
		if year > 0 || identified || numbered {
			return Parsed{}, false
		}
	}

	parsed := Parsed{Kind: Episode, Query: show.Query, Year: show.Year}
	if match[4] == "" {
		parsed.Season, parsed.Episode = atoi(match[2]), atoi(match[3])
		return parsed, true
	}

	number := atoi(match[4])
	several := multiEpisode{season: season, episodes: []int{number}}
	parsed.MultiEpisode = several.continueFrom(base[len(match[1]):], false)
	switch {
	case parsed.MultiEpisode && !inSeason:
		parsed.Problem = "multi-episode numbering without a season is not supported"
	case parsed.MultiEpisode:
		parsed.Season, parsed.Episodes, parsed.Problem = season, several.episodes, several.problem
		if len(several.episodes) > 0 {
			parsed.Episode = several.episodes[0]
		}
	case inSeason:
		parsed.Season, parsed.Episode = season, number
	default:
		parsed.ShowEpisode = number
	}
	return parsed, true
}

func IDHint(path string) (Identifier, bool) {
	if identifier, ok := identifierIn(filepath.Base(path)); ok {
		return identifier, true
	}
	parent := filepath.Dir(filepath.Clean(path))
	for parent != "." && parent != filepath.Dir(parent) {
		if identifier, ok := identifierIn(filepath.Base(parent)); ok {
			return identifier, true
		}
		parent = filepath.Dir(parent)
	}
	return Identifier{}, false
}

func identifierIn(name string) (Identifier, bool) {
	for _, container := range idContainerPattern.FindAllString(name, -1) {
		marker := idMarkerPattern.FindStringSubmatch(container[1 : len(container)-1])
		if marker == nil {
			continue
		}
		if marker[3] != "" {
			return Identifier{Source: IMDB, Value: strings.ToLower(marker[3])}, true
		}
		return Identifier{Source: IDSource(strings.ToLower(marker[1])), Value: marker[2]}, true
	}
	return Identifier{}, false
}

// IsSeasonFolder reports whether a folder is named after a season alone, release
// tags aside, as in Season 1 [1080p] or Specials.
func IsSeasonFolder(folder string) bool {
	return seasonFolderPattern.MatchString(trimAmbiguousTag(cleanTitle(filepath.Base(folder))))
}

func ParentHints(path string) []Parsed {
	parent := filepath.Dir(filepath.Clean(path))
	// Season 1/Specials and Specials/Season 1 are a level deeper.
	if season, ok := parentSeason(path); ok && season == 0 && IsSeasonFolder(filepath.Dir(parent)) {
		parent = filepath.Dir(parent)
	}
	hints := make([]Parsed, 0, 2)
	for range 2 {
		if parent == "." || parent == filepath.Dir(parent) {
			break
		}
		folderName := filepath.Base(parent)
		if show, joined := joinedSpecialsShow(folderName); joined {
			folderName = show
		}
		name := cleanTitle(folderName)
		if folder := trimAmbiguousTag(name); folder != "" && !IsSeasonFolder(folderName) {
			query, year := titleAndYear(name)
			hints = append(hints, Parsed{Kind: Episode, Query: query, Year: year})
		}
		parent = filepath.Dir(parent)
	}
	return hints
}

func startsWithWord(title, word string) bool {
	first, _, _ := strings.Cut(title, " ")
	return strings.EqualFold(first, word)
}

// parentSeason is the season of a file directly inside a season folder, 0 for
// Specials and for a season folder inside it.
func parentSeason(path string) (int, bool) {
	if holdsSpecials(filepath.Dir(path)) {
		return 0, true
	}
	folder := trimAmbiguousTag(cleanTitle(filepath.Base(filepath.Dir(path))))
	match := seasonFolderPattern.FindStringSubmatch(folder)
	if match == nil {
		return 0, false
	}
	if holdsSpecials(filepath.Dir(filepath.Dir(path))) {
		return 0, true
	}
	return atoi(match[1]), true
}

// trimAmbiguousTag drops a last word such as Multi or Web, so that a folder
// named only Multi, or Season 1 Web, is not taken for a show.
func trimAmbiguousTag(name string) string {
	words := strings.Fields(name)
	if last := len(words) - 1; last >= 0 {
		if _, found := ambiguousTags[strings.ToLower(words[last])]; found {
			words = words[:last]
		}
	}
	return strings.Join(words, " ")
}

func parentFallback(path, query string, year int) (string, int) {
	if query != "" {
		return query, year
	}
	hints := ParentHints(path)
	if len(hints) == 0 {
		return query, year
	}
	return hints[0].Query, hints[0].Year
}

// filenameTitleAndYear is titleAndYear for a name that must hold a title, so a
// year alone is one, as in 1917.mkv. A folder named 2019 may just sort by year.
func filenameTitleAndYear(value string) (string, int) {
	title, year := titleAndYear(value)
	if title == "" && year > 0 {
		return strconv.Itoa(year), 0
	}
	return title, year
}

// titleAndYear takes the last year as the release year, since an earlier one
// belongs to the title, as in Blade Runner 2049 (2017).
func titleAndYear(value string) (string, int) {
	year, start, end := 0, 0, 0
	for offset := 0; ; {
		match := yearPattern.FindStringSubmatchIndex(value[offset:])
		if match == nil {
			break
		}
		// Stop right after the digits: one separator may be between two years.
		from, to := offset+match[2], offset+match[3]
		if candidate := atoi(value[from:to]); candidate <= time.Now().Year()+1 {
			year, start, end = candidate, from, to
		}
		offset = to
	}
	if year == 0 {
		return cleanTitle(value), 0
	}
	beforeYear := len(titleWords(strings.TrimRight(value[:start], " ._-([{")))
	if beforeYear == 0 {
		// The title follows the year, as in 2024 - Madame Web.
		beforeYear = noYear
	}
	return joinTitle(titleWords(value[:start]+" "+value[end:]), beforeYear), year
}

func cleanTitle(value string) string {
	return joinTitle(titleWords(value), noYear)
}

func titleWords(value string) []string {
	// Windows paths often store accents as NFD; TMDB search only matches NFC.
	value = norm.NFC.String(value)
	value = bracketPattern.ReplaceAllString(value, " ")
	value = emptyParenPattern.ReplaceAllString(value, " ")
	value = strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(value)

	return strings.Fields(value)
}

// noYear is the beforeYear of a name whose release year is unknown.
const noYear = -1

// joinTitle joins the words up to the first release tag. beforeYear is the
// number of words found before the release year.
func joinTitle(words []string, beforeYear int) string {
	for i, word := range words {
		trimmed := strings.Trim(word, " ._-")
		normalized := strings.ToLower(trimmed)
		if _, found := releaseTags[normalized]; found {
			words = words[:i]
			break
		}
		if _, found := uppercaseLanguageTags[normalized]; found && isUpperToken(trimmed) {
			words = words[:i]
			break
		}
		if isAmbiguousTag(words, i, beforeYear) {
			words = words[:i]
			break
		}
	}

	cleaned := strings.TrimSpace(spacePattern.ReplaceAllString(strings.Join(words, " "), " "))
	return strings.TrimSpace(emptyParenPattern.ReplaceAllString(cleaned, " "))
}

// isAmbiguousTag reports whether words[i] is a release tag that could also be a
// title word. It is one after the release year, when written like a tag (MULTi,
// or WEB in a name that is not all capitals), or when another tag follows it.
// Titles hardly ever have Multi after another word, so there it is always one.
func isAmbiguousTag(words []string, i, beforeYear int) bool {
	word := words[i]
	normalized := strings.ToLower(word)
	if _, found := ambiguousTags[normalized]; !found {
		return false
	}
	if beforeYear != noYear && i >= beforeYear || normalized == "multi" && i > 0 {
		return true
	}
	if isUpperToken(word) {
		title := strings.Join(words[:i], "")
		if beforeYear == noYear || title != "" && !isUpperToken(title) {
			return true
		}
	} else if word[1:] != strings.ToLower(word[1:]) {
		return true
	}
	next := i + 1
	return next < len(words) && next != beforeYear && continuesTag(words, next, beforeYear)
}

func continuesTag(words []string, i, beforeYear int) bool {
	word := strings.ToLower(words[i])
	for _, tags := range []map[string]struct{}{releaseTags, uppercaseLanguageTags, ambiguousTagSuffixes} {
		if _, found := tags[word]; found {
			return true
		}
	}
	return isAmbiguousTag(words, i, beforeYear)
}

func isUpperToken(value string) bool {
	hasLetter := false
	for _, r := range value {
		if !unicode.IsLetter(r) {
			continue
		}
		hasLetter = true
		if !unicode.IsUpper(r) {
			return false
		}
	}
	return hasLetter
}

func atoi(value string) int {
	number, _ := strconv.Atoi(value)
	return number
}
