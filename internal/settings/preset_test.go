package settings

import (
	"bytes"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/TheGeeKing/FileGot/internal/media"
)

func TestNamingPresetRoundTripOnCleanProfile(t *testing.T) {
	fixtures := []struct {
		path      string
		candidate media.Candidate
	}{
		{"movie.mkv", media.Candidate{ID: 438631, Kind: media.Movie, Title: "Dune: Part Two", Year: 2024}},
		{"movie.mp4", media.Candidate{ID: 1, Kind: media.Movie, Title: "Untitled"}},
		{"episode.mkv", media.Candidate{
			ID: 100088, Kind: media.Episode, Title: "The Last of Us", SeriesYear: 2023,
			Season: 1, Episode: 3, EpisodeTitle: "Long, Long Time",
		}},
	}
	custom := func(mode string) Settings {
		value := Defaults()
		value.NamingMode = mode
		value.MoviePattern = "{title}.{year} <{tmdb_id}>"
		value.EpisodePattern = "{series}.{season}x{episode}"
		value.MovieTemplate = `{n.replaceAll(/[:]/, "")}{" [$y]"}`
		value.EpisodeTemplate = `{n} {s00e00}{" & $t"}`
		value.PreferOriginalTitle = true
		return value
	}

	for _, mode := range []string{NamingSimple, NamingAdvanced} {
		t.Run(mode, func(t *testing.T) {
			source := custom(mode)
			source.TMDBToken = "secret-token"
			source.MediaInfoExecutable = `C:\Tools\MediaInfo.exe`
			data, err := source.NamingPreset().Encode()
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"secret-token", "MediaInfo", "en-US"} {
				if bytes.Contains(data, []byte(private)) {
					t.Fatalf("preset file contains %q:\n%s", private, data)
				}
			}

			preset, err := ReadNamingPreset(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}

			app := test.NewApp()
			t.Cleanup(app.Quit)
			store := NewStore(app.Preferences())
			clean := store.Load()
			clean.TMDBToken = "other-token"
			if err := store.Save(preset.Apply(clean)); err != nil {
				t.Fatal(err)
			}
			restored := store.Load()

			if restored.TMDBToken != "other-token" || restored.MediaInfoExecutable != "" {
				t.Fatalf("import changed non-naming settings: %#v", restored)
			}
			if restored.NamingPreset() != source.NamingPreset() {
				t.Fatalf("restored preset = %#v, want %#v", restored.NamingPreset(), source.NamingPreset())
			}
			for _, fixture := range fixtures {
				want, err := source.FormatName(fixture.path, fixture.candidate)
				if err != nil {
					t.Fatal(err)
				}
				got, err := restored.FormatName(fixture.path, fixture.candidate)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("FormatName() = %q, want %q", got, want)
				}
			}
		})
	}
}

func TestReadNamingPresetRejects(t *testing.T) {
	data, err := Defaults().NamingPreset().Encode()
	if err != nil {
		t.Fatal(err)
	}
	valid := string(data)
	if _, err := ReadNamingPreset(strings.NewReader("\ufeff" + valid)); err != nil {
		t.Fatalf("UTF-8 byte order mark: %v", err)
	}
	replace := func(old, replacement string) string {
		t.Helper()
		if !strings.Contains(valid, old) {
			t.Fatalf("%q is not in the valid preset:\n%s", old, valid)
		}
		return strings.Replace(valid, old, replacement, 1)
	}
	movie := `"movie_pattern": "{title} ({year})"`

	tests := []struct {
		name, input, want string
	}{
		{"empty", "", "unexpected end of JSON input"},
		{"not JSON", "naming", "not a valid JSON object"},
		{"syntax error", "{\n  \"schema_version\": 1,\n}", "line 3: invalid character '}'"},
		{"not an object", "[]", "not a valid JSON object"},
		{"truncated", valid[:len(valid)/2], "not a valid JSON object"},
		{"trailing data", valid + "{}", "after top-level value"},
		{"duplicate field", replace(movie, movie+", "+movie), "appears twice"},
		{"too large", valid + strings.Repeat(" ", maxNamingPresetSize), "larger than"},
		{"no version", replace(`"schema_version": 1,`, ""), `missing field "schema_version"`},
		{"newer version", replace(`"schema_version": 1,`, `"schema_version": 2, "new": 1,`), "unsupported schema_version 2"},
		{"credential", replace(movie, movie+`, "tmdb_token": "x"`), `unknown field "tmdb_token"`},
		{"wrong case", replace(`"movie_pattern"`, `"Movie_Pattern"`), `unknown field "Movie_Pattern"`},
		{"missing field", replace(movie+",", ""), `missing field "movie_pattern"`},
		{"null", replace(movie, `"movie_pattern": null`), "cannot be null"},
		{"wrong type", replace(movie, `"movie_pattern": 1`), "wrong type"},
		{"mode", replace(`"Simple"`, `"Magic"`), "naming_mode must be"},
		{"unknown token", replace("{title} ({year})", "{director}"), "movie_pattern: token {director}"},
		{"invalid inactive template", replace(`"movie_template": "{n}`, `"movie_template": "{n.unknown()}`), "movie_template:"},
		{"folder", replace("{title} ({year})", "Movies/{title}"), "path separators"},
		{"absolute path", replace("{title} ({year})", `C:\\{title}`), "path separators"},
		{"traversal", replace("{title} ({year})", "../{title}"), "path traversal"},
		{"folder after a quoted brace", replace(`"movie_template": "{n}`, `"movie_template": "{'{'}/{n}`), "path separators"},
		{"quoted traversal", replace(`"movie_template": "{n}`, `"movie_template": "{'../'}{n}`), "path traversal"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			preset, err := ReadNamingPreset(strings.NewReader(testCase.input))
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error = %v, want it to contain %q", err, testCase.want)
			}
			if preset != (NamingPreset{}) {
				t.Fatalf("preset = %#v, want zero on error", preset)
			}
		})
	}
}

// Separators and dots are ordinary characters inside an expression.
func TestNamingPresetKeepsExpressionsThatLookLikePaths(t *testing.T) {
	for _, template := range []string{
		`{n.replaceAll(/a../, "")}`,
		`{n.replaceAll("a..\\d", "")}`,
		`{n.replaceAll("}", "/")}`,
		`{n.replaceAll("/", "..")}`,
		`{n}{" $y/x"}`,
		`{n}..{y}`,
	} {
		t.Run(template, func(t *testing.T) {
			value := Defaults()
			value.MovieTemplate = template
			data, err := value.NamingPreset().Encode()
			if err != nil {
				t.Fatal(err)
			}
			preset, err := ReadNamingPreset(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if preset.MovieTemplate != template {
				t.Fatalf("MovieTemplate = %q, want %q", preset.MovieTemplate, template)
			}
		})
	}
}

func TestEncodeRefusesAPresetThatCannotBeImported(t *testing.T) {
	value := Defaults()
	value.EpisodeTemplate = "{unclosed"
	if _, err := value.NamingPreset().Encode(); err == nil || !strings.Contains(err.Error(), "episode_template") {
		t.Fatalf("Encode() error = %v, want it to name episode_template", err)
	}
}
