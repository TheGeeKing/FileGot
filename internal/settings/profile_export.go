package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ProfileExportVersion is the schema version written to exported profiles. A
// file with any other version is rejected. Every setting is required, so one
// that is added after a release needs a new version and a default for it here.
const ProfileExportVersion = 1

// maxProfileSize is far above any real profile.
const maxProfileSize = 256 << 10

const (
	profileKeyName     = "name"
	profileKeySettings = "settings"
)

type exportedProfile struct {
	SchemaVersion int       `json:"schema_version"`
	Name          string    `json:"name"`
	Settings      rawValues `json:"settings"`
}

// Export renders a profile as a file for ReadProfile. Like the profile, it has
// no credentials.
func (profiles *Profiles) Export(id string) ([]byte, error) {
	stored, err := profiles.load()
	if err != nil {
		return nil, err
	}
	index := stored.index(id)
	if index < 0 {
		return nil, errUnknownProfile
	}
	value := stored.Profiles[index].Settings.settings()
	if err := validateProfile(value); err != nil {
		return nil, fmt.Errorf("this profile could not be imported again: %w", err)
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(exportedProfile{
		SchemaVersion: ProfileExportVersion, Name: stored.Profiles[index].Name, Settings: profileValues(value).raw(),
	}); err != nil {
		return nil, fmt.Errorf("encode profile: %w", err)
	}
	if buffer.Len() > maxProfileSize {
		return nil, errProfileSize
	}
	return buffer.Bytes(), nil
}

// validateProfile also checks the patterns of the naming mode that is not
// active, which would only fail later.
func validateProfile(value Settings) error {
	if err := value.NamingPreset().validate(); err != nil {
		return err
	}
	return validateValues(value)
}

var errProfileSize = fmt.Errorf("the profile is larger than %d KiB", maxProfileSize>>10)

// ImportedProfile is the checked content of an exported file.
type ImportedProfile struct {
	name  string
	value Settings
	notes []string
	// program is the full path of the MediaInfo program, if it can run here.
	program string
}

// Program is the program that the profile would run as MediaInfo, or blank if
// there is none. A file can come from someone else, so the user has to accept
// it before Import keeps it.
func (imported ImportedProfile) Program() string { return imported.program }

// ReadProfile reads an exported file and checks it completely, so that a bad
// one is never imported in part.
func ReadProfile(reader io.Reader) (ImportedProfile, error) {
	name, captured, err := readProfile(reader)
	if err != nil {
		return ImportedProfile{}, err
	}
	// Only the characters and length matter: a name in use gets a number.
	if name, err = (profileFile{}).checkName(name, ""); err != nil {
		return ImportedProfile{}, err
	}
	loaded := NewStore(captured).Load()
	// Load replaces an unknown name, which has to be refused here.
	loaded.SpecialsFolder = captured.String("library.specials_folder")
	value, notes := adaptLibraries(loaded)
	if err := validateProfile(value); err != nil {
		return ImportedProfile{}, err
	}
	return ImportedProfile{name: name, value: value, notes: notes, program: findProgram(value.MediaInfoExecutable)}, nil
}

// Import adds a profile without switching to it. The notes tell what is
// different on this machine.
func (profiles *Profiles) Import(imported ImportedProfile, keepProgram bool) (Profile, []string, error) {
	release, err := profiles.lock()
	if err != nil {
		return Profile{}, nil, err
	}
	defer release()
	stored, err := profiles.load()
	if err != nil {
		return Profile{}, nil, err
	}
	value, notes := imported.value, imported.notes
	configured := value.MediaInfoExecutable
	value.MediaInfoExecutable = ""
	switch {
	case strings.TrimSpace(configured) == "":
	case imported.program == "":
		notes = append(slices.Clone(notes), fmt.Sprintf(
			"The MediaInfo program %s was not found on a drive of this computer. FileGot locates MediaInfo itself instead.",
			configured))
	case !keepProgram:
		notes = append(slices.Clone(notes), fmt.Sprintf(
			"The program %s is not used. FileGot locates MediaInfo itself instead.", imported.program))
	default:
		value.MediaInfoExecutable = imported.program
	}
	profile, err := profiles.add(stored, stored.freeName(imported.name), value)
	if err != nil {
		return Profile{}, nil, err
	}
	return profile, notes, nil
}

// readProfile reads an exported file and checks that it has every setting with
// the right type, and nothing else.
func readProfile(reader io.Reader) (string, values, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxProfileSize+1))
	if err != nil {
		return "", nil, fmt.Errorf("read profile: %w", err)
	}
	if len(data) > maxProfileSize {
		return "", nil, errProfileSize
	}
	// Windows editors may save UTF-8 with a byte order mark.
	fields, err := readPresetFields(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if err != nil {
		return "", nil, fmt.Errorf("the profile is not a valid JSON object: %w", err)
	}

	// The version comes first: a newer file may have fields this one rejects.
	var version int
	if err := decodePresetField(fields, presetKeyVersion, &version); err != nil {
		return "", nil, err
	}
	if version != ProfileExportVersion {
		return "", nil, fmt.Errorf("unsupported %s %d: this version of FileGot reads version %d",
			presetKeyVersion, version, ProfileExportVersion)
	}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		if field != presetKeyVersion && field != profileKeyName && field != profileKeySettings {
			return "", nil, fmt.Errorf("unknown field %q in the profile", field)
		}
	}
	var name string
	if err := decodePresetField(fields, profileKeyName, &name); err != nil {
		return "", nil, err
	}
	var document json.RawMessage
	if err := decodePresetField(fields, profileKeySettings, &document); err != nil {
		return "", nil, err
	}
	settings, err := readPresetFields(document)
	if err != nil {
		return "", nil, fmt.Errorf("field %q: %w", profileKeySettings, err)
	}

	known := profileValues(Defaults())
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if _, ok := known[key]; !ok {
			return "", nil, fmt.Errorf("unknown setting %q in the profile", key)
		}
	}
	captured := values{}
	for _, key := range slices.Sorted(maps.Keys(known)) {
		raw, ok := settings[key]
		if !ok {
			return "", nil, fmt.Errorf("missing setting %q", key)
		}
		value, err := decodeLike(raw, known[key])
		if err != nil || string(raw) == "null" {
			return "", nil, fmt.Errorf("setting %q has the wrong type", key)
		}
		captured[key] = value
	}
	return name, captured, nil
}

