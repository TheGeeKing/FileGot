package settings

import (
	"encoding/json"
	"maps"
	"reflect"
)

// values is an in-memory set of preferences. Profiles use it to copy settings
// under the keys that Store writes, and OpenFile to read them without Fyne. As in
// Fyne, a value of another type counts as missing.
type values map[string]any

var _ Preferences = values(nil)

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

func (captured values) String(key string) string { return lookup(captured, key, "") }

func (captured values) StringWithFallback(key, fallback string) string {
	return lookup(captured, key, fallback)
}

func (captured values) BoolWithFallback(key string, fallback bool) bool {
	return lookup(captured, key, fallback)
}

func (captured values) Int(key string) int {
	if value, ok := captured[key].(float64); ok { // from JSON
		return int(value)
	}
	return lookup(captured, key, 0)
}

func (captured values) SetString(key, value string)    { captured[key] = value }
func (captured values) SetBool(key string, value bool) { captured[key] = value }
func (captured values) SetInt(key string, value int)   { captured[key] = value }
