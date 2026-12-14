package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/TheGeeKing/FileGot/internal/media"
)

// NamingPresetVersion is the schema version written to preset files. A file
// with any other version is rejected: there is nothing to migrate from yet.
const NamingPresetVersion = 1

// maxNamingPresetSize is far above any hand-written preset.
const maxNamingPresetSize = 64 << 10

const (
	presetKeyVersion             = "schema_version"
	presetKeyNamingMode          = "naming_mode"
	presetKeyMoviePattern        = "movie_pattern"
	presetKeyEpisodePattern      = "episode_pattern"
	presetKeyMovieTemplate       = "movie_template"
	presetKeyEpisodeTemplate     = "episode_template"
	presetKeyPreferOriginalTitle = "prefer_original_title"
)

// NamingPreset is the content of a preset file: the settings that decide the
// proposed filenames, and nothing else. Every field is required.
type NamingPreset struct {
	SchemaVersion       int    `json:"schema_version"`
	NamingMode          string `json:"naming_mode"`
	MoviePattern        string `json:"movie_pattern"`
	EpisodePattern      string `json:"episode_pattern"`
	MovieTemplate       string `json:"movie_template"`
	EpisodeTemplate     string `json:"episode_template"`
	PreferOriginalTitle bool   `json:"prefer_original_title"`
}

// NamingPreset returns the naming part of the settings.
func (value Settings) NamingPreset() NamingPreset {
	return NamingPreset{
		SchemaVersion:       NamingPresetVersion,
		NamingMode:          value.NamingMode,
		MoviePattern:        value.MoviePattern,
		EpisodePattern:      value.EpisodePattern,
		MovieTemplate:       value.MovieTemplate,
		EpisodeTemplate:     value.EpisodeTemplate,
		PreferOriginalTitle: value.PreferOriginalTitle,
	}
}

// Apply returns value with its naming settings replaced by the preset.
func (preset NamingPreset) Apply(value Settings) Settings {
	value.NamingMode = preset.NamingMode
	value.MoviePattern = preset.MoviePattern
	value.EpisodePattern = preset.EpisodePattern
	value.MovieTemplate = preset.MovieTemplate
	value.EpisodeTemplate = preset.EpisodeTemplate
	value.PreferOriginalTitle = preset.PreferOriginalTitle
	return value
}

// Encode renders the preset as a preset file. It refuses a preset that could
// not be imported again.
func (preset NamingPreset) Encode() ([]byte, error) {
	if err := preset.validate(); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(preset); err != nil {
		return nil, fmt.Errorf("encode naming preset: %w", err)
	}
	if buffer.Len() > maxNamingPresetSize {
		return nil, fmt.Errorf("naming preset is larger than %d KiB", maxNamingPresetSize>>10)
	}
	return buffer.Bytes(), nil
}

// ReadNamingPreset reads and validates a preset file. It returns a complete
// preset or an error, so a bad file can never be applied in part.
func ReadNamingPreset(reader io.Reader) (NamingPreset, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxNamingPresetSize+1))
	if err != nil {
		return NamingPreset{}, fmt.Errorf("read naming preset: %w", err)
	}
	if len(data) > maxNamingPresetSize {
		return NamingPreset{}, fmt.Errorf("naming preset is larger than %d KiB", maxNamingPresetSize>>10)
	}
	// Windows editors may save UTF-8 with a byte order mark.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	fields, err := readPresetFields(data)
	if err != nil {
		return NamingPreset{}, fmt.Errorf("naming preset is not a valid JSON object: %w", err)
	}

	// The version comes first: a newer file may have fields this one rejects.
	var preset NamingPreset
	if err := decodePresetField(fields, presetKeyVersion, &preset.SchemaVersion); err != nil {
		return NamingPreset{}, err
	}
	if preset.SchemaVersion != NamingPresetVersion {
		return NamingPreset{}, unsupportedPresetVersion(preset.SchemaVersion)
	}

	targets := map[string]any{
		presetKeyNamingMode:          &preset.NamingMode,
		presetKeyMoviePattern:        &preset.MoviePattern,
		presetKeyEpisodePattern:      &preset.EpisodePattern,
		presetKeyMovieTemplate:       &preset.MovieTemplate,
		presetKeyEpisodeTemplate:     &preset.EpisodeTemplate,
		presetKeyPreferOriginalTitle: &preset.PreferOriginalTitle,
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if _, known := targets[name]; !known && name != presetKeyVersion {
			return NamingPreset{}, fmt.Errorf("unknown field %q: a preset only holds naming settings", name)
		}
	}
	for _, name := range []string{
		presetKeyNamingMode, presetKeyMoviePattern, presetKeyEpisodePattern,
		presetKeyMovieTemplate, presetKeyEpisodeTemplate, presetKeyPreferOriginalTitle,
	} {
		if err := decodePresetField(fields, name, targets[name]); err != nil {
			return NamingPreset{}, err
		}
	}
	if err := preset.validate(); err != nil {
		return NamingPreset{}, err
	}
	return preset, nil
}

