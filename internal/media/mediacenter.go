package media

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// mediaCenter is a media server that names can follow. Its tag holds the
// provider ID in the form that the server reads.
type mediaCenter struct {
	name, label string
	tag         string // of provider and ID
	chain       bool   // writes S01E01E02E03 rather than S01E01-E03
}

var mediaCenters = []mediaCenter{
	{name: "plex", label: "Plex", tag: "{%s-%d}"},
	// Kodi only reads episode ranges since version 22, and chains in all.
	{name: "kodi", label: "Kodi", tag: "{%s=%d}", chain: true},
	{name: "emby", label: "Emby", tag: "[%sid=%d]"},
	{name: "jellyfin", label: "Jellyfin", tag: "[%sid-%d]"},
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
		// The tag names the provider of the ID: TMDB is the only one so far.
		tag = " " + fmt.Sprintf(center.tag, TMDB, candidate.ID)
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
	title, err := libraryTitle(candidate, "")
	if err != nil {
		return nil, "", err
	}
	episodes := episodeNumbers(candidate)
	if center.chain {
		episodes = episodeChain(candidate)
	}
	name = fmt.Sprintf("%s - S%02dE%s", title, candidate.Season, episodes)
	if candidate.EpisodeTitle != "" {
		name += " - " + candidate.EpisodeTitle
	}
	return []string{folder, fmt.Sprintf("Season %02d", candidate.Season)}, name, nil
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
// template: a media center helper anywhere in the template chooses the folders.
func AdvancedLibraryFolders(pattern string, candidate Candidate) ([]string, error) {
	compiled, err := compileFileBotPattern(candidate.Kind, pattern)
	if err != nil {
		return nil, err
	}
	helper, err := usedMediaCenter(compiled)
	if err != nil {
		return nil, err
	}
	if helper == "" {
		return LibraryFolders(candidate)
	}
	folders, _, err := mediaCenterLayout(helper, candidate)
	return folders, err
}

func mediaCenterPipeline(helper string) string {
	return " | mediaCenter " + strconv.Quote(helper)
}
