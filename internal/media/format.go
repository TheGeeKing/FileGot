package media

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	tokenPattern     = regexp.MustCompile(`\{[a-z_]+\}`)
	whitespace       = regexp.MustCompile(`\s+`)
	reservedBasename = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
)

var allowedTokens = map[Kind]map[string]struct{}{
	Movie: {
		"{title}": {}, "{year}": {}, "{tmdb_id}": {}, "{provider}": {}, "{provider_id}": {},
	},
	Episode: {
		"{series}": {}, "{series_year}": {}, "{season}": {}, "{episode}": {},
		"{episode_title}": {}, "{tmdb_id}": {}, "{provider}": {}, "{provider_id}": {},
	},
}

func ValidatePattern(kind Kind, pattern string) error {
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("%s pattern cannot be empty", kind)
	}
	for _, token := range tokenPattern.FindAllString(pattern, -1) {
		if _, ok := allowedTokens[kind][token]; !ok {
			return fmt.Errorf("token %s is not valid for %s names", token, kind)
		}
	}
	if strings.Contains(pattern, "{") || strings.Contains(pattern, "}") {
		stripped := tokenPattern.ReplaceAllString(pattern, "")
		if strings.Contains(stripped, "{") || strings.Contains(stripped, "}") {
			return fmt.Errorf("invalid token syntax")
		}
	}
	return nil
}

func Format(pattern, originalPath string, candidate Candidate) (string, error) {
	if err := ValidatePattern(candidate.Kind, pattern); err != nil {
		return "", err
	}
	if candidate.Provider != ProviderTMDB && strings.Contains(pattern, "{tmdb_id}") {
		return "", tmdbOnly("{tmdb_id}")
	}

	values := map[string]string{
		"{title}":         candidate.Title,
		"{year}":          number(candidate.Year),
		"{tmdb_id}":       number(candidate.ID),
		"{provider}":      candidate.Provider.Key(),
		"{provider_id}":   number(candidate.ID),
		"{series}":        candidate.Title,
		"{series_year}":   number(candidate.SeriesYear),
		"{season}":        fmt.Sprintf("%02d", candidate.Season),
		"{episode}":       episodeNumbers(candidate),
		"{episode_title}": candidate.EpisodeTitle,
	}
	name := pattern
	for token, value := range values {
		if value == "" {
			for _, brackets := range []string{"(" + token + ")", "[" + token + "]"} {
				name = strings.ReplaceAll(name, " "+brackets, "")
				name = strings.ReplaceAll(name, brackets, "")
			}
		}
		name = strings.ReplaceAll(name, token, value)
	}
	if tokenPattern.MatchString(name) {
		return "", fmt.Errorf("pattern contains unresolved tokens")
	}

	return finishName(name, originalPath)
}

// tmdbOnly refuses a TMDB token for a match of another provider, whose ID must
// not pass for a TMDB one.
func tmdbOnly(token string) error {
	return fmt.Errorf("%s is only available for TMDB matches; use {provider_id} for any provider", token)
}

// episodeNumbers renders the episodes of a file without the leading E: "03",
// "01-E03" for consecutive episodes, or "01E03" for separate ones, so that the
// new name names exactly the same episodes.
func episodeNumbers(candidate Candidate) string {
	episodes := candidate.Episodes
	if len(episodes) < 2 {
		return fmt.Sprintf("%02d", candidate.Episode)
	}
	if consecutive(episodes) {
		return fmt.Sprintf("%02d-E%02d", episodes[0], episodes[len(episodes)-1])
	}
	numbers := make([]string, len(episodes))
	for index, episode := range episodes {
		numbers[index] = fmt.Sprintf("%02d", episode)
	}
	return strings.Join(numbers, "E")
}

// seasonByEpisode renders the 1x form: "1x03", "1x01-1x03", or "1x01x03" for
// separate episodes, which FileGot deliberately does not read back.
func seasonByEpisode(candidate Candidate) string {
	episodes := candidate.Episodes
	if len(episodes) < 2 {
		return fmt.Sprintf("%dx%02d", candidate.Season, candidate.Episode)
	}
	if consecutive(episodes) {
		return fmt.Sprintf("%dx%02d-%dx%02d", candidate.Season, episodes[0],
			candidate.Season, episodes[len(episodes)-1])
	}
	name := strconv.Itoa(candidate.Season)
	for _, episode := range episodes {
		name += fmt.Sprintf("x%02d", episode)
	}
	return name
}

func consecutive(episodes []int) bool {
	return episodes[len(episodes)-1]-episodes[0] == len(episodes)-1
}

func finishName(name, originalPath string) (string, error) {
	extension := filepath.Ext(originalPath)
	name = Sanitize(name, 240-len([]rune(extension)))
	if name == "" {
		return "", fmt.Errorf("pattern produced an empty filename")
	}
	return name + extension, nil
}

func Sanitize(value string, maxRunes int) string {
	var builder strings.Builder
	for _, character := range value {
		if character < 32 || strings.ContainsRune(`<>:"/\|?*`, character) {
			builder.WriteRune(' ')
			continue
		}
		builder.WriteRune(character)
	}
	value = whitespace.ReplaceAllString(builder.String(), " ")
	value = strings.TrimRight(strings.TrimSpace(value), ". ")
	if reservedBasename.MatchString(value) {
		value = "_" + value
	}
	if maxRunes > 0 {
		runes := []rune(value)
		if len(runes) > maxRunes {
			runes = runes[:maxRunes]
			for len(runes) > 0 && unicode.IsSpace(runes[len(runes)-1]) {
				runes = runes[:len(runes)-1]
			}
			value = strings.TrimRight(string(runes), ". ")
		}
	}
	return value
}
