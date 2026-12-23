package settings

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
)

const (
	// profilesVersion is the schema version of the file that stores profiles.
	profilesVersion = 1

	// activeProfileKey is written together with the settings it describes. An
	// installation without it has only ever had its first profile.
	activeProfileKey = "profile.active"

	firstProfileID   = "default"
	firstProfileName = "Default"

	maxProfileName = 64
)

// Profile names one saved set of settings.
type Profile struct {
	ID   string
	Name string
}

// Profiles keeps named sets of settings, one of them active.
//
// The active settings stay in the preferences, where Store reads them, so
// existing installations need no migration. The profile file keeps the others,
// with a copy of the active ones from the last change to any profile. The file
// is read again for every action and replaced atomically. A lock keeps changes
// made in two windows at the same time from undoing each other.
//
// Credentials belong to no profile: they are only in the preferences, shared by
// all profiles, and never in the profile file or an export.
type Profiles struct {
	store *Store
	path  string
}

type profileFile struct {
	SchemaVersion int             `json:"schema_version"`
	Active        string          `json:"active"`
	Profiles      []storedProfile `json:"profiles"`
}

type storedProfile struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Settings rawValues `json:"settings"`
}

// Fyne empties the preferences file before writing it. A file that is still
// unusable after these attempts is lost.
const (
	preferencesRetries    = 20
	preferencesRetryDelay = 50 * time.Millisecond
)

// OpenProfiles returns the profiles stored at path, whose active one is in
// store. If the preferences were lost, it restores them from the active
// profile. preferencesFile is where they are kept: another window may be writing
// it, and then Fyne loads it again by itself. Errors are left to the first action on the profiles: the active
// settings do not depend on the file.
func OpenProfiles(store *Store, path, preferencesFile string) *Profiles {
	profiles := &Profiles{store: store, path: path}
	if hasNoSettings(store.preferences) {
		if stored, err := profiles.read(); err == nil {
			if index := stored.index(stored.Active); index >= 0 && preferencesLost(preferencesFile) {
				_ = profiles.activate(stored.Profiles[index])
			}
		}
	}
	return profiles
}

func hasNoSettings(preferences fyne.Preferences) bool {
	return preferences.String(activeProfileKey) == "" &&
		reflect.DeepEqual(NewStore(preferences).Load(), Defaults())
}

func preferencesLost(file string) bool {
	for range preferencesRetries {
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
		var content values
		if err == nil && json.Unmarshal(data, &content) == nil {
			return hasNoSettings(content)
		}
		time.Sleep(preferencesRetryDelay)
	}
	return true
}

// ActiveID identifies the profile whose settings are in use.
func (profiles *Profiles) ActiveID() string {
	return profiles.store.preferences.StringWithFallback(activeProfileKey, firstProfileID)
}

// List returns every profile, oldest first.
func (profiles *Profiles) List() ([]Profile, error) {
	stored, err := profiles.load()
	if err != nil {
		return nil, err
	}
	list := make([]Profile, len(stored.Profiles))
	for index, profile := range stored.Profiles {
		list[index] = Profile{ID: profile.ID, Name: profile.Name}
	}
	return list, nil
}

// Settings returns the settings of a profile. The credentials are the shared
// ones.
func (profiles *Profiles) Settings(id string) (Settings, error) {
	stored, err := profiles.load()
	if err != nil {
		return Settings{}, err
	}
	index := stored.index(id)
	if index < 0 {
		return Settings{}, errUnknownProfile
	}
	captured := profileValues(stored.Profiles[index].Settings.settings())
	for key, value := range captureSettings(profiles.store.Load()) {
		if !belongsToProfile(key) {
			captured[key] = value
		}
	}
	return NewStore(captured).Load(), nil
}

// Create adds a profile that starts as a copy of the active settings. It does
// not switch to it.
func (profiles *Profiles) Create(name string) (Profile, error) {
	release, err := profiles.lock()
	if err != nil {
		return Profile{}, err
	}
	defer release()
	stored, err := profiles.load()
	if err != nil {
		return Profile{}, err
	}
	if name, err = stored.checkName(name, ""); err != nil {
		return Profile{}, err
	}
	return profiles.add(stored, name, profiles.store.Load())
}

