package ui

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/TheGeeKing/FileGot/internal/media"
)

var sitePrefixPattern = regexp.MustCompile(`(?i)^www\s\S+\s[a-z]{2,4}\s+`)
var articlePrefixPattern = regexp.MustCompile(`(?i)^the\s+`)
var countrySuffixPattern = regexp.MustCompile(`(?i)[\s(]+(?:us|uk|au|nz)\)?$`)
var seasonSuffixPattern = regexp.MustCompile(`(?i)(?:^|\s)(?:s|season|saison)\s*\d+(?:\s.*)?$`)
var completeSuffixPattern = regexp.MustCompile(`(?i)(?:\sthe)?\scomplete(?:\s(?:series|collection))?$`)

type showRelation int

const (
	unknownShow showRelation = iota
	sameShow
	anotherShow
)

// relateShow reports whether local is known to belong to the show of expected.
// Only the user may pair a file of another show.
func relateShow(local, expected media.File) showRelation {
	// The parsed query of an expected episode keeps the localized title when the
	// original one is preferred for naming.
	names := []string{
		showTitleKey(expected.Candidate.Title),
		showTitleKey(expected.Candidate.OriginalTitle),
		showTitleKey(expected.Parsed.Query),
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" })
	if match := local.Candidate; match.ID != 0 {
		if match.TitleID() == expected.Candidate.TitleID() ||
			match.Provider != expected.Candidate.Provider && sameTitle(match, expected.Candidate, names) {
			return sameShow
		}
		return anotherShow
	}
	// Parsing the filename alone leaves out a title taken from a folder. Without an
	// episode number, the name may hold an episode title or a release code instead
	// of a show.
	title, repeatsEpisode := "", false
	own := media.Parse(filepath.Base(local.Path))
	// As in Specials/Show - Christmas Special 2, whose number only counts those.
	looseLabel := local.Parsed.UnnumberedSpecial() && !own.UnnumberedSpecial()
	if own.Kind == media.Episode && !looseLabel {
		title = showTitleKey(own.Query)
		number, err := strconv.Atoi(title)
		// As in 01 - S01E01 - Pilot.
		repeatsEpisode = err == nil && number == own.Episode
	}
	if slices.Contains(names, title) {
		return sameShow
	}
	if full, ok := media.FullSpecialsTitle(local.Path, local.Parsed); ok && slices.Contains(names, showTitleKey(full.Query)) {
		return sameShow
	}
	// Star.Trek.Voyager in a Star Trek folder is a spin-off, not an abbreviation.
	extends := slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(title, name) })
	if !extends && slices.Contains(names, showFolderKey(local.Path)) {
		return sameShow
	}
	// A folder that does not name the show may be any folder, such as Downloads.
	if title == "" || repeatsEpisode {
		return unknownShow
	}
	return anotherShow
}

// sameTitle compares a match with the show of another provider, which has the
// title keys names. Their IDs say nothing about each other.
func sameTitle(match, show media.Candidate, names []string) bool {
	if match.Kind != media.Episode ||
		match.SeriesYear != 0 && show.SeriesYear != 0 && match.SeriesYear != show.SeriesYear {
		return false
	}
	return slices.Contains(names, showTitleKey(match.Title)) ||
		slices.Contains(names, showTitleKey(match.OriginalTitle))
}

func namesAnotherShow(local, expected media.File) bool {
	return relateShow(local, expected) == anotherShow
}

// neverPairs reports whether automatic pairing must not consider local for
// expected: they are from different shows, or only one of them is a special.
func neverPairs(local, expected media.File) bool {
	return mixesSpecials(local, expected) || namesAnotherShow(local, expected)
}

// mixesSpecials reports whether only one of local and expected is a special. An
// S01E00 may be either, since other sources list some specials in a season.
func mixesSpecials(local, expected media.File) bool {
	parsed := local.Parsed
	if parsed.Kind != media.Episode || parsed.ShowEpisode > 0 {
		return false
	}
	if parsed.Season == 0 {
		return expected.Candidate.Season != 0
	}
	return parsed.Episode > 0 && expected.Candidate.Season == 0
}

// competesForExpected reports whether other, which has the same episode number or
// title as local, makes pairing local with expected ambiguous. A file of another
// show does not when local is known to belong to the right one.
func competesForExpected(other, local, expected media.File) bool {
	if mixesSpecials(other, expected) {
		return false
	}
	return !namesAnotherShow(other, expected) || relateShow(local, expected) != sameShow
}

// showFolderKey returns the title key of the nearest folder with a title, passing
// over folders such as Season 1 or 1080p.
func showFolderKey(path string) string {
	for parent := filepath.Dir(path); parent != path; path, parent = parent, filepath.Dir(parent) {
		for _, hint := range media.ParentHints(path) {
			if key := showTitleKey(completeSuffixPattern.ReplaceAllString(hint.Query, "")); key != "" {
				return key
			}
		}
	}
	return ""
}

// showTitleKey reduces a show title to what filenames keep of it. It parses the
// title like a filename, so that both lose the same years and release words.
func showTitleKey(title string) string {
	title = strings.NewReplacer("/", " ", `\`, " ", "&", " and ").Replace(title)
	title = media.Parse(title + " S01E01.mkv").Query
	title = sitePrefixPattern.ReplaceAllString(title, "")
	title = articlePrefixPattern.ReplaceAllString(title, "")
	title = seasonSuffixPattern.ReplaceAllString(title, "")
	title = countrySuffixPattern.ReplaceAllString(title, "")
	title = strings.NewReplacer("œ", "oe", "æ", "ae").Replace(strings.ToLower(title))
	return strings.Map(func(character rune) rune {
		if !isTitleWordRune(character) {
			return -1
		}
		return character
	}, norm.NFD.String(title))
}
