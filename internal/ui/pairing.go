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

type showRelation int

const (
	unknownShow showRelation = iota
	sameShow
	anotherShow
)

// relateShow reports whether local is known to belong to the show of expected.
// Only the user may pair a file of another show.
func relateShow(local, expected media.File) showRelation {
	if local.Candidate.ID != 0 {
		if local.Candidate.Kind == media.Episode && local.Candidate.ID == expected.Candidate.ID {
			return sameShow
		}
		return anotherShow
	}
	// The parsed query of an expected episode keeps the localized title when the
	// original one is preferred for naming.
	names := []string{
		showTitleKey(expected.Candidate.Title),
		showTitleKey(expected.Candidate.OriginalTitle),
		showTitleKey(expected.Parsed.Query),
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" })
	// Parsing the filename alone leaves out a title taken from a folder. Without an
	// episode number, the name may hold an episode title or a release code instead
	// of a show.
	title := ""
	if own := media.Parse(filepath.Base(local.Path)); own.Kind == media.Episode {
		title = showTitleKey(own.Query)
	}
	if slices.Contains(names, title) || slices.ContainsFunc(media.ParentHints(local.Path), func(hint media.Parsed) bool {
		return slices.Contains(names, showTitleKey(seasonSuffixPattern.ReplaceAllString(hint.Query, "")))
	}) {
		return sameShow
	}
	// A folder that does not name the show may be any folder, such as Downloads.
	if title == "" {
		return unknownShow
	}
	return anotherShow
}

func namesAnotherShow(local, expected media.File) bool {
	return relateShow(local, expected) == anotherShow
}

// competesForExpected reports whether other, which has the same episode number or
// title as local, makes pairing local with expected ambiguous. A file of another
// show does not when local is known to belong to the right one.
func competesForExpected(other, local, expected media.File) bool {
	return !namesAnotherShow(other, expected) || relateShow(local, expected) != sameShow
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
