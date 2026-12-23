package media

import (
	"fmt"
	"go/ast"
	"regexp"
	"strconv"
	"strings"
)

// mediaCenter is a media server that names can follow. Its tag holds the
// provider ID in the form that the server reads.
type mediaCenter struct {
	name, label string
	tag         string // of provider and ID

	// The rest shapes TV names after the examples of the server's own guide.
	seasonDigits int
	plainSeries  bool   // no year in the filename
	lowerNumber  bool   // s01e02
	beforeNumber string // separates the series from S01E02
	beforeTitle  string // separates the episode title; without it there is none
}

var mediaCenters = []mediaCenter{
	{
		name: "plex", label: "Plex", tag: "{%s-%d}",
		seasonDigits: 2, lowerNumber: true, beforeNumber: " - ", beforeTitle: " - ",
	},
	{
		name: "kodi", label: "Kodi", tag: "{%s=%d}",
		seasonDigits: 2, beforeNumber: " ",
	},
	{
		name: "emby", label: "Emby", tag: "[%sid=%d]",
		seasonDigits: 1, plainSeries: true, beforeNumber: " - ", beforeTitle: " - ",
	},
	{
		name: "jellyfin", label: "Jellyfin", tag: "[%sid-%d]",
		seasonDigits: 2, beforeNumber: " ", beforeTitle: " ",
	},
}

// mediaCenterIDSuffix follows the name of a helper that adds the ID tag.
const mediaCenterIDSuffix = ".id"

// mediaCenterCall finds the helpers of a compiled template. Quotes inside its
// literals are escaped, so text cannot look like a call.
var mediaCenterCall = regexp.MustCompile(`\| mediaCenter "([a-z.]+)"`)

func init() {
	metadataFields["Candidate"] = true
	for _, center := range mediaCenters {
		for _, suffix := range []string{"", mediaCenterIDSuffix} {
			helper, description := center.name+suffix, center.label+" layout: the filename, and the folders for Organize"
			if suffix != "" {
				description = center.label + " layout with the provider ID"
			}
			for kind := range fileBotBindings {
				folders, name, err := mediaCenterLayout(helper, exampleCandidate(kind))
				if err != nil {
					panic(err)
				}
				fileBotBindings[kind] = append(fileBotBindings[kind], fileBotBinding{
					AdvancedTemplateSyntax: AdvancedTemplateSyntax{
						Name: helper, Syntax: "{" + helper + "}", Description: description,
						Example: strings.Join(append(folders, name), "/"), ReturnType: "String",
					},
					field: "Candidate", mediaCenter: true,
				})
			}
		}
	}
}

// idTag names the provider that the ID comes from, never another one.
func (center mediaCenter) idTag(provider IDSource, id int) string {
	return fmt.Sprintf(center.tag, provider, id)
}

// mediaCenterLayout returns the folders below the library root, outermost
// first, and the filename without extension that helper gives to candidate.
func mediaCenterLayout(helper string, candidate Candidate) (folders []string, name string, err error) {
	centerName, withID := strings.CutSuffix(helper, mediaCenterIDSuffix)
	var center mediaCenter
	for _, current := range mediaCenters {
		if current.name == centerName {
			center = current
		}
	}
	tag := ""
	if withID {
		if candidate.ID <= 0 {
			return nil, "", fmt.Errorf("provider ID is required for %s", helper)
		}
		// TMDB is the only provider of candidates so far.
		tag = " " + center.idTag(TMDB, candidate.ID)
	}
	folder, err := libraryTitle(candidate, tag)
	if err != nil {
		return nil, "", err
	}
	if candidate.Kind == Movie {
		return []string{folder}, folder, nil
	}
	if candidate.Season < 0 {
		return nil, "", fmt.Errorf("season number is required")
	}
	if candidate.Episode <= 0 {
		return nil, "", fmt.Errorf("episode number is required")
	}
	series := candidate
	if center.plainSeries {
		series.SeriesYear = 0
	}
	number := fmt.Sprintf("S%02dE%s", candidate.Season, episodeNumbers(candidate))
	if center.lowerNumber {
		number = strings.ToLower(number)
	}
	// The caller sanitizes the name as a whole.
	name = titleWithYear(series) + center.beforeNumber + number
	if Sanitize(candidate.EpisodeTitle, 0) != "" && center.beforeTitle != "" {
		name += center.beforeTitle + candidate.EpisodeTitle
	}
	return []string{folder, fmt.Sprintf("Season %0*d", center.seasonDigits, candidate.Season)}, name, nil
}

func mediaCenterName(helper string, candidate Candidate) (string, error) {
	_, name, err := mediaCenterLayout(helper, candidate)
	return name, err
}

// usedMediaCenter returns the helper used by a compiled template, if any. Two
// different ones would not agree on the folders.
func usedMediaCenter(compiled string) (string, error) {
	helper := ""
	for _, call := range mediaCenterCall.FindAllStringSubmatch(compiled, -1) {
		if helper != "" && call[1] != helper {
			return "", fmt.Errorf("only one media center helper is allowed, not both %s and %s", helper, call[1])
		}
		helper = call[1]
	}
	return helper, nil
}

// AdvancedLibraryFolders is LibraryFolders for a file named by an advanced
// template: a media center helper anywhere in the template chooses the folders,
// also the one for specials.
func AdvancedLibraryFolders(pattern string, candidate Candidate, specialsFolder string) ([]string, error) {
	compiled, err := compileFileBotPattern(candidate.Kind, pattern)
	if err != nil {
		return nil, err
	}
	helper, err := usedMediaCenter(compiled)
	if err != nil {
		return nil, err
	}
	if helper == "" {
		return LibraryFolders(candidate, specialsFolder)
	}
	folders, _, err := mediaCenterLayout(helper, candidate)
	return folders, err
}

// mediaCenterWithID returns the helper of an expression such as plex.id.
func mediaCenterWithID(kind Kind, node *ast.SelectorExpr) (fileBotBinding, bool) {
	owner, ok := node.X.(*ast.Ident)
	if !ok {
		return fileBotBinding{}, false
	}
	return fileBotBindingByName(kind, owner.Name+"."+node.Sel.Name)
}

func mediaCenterPipeline(helper string) string {
	return " | mediaCenter " + strconv.Quote(helper)
}

// AdvancedTemplateUsesMediaCenter reports whether a template has a media center
// helper, which then chooses the folders for Organize.
func AdvancedTemplateUsesMediaCenter(kind Kind, pattern string) bool {
	compiled, err := compileFileBotPattern(kind, pattern)
	if err != nil {
		return false
	}
	helper, err := usedMediaCenter(compiled)
	return err == nil && helper != ""
}
