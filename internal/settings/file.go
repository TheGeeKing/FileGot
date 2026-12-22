package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// AppID names the folder that Fyne keeps the preferences in.
const AppID = "com.github.thegeeking.filegot"

// PreferencesPath is where Fyne stores the preferences of FileGot. It repeats
// Fyne's own choice, for programs that do without Fyne.
func PreferencesPath() (string, error) {
	var root string
	var err error
	switch runtime.GOOS {
	case "windows", "darwin":
		root, err = os.UserHomeDir()
		if runtime.GOOS == "windows" {
			root = filepath.Join(root, "AppData", "Roaming")
		} else {
			root = filepath.Join(root, "Library", "Preferences")
		}
	default:
		root, err = os.UserConfigDir()
	}
	if err != nil {
		return "", fmt.Errorf("locate the settings: %w", err)
	}
	return filepath.Join(root, "fyne", AppID, "preferences.json"), nil
}

// HistoryPath is where the rename history is stored.
func HistoryPath() (string, error) {
	directory, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate the rename history: %w", err)
	}
	return filepath.Join(directory, "FileGot", "last-rename.json"), nil
}

// OpenFile reads a preferences file written by Fyne. A missing one holds the
// defaults. Changes to the returned store are never written.
func OpenFile(path string) (*Store, error) {
	values := make(filePreferences)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return NewStore(values), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("read the settings in %s: %w", path, err)
	}
	return NewStore(values), nil
}

// filePreferences are preferences held in memory. As in Fyne, a value of another
// type counts as missing.
type filePreferences map[string]any

func (values filePreferences) String(key string) string {
	return values.StringWithFallback(key, "")
}

func (values filePreferences) StringWithFallback(key, fallback string) string {
	if value, ok := values[key].(string); ok {
		return value
	}
	return fallback
}

func (values filePreferences) BoolWithFallback(key string, fallback bool) bool {
	if value, ok := values[key].(bool); ok {
		return value
	}
	return fallback
}

func (values filePreferences) Int(key string) int {
	switch value := values[key].(type) {
	case int:
		return value
	case float64: // from JSON
		return int(value)
	}
	return 0
}

func (values filePreferences) SetString(key, value string)    { values[key] = value }
func (values filePreferences) SetBool(key string, value bool) { values[key] = value }
func (values filePreferences) SetInt(key string, value int)   { values[key] = value }
