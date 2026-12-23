package settings

import (
	"encoding/json"
	"maps"
	"reflect"

	"fyne.io/fyne/v2"
)

// values is an in-memory set of preferences. Profiles use it to copy settings
// under the keys that Store writes.
type values map[string]any

var _ fyne.Preferences = values(nil)

func captureSettings(value Settings) values {
	captured := values{}
	NewStore(captured).write(value)
	return captured
}

// profileKeys are the settings that belong to a profile and are exported with it.
var profileKeys = map[string]bool{
	"behavior.auto_match":                       true,
	"behavior.confirm_rename":                   true,
	"behavior.embedded_metadata.actors":         true,
	"behavior.embedded_metadata.comment":        true,
	"behavior.embedded_metadata.date_released":  true,
	"behavior.embedded_metadata.directors":      true,
	"behavior.embedded_metadata.genre":          true,
	"behavior.embedded_metadata.law_rating":     true,
	"behavior.embedded_metadata.original_title": true,
	"behavior.embedded_metadata.series_info":    true,
	"behavior.embedded_metadata.title":          true,
	"behavior.embedded_metadata.tmdb_id":        true,
	"behavior.embedded_metadata.writers":        true,
	"behavior.ignore_hidden":                    true,
	"behavior.include_specials":                 true,
	"behavior.scan_subfolders":                  true,
	"behavior.set_creation_date":                true,
	"behavior.set_file_dates":                   true,
	"behavior.sort_matched_by_status":           true,
	"behavior.write_embedded_metadata":          true,
	"library.movie":                             true,
	"library.specials_folder":                   true,
	"library.tv":                                true,
	"mediainfo.executable":                      true,
	"naming.advanced.episode":                   true,
	"naming.advanced.movie":                     true,
	"naming.episode":                            true,
	"naming.mode":                               true,
	"naming.movie":                              true,
	"tmdb.include_adult":                        true,
	"tmdb.language":                             true,
	"tmdb.prefer_original_title":                true,
	"tv.provider":                               true,
	"update.check_on_startup":                   true,
}

// credentialKeys are shared by all profiles and never exported.
var credentialKeys = map[string]bool{
	"tmdb.token": true,
}

// belongsToProfile treats a setting in neither list as a credential, so that
// forgetting to list one cannot expose it. A test then asks for it.
func belongsToProfile(key string) bool {
	return profileKeys[key] && !credentialKeys[key]
}

// profileValues captures what belongs to a profile.
func profileValues(value Settings) values {
	captured := captureSettings(value)
	maps.DeleteFunc(captured, func(key string, _ any) bool { return !belongsToProfile(key) })
	return captured
}

func (captured values) raw() rawValues {
	raw := make(rawValues, len(captured))
	for key, value := range captured {
		data, err := json.Marshal(value)
		if err != nil {
			panic(err) // preferences only hold booleans, numbers, strings and lists of them
		}
		raw[key] = data
	}
	return raw
}

// rawValues are values as they are stored.
type rawValues map[string]json.RawMessage

// settings decodes the values. Missing and unusable ones get their default.
func (raw rawValues) settings() Settings {
	decoded := values{}
	for key, fallback := range captureSettings(Defaults()) {
		if data, ok := raw[key]; ok {
			if value, err := decodeLike(data, fallback); err == nil {
				decoded[key] = value
			}
		}
	}
	return NewStore(decoded).Load()
}

// unknown returns the values of a newer version, which this one keeps but does
// not use.
func (raw rawValues) unknown() rawValues {
	known := captureSettings(Defaults())
	unknown := maps.Clone(raw)
	maps.DeleteFunc(unknown, func(key string, _ json.RawMessage) bool {
		_, ok := known[key]
		return ok
	})
	return unknown
}

// decodeLike decodes data into the type of example.
func decodeLike(data []byte, example any) (any, error) {
	target := reflect.New(reflect.TypeOf(example))
	if err := json.Unmarshal(data, target.Interface()); err != nil {
		return nil, err
	}
	return target.Elem().Interface(), nil
}

func lookup[T any](captured values, key string, fallback T) T {
	if value, ok := captured[key].(T); ok {
		return value
	}
	return fallback
}

func (captured values) Bool(key string) bool           { return lookup(captured, key, false) }
func (captured values) BoolList(key string) []bool     { return lookup[[]bool](captured, key, nil) }
func (captured values) Float(key string) float64       { return lookup(captured, key, 0.0) }
func (captured values) FloatList(key string) []float64 { return lookup[[]float64](captured, key, nil) }
func (captured values) Int(key string) int             { return lookup(captured, key, 0) }
func (captured values) IntList(key string) []int       { return lookup[[]int](captured, key, nil) }
func (captured values) String(key string) string       { return lookup(captured, key, "") }
func (captured values) StringList(key string) []string { return lookup[[]string](captured, key, nil) }

func (captured values) BoolWithFallback(key string, fallback bool) bool {
	return lookup(captured, key, fallback)
}

func (captured values) BoolListWithFallback(key string, fallback []bool) []bool {
	return lookup(captured, key, fallback)
}

func (captured values) FloatWithFallback(key string, fallback float64) float64 {
	return lookup(captured, key, fallback)
}

func (captured values) FloatListWithFallback(key string, fallback []float64) []float64 {
	return lookup(captured, key, fallback)
}

func (captured values) IntWithFallback(key string, fallback int) int {
	return lookup(captured, key, fallback)
}

func (captured values) IntListWithFallback(key string, fallback []int) []int {
	return lookup(captured, key, fallback)
}

func (captured values) StringWithFallback(key, fallback string) string {
	return lookup(captured, key, fallback)
}

func (captured values) StringListWithFallback(key string, fallback []string) []string {
	return lookup(captured, key, fallback)
}

func (captured values) SetBool(key string, value bool)           { captured[key] = value }
func (captured values) SetBoolList(key string, value []bool)     { captured[key] = value }
func (captured values) SetFloat(key string, value float64)       { captured[key] = value }
func (captured values) SetFloatList(key string, value []float64) { captured[key] = value }
func (captured values) SetInt(key string, value int)             { captured[key] = value }
func (captured values) SetIntList(key string, value []int)       { captured[key] = value }
func (captured values) SetString(key string, value string)       { captured[key] = value }
func (captured values) SetStringList(key string, value []string) { captured[key] = value }
func (captured values) RemoveValue(key string)                   { delete(captured, key) }
func (captured values) AddChangeListener(func())                 {}
func (captured values) ChangeListeners() []func()                { return nil }