// add needs the lock under which stored was loaded.
func (profiles *Profiles) add(stored profileFile, name string, value Settings) (Profile, error) {
	profile := Profile{ID: rand.Text(), Name: name}
	stored.Profiles = append(stored.Profiles, storedProfile{
		ID: profile.ID, Name: name, Settings: profileValues(value).raw(),
	})
	if err := profiles.save(stored); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

// Rename changes the name of a profile.
func (profiles *Profiles) Rename(id, name string) error {
	release, err := profiles.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := profiles.load()
	if err != nil {
		return err
	}
	index := stored.index(id)
	if index < 0 {
		return errUnknownProfile
	}
	if name, err = stored.checkName(name, id); err != nil {
		return err
	}
	stored.Profiles[index].Name = name
	return profiles.save(stored)
}

// Delete removes a profile that is not active.
func (profiles *Profiles) Delete(id string) error {
	release, err := profiles.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := profiles.load()
	if err != nil {
		return err
	}
	index := stored.index(id)
	if index < 0 {
		return errUnknownProfile
	}
	if id == profiles.ActiveID() {
		return errors.New("the active profile cannot be deleted: switch to another one first")
	}
	stored.Profiles = slices.Delete(stored.Profiles, index, index+1)
	return profiles.save(stored)
}

// Switch makes a profile active. The settings it replaces are stored first.
func (profiles *Profiles) Switch(id string) error {
	release, err := profiles.lock()
	if err != nil {
		return err
	}
	defer release()
	stored, err := profiles.load()
	if err != nil {
		return err
	}
	index := stored.index(id)
	if index < 0 {
		return errUnknownProfile
	}
	stored.Active = id
	if err := profiles.save(stored); err != nil {
		return err
	}
	return profiles.activate(stored.Profiles[index])
}

// activate replaces the active settings and their profile ID in one change, so
// that settings are never recorded under another profile.
func (profiles *Profiles) activate(profile storedProfile) error {
	preferences, ok := profiles.store.preferences.(interface {
		WriteValues(func(map[string]any))
	})
	if !ok {
		return errors.New("these preferences do not support switching profiles")
	}
	captured := profileValues(profile.Settings.settings())
	for key, data := range profile.Settings.unknown() {
		var value any
		if json.Unmarshal(data, &value) != nil {
			continue
		}
		switch value.(type) {
		case bool, float64, string: // the preferences cannot hold decoded lists
			captured[key] = value
		}
	}
	captured[activeProfileKey] = profile.ID
	preferences.WriteValues(func(current map[string]any) {
		for key, value := range captured {
			current[key] = value
		}
	})
	return nil
}

var errUnknownProfile = errors.New("this profile no longer exists")

func (stored profileFile) index(id string) int {
	return slices.IndexFunc(stored.Profiles, func(profile storedProfile) bool { return profile.ID == id })
}

// checkName returns the name without surrounding spaces. except is the profile
// that may already have it.
func (stored profileFile) checkName(name, except string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("a profile needs a name")
	case utf8.RuneCountInString(name) > maxProfileName:
		return "", fmt.Errorf("a profile name can have at most %d characters", maxProfileName)
	case strings.ContainsFunc(name, func(character rune) bool { return !unicode.IsPrint(character) }):
		return "", errors.New("a profile name can only contain printable characters")
	case stored.hasName(name, except):
		return "", fmt.Errorf("a profile named %q already exists", name)
	}
	return name, nil
}

func (stored profileFile) hasName(name, except string) bool {
	return slices.ContainsFunc(stored.Profiles, func(profile storedProfile) bool {
		return profile.ID != except && strings.EqualFold(profile.Name, name)
	})
}

// freeName returns name, numbered if another profile has it.
func (stored profileFile) freeName(name string) string {
	free := name
	for number := 2; stored.hasName(free, ""); number++ {
		suffix := fmt.Sprintf(" (%d)", number)
		characters := []rune(name)
		free = string(characters[:min(len(characters), maxProfileName-len(suffix))]) + suffix
	}
	return free
}

// Changes only take a moment, so another window is not waited for longer.
const (
	lockRetries    = 100
	lockRetryDelay = 20 * time.Millisecond
)

// lock keeps other windows from changing the profiles between load and save.
func (profiles *Profiles) lock() (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(profiles.path), 0o700); err != nil {
		return nil, fmt.Errorf("lock profiles: %w", err)
	}
	for range lockRetries {
		release, locked, err := tryLock(profiles.path + ".lock")
		if err != nil {
			return nil, fmt.Errorf("lock profiles: %w", err)
		}
		if locked {
			return release, nil
		}
		time.Sleep(lockRetryDelay)
	}
	return nil, errors.New("another FileGot window is changing the profiles: try again")
}

// load returns the stored profiles with the active one up to date, even if the
// file does not have it.
func (profiles *Profiles) load() (profileFile, error) {
	stored, err := profiles.read()
	if err != nil {
		return profileFile{}, err
	}
	stored.Active = profiles.ActiveID()
	index := stored.index(stored.Active)
	if index < 0 {
		index = len(stored.Profiles)
		stored.Profiles = append(stored.Profiles, storedProfile{
			ID: stored.Active, Name: stored.freeName(firstProfileName),
		})
	}
	settings := profileValues(profiles.store.Load()).raw()
	maps.Copy(settings, stored.Profiles[index].Settings.unknown())
	stored.Profiles[index].Settings = settings
	return stored, nil
}

// read returns the content of the file. A missing one has no profiles yet.
func (profiles *Profiles) read() (profileFile, error) {
	data, err := os.ReadFile(profiles.path)
	if errors.Is(err, fs.ErrNotExist) {
		return profileFile{}, nil
	}
	if err != nil {
		return profileFile{}, fmt.Errorf("read profiles: %w", err)
	}
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return profileFile{}, fmt.Errorf("read profiles: %s: %w", profiles.path, err)
	}
	if header.SchemaVersion != profilesVersion {
		return profileFile{}, fmt.Errorf(
			"read profiles: %s has unsupported version %d", profiles.path, header.SchemaVersion)
	}
	var stored profileFile
	if err := json.Unmarshal(data, &stored); err != nil {
		return profileFile{}, fmt.Errorf("read profiles: %s: %w", profiles.path, err)
	}
	return stored, nil
}

// save replaces the file, then records the active profile if this is the first
// change to the profiles.
func (profiles *Profiles) save(stored profileFile) error {
	stored.SchemaVersion = profilesVersion
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return fmt.Errorf("save profiles: %w", err)
	}
	if err := replaceFile(profiles.path, data); err != nil {
		return fmt.Errorf("save profiles: %w", err)
	}
	profiles.store.preferences.SetString(activeProfileKey, profiles.ActiveID())
	return nil
}

// replaceFile writes data next to path and moves it into place, so that path
// always has either its old or its new content.
func replaceFile(path string, data []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