// readPresetFields splits a JSON object into its fields. Unlike json.Unmarshal
// it keeps names case-sensitive and rejects duplicates.
func readPresetFields(data []byte) (map[string]json.RawMessage, error) {
	// Check the whole syntax first: only Unmarshal says where an error is.
	var document json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			before := data[:max(syntax.Offset-1, 0)]
			return nil, fmt.Errorf("line %d: %w", bytes.Count(before, []byte("\n"))+1, err)
		}
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if opening != json.Delim('{') {
		return nil, errors.New("expected an object in {…}")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := token.(string)
		if !ok {
			return nil, errors.New("expected a field name")
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, fmt.Errorf("field %q appears twice", name)
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, fmt.Errorf("field %q: %w", name, err)
		}
		fields[name] = raw
	}
	return fields, nil
}

func decodePresetField(fields map[string]json.RawMessage, name string, target any) error {
	raw, ok := fields[name]
	if !ok {
		return fmt.Errorf("missing field %q", name)
	}
	if string(raw) == "null" {
		return fmt.Errorf("field %q cannot be null", name)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("field %q has the wrong type", name)
	}
	return nil
}

func unsupportedPresetVersion(version int) error {
	return fmt.Errorf(
		"unsupported %s %d: this version of FileGot reads version %d",
		presetKeyVersion, version, NamingPresetVersion,
	)
}

// validate checks both naming modes, not only the active one: an import
// replaces all four patterns.
func (preset NamingPreset) validate() error {
	if preset.SchemaVersion != NamingPresetVersion {
		return unsupportedPresetVersion(preset.SchemaVersion)
	}
	if preset.NamingMode != NamingSimple && preset.NamingMode != NamingAdvanced {
		return fmt.Errorf(
			"%s must be %q or %q, not %q",
			presetKeyNamingMode, NamingSimple, NamingAdvanced, preset.NamingMode,
		)
	}
	for _, field := range []struct {
		name, pattern string
		kind          media.Kind
		check         func(media.Kind, string) error
	}{
		{presetKeyMoviePattern, preset.MoviePattern, media.Movie, media.ValidatePattern},
		{presetKeyEpisodePattern, preset.EpisodePattern, media.Episode, media.ValidatePattern},
		{presetKeyMovieTemplate, preset.MovieTemplate, media.Movie, media.ValidateAdvancedPattern},
		{presetKeyEpisodeTemplate, preset.EpisodeTemplate, media.Episode, media.ValidateAdvancedPattern},
	} {
		if err := field.check(field.kind, field.pattern); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
		if err := rejectPaths(field.pattern); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
	}
	return nil
}

// rejectPaths refuses patterns that try to name a folder. Rendered names are
// sanitized anyway; this stops such a preset from being accepted at all.
// Inside {…}, separators are legitimate (regular expressions, text to replace),
// so only a ".." folder in a quoted string is refused there. The pattern must
// already be valid: braces, quotes and regular expressions are balanced.
func rejectPaths(pattern string) error {
	var delimiter byte // the open quote, or / for a regular expression
	inExpression := false
	start := 0
	for index := 0; index < len(pattern); index++ {
		character := pattern[index]
		switch {
		case delimiter != 0:
			if character == '\\' {
				index++
			} else if character == delimiter {
				if delimiter != '/' && hasParentFolder(pattern[start:index]) {
					return errPathTraversal
				}
				delimiter = 0
			}
		case inExpression:
			switch character {
			case '"', '\'', '/':
				delimiter, start = character, index+1
			case '}':
				inExpression, start = false, index+1
			}
		case character == '{':
			inExpression = true
		case character == '/' || character == '\\':
			if pattern[start:index] == ".." {
				return errPathTraversal
			}
			return errors.New(`path separators ("/" and "\") are not allowed: presets name files, not folders`)
		}
	}
	return nil
}

var errPathTraversal = errors.New(`path traversal ("../") is not allowed`)

func hasParentFolder(text string) bool {
	folders := strings.FieldsFunc(text, func(character rune) bool {
		return character == '/' || character == '\\'
	})
	// A lone ".." is just text: it needs a separator to be a folder.
	return strings.ContainsAny(text, `/\`) && slices.Contains(folders, "..")
}