// adaptLibraries removes the folders that cannot work on this machine, and
// tells about those that may not.
func adaptLibraries(value Settings) (Settings, []string) {
	var notes []string
	for _, library := range []struct {
		kind string
		path *string
	}{{"movie", &value.MovieLibrary}, {"TV", &value.TVLibrary}} {
		path := strings.TrimSpace(*library.path)
		switch {
		case path == "":
		case isNetworkShare(path):
			// Do not contact the server: the file may come from someone else.
			notes = append(notes, fmt.Sprintf(
				"The %s library %s is on the network. Organize will move files there: change it in Settings if you do not know it.",
				library.kind, path))
		case !isLocalPath(path):
			notes = append(notes, fmt.Sprintf(
				"The %s library %s is not a folder of this system and was left blank.", library.kind, path))
			*library.path = ""
		case !isFolder(path):
			// The drive may only be disconnected. Organize refuses a missing folder.
			notes = append(notes, fmt.Sprintf(
				"The %s library %s does not exist on this computer. Create it or change it in Settings.",
				library.kind, path))
		}
	}
	return value, notes
}

// isLocalPath reports whether path is absolute and on a drive. Windows has many
// ways to name a server, such as \\server and \??\UNC\server, so there only a
// drive letter is accepted.
func isLocalPath(path string) bool {
	volume := filepath.VolumeName(path)
	return filepath.IsAbs(path) && (runtime.GOOS != "windows" || len(volume) == 2 && volume[1] == ':')
}

// isNetworkShare recognizes the usual \\server\share on Windows.
func isNetworkShare(path string) bool {
	volume := filepath.ToSlash(filepath.VolumeName(path))
	return strings.HasPrefix(volume, "//") && !strings.HasPrefix(volume, "//?") && !strings.HasPrefix(volume, "//.")
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// findProgram returns the full path of a program, or blank if it cannot run or
// is not on a drive. Mapped network drives count as drives.
func findProgram(configured string) string {
	configured = strings.TrimSpace(configured)
	isCommand := !strings.ContainsAny(configured, `/\:`)
	// Checked before looking: that alone would contact a server.
	if configured == "" || !isCommand && !isLocalPath(configured) {
		return ""
	}
	candidates := []string{configured}
	if isCommand {
		// exec.LookPath would also look in the folders of PATH on servers.
		candidates = nil
		for _, folder := range filepath.SplitList(os.Getenv("PATH")) {
			if isLocalPath(folder) {
				candidates = append(candidates, filepath.Join(folder, configured))
			}
		}
	}
	for _, candidate := range candidates {
		if program, err := exec.LookPath(candidate); err == nil && isLocalPath(program) {
			return program
		}
	}
	return ""
}
