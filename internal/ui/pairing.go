package ui

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/TheGeeKing/FileGot/internal/media"
)

var countrySuffixPattern = regexp.MustCompile(`(?i)[\s(]+(?:us|uk|au|nz)\)?$`)
var seasonSuffixPattern = regexp.MustCompile(`(?i)\s(?:s|season|saison)\s*\d+(?:\s.*)?$`)

// namesAnotherShow reports whether local is known to belong to a show other than
// the one of expected, so that only the user may pair them.
func namesAnotherShow(local, expected media.File) bool {
	if local.Candidate.ID != 0 {
		return local.Candidate.Kind != media.Episode || local.Candidate.ID != expected.Candidate.ID
	}
	// Parsing the filename alone leaves out a title taken from a folder, which may
	// be any folder, such as Downloads. Without an episode number, the name may
	// hold an episode title or a release code instead of a show.
	own := media.Parse(filepath.Base(local.Path))
	title := showTitleKey(own.Query)
	if own.Kind != media.Episode || title == "" {
		return false
	}
	// The parsed query of an expected episode keeps the localized title when the
	// original one is preferred for naming.
	names := []string{
		showTitleKey(expected.Candidate.Title),
		showTitleKey(expected.Candidate.OriginalTitle),
		showTitleKey(expected.Parsed.Query),
	}
	if slices.Contains(names, title) {
		return false
	}
	return !slices.ContainsFunc(media.ParentHints(local.Path), func(hint media.Parsed) bool {
		folder := showTitleKey(seasonSuffixPattern.ReplaceAllString(hint.Query, ""))
		return folder != "" && slices.Contains(names, folder)
	})
}

// showTitleKey reduces a show title to what filenames keep of it. It parses the
// title like a filename, so that both lose the same years and release words.
func showTitleKey(title string) string {
	title = strings.NewReplacer("/", " ", `\`, " ", "&", " and ").Replace(title)
	title = media.Parse(title + " S01E01.mkv").Query
	title = countrySuffixPattern.ReplaceAllString(title, "")
	return strings.Map(func(character rune) rune {
		if !isTitleWordRune(character) {
			return -1
		}
		return unicode.ToLower(character)
	}, norm.NFD.String(title))
}
