package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Values struct {
	Title         string
	OriginalTitle string
	Date          string
	Series        string
	Season        int
	Episode       int
	TMDBID        int
	Overview      string
	Genre         string
	LawRating     string
	Directors     []string
	Writers       []string
	Actors        []string
	IsEpisode     bool
	// Cleared are the fields whose old value is removed from the container,
	// because the source of these values never has them. Any other empty value
	// leaves the old one alone. It covers the original title, the rating, the
	// credits and the TMDB ID.
	Cleared WriteFields
}

// WriteFields selects which Values are written into a container.
type WriteFields struct {
	Title         bool
	OriginalTitle bool
	Comment       bool
	DateReleased  bool
	Genre         bool
	LawRating     bool
	Directors     bool
	Writers       bool
	Actors        bool
	TMDBID        bool
	SeriesInfo    bool
}

func AllWriteFields() WriteFields {
	return WriteFields{
		Title: true, OriginalTitle: true, Comment: true, DateReleased: true,
		Genre: true, LawRating: true, Directors: true, Writers: true,
		Actors: true, TMDBID: true, SeriesInfo: true,
	}
}

func (values Values) Filtered(fields WriteFields) Values {
	// Season 0 means specials, so no season has to be negative.
	filtered := Values{IsEpisode: values.IsEpisode, Season: -1}
	filtered.Cleared = WriteFields{
		OriginalTitle: fields.OriginalTitle && values.Cleared.OriginalTitle,
		LawRating:     fields.LawRating && values.Cleared.LawRating,
		Directors:     fields.Directors && values.Cleared.Directors,
		Writers:       fields.Writers && values.Cleared.Writers,
		Actors:        fields.Actors && values.Cleared.Actors,
		TMDBID:        fields.TMDBID && values.Cleared.TMDBID,
	}
	if fields.Title {
		filtered.Title = values.Title
	}
	if fields.OriginalTitle {
		filtered.OriginalTitle = values.OriginalTitle
	}
	if fields.Comment {
		filtered.Overview = values.Overview
	}
	if fields.DateReleased {
		filtered.Date = values.Date
	}
	if fields.Genre {
		filtered.Genre = values.Genre
	}
	if fields.LawRating {
		filtered.LawRating = values.LawRating
	}
	if fields.Directors {
		filtered.Directors = append([]string(nil), values.Directors...)
	}
	if fields.Writers {
		filtered.Writers = append([]string(nil), values.Writers...)
	}
	if fields.Actors {
		filtered.Actors = append([]string(nil), values.Actors...)
	}
	if fields.TMDBID {
		filtered.TMDBID = values.TMDBID
	}
	if fields.SeriesInfo {
		filtered.Series = values.Series
		filtered.Season = values.Season
		filtered.Episode = values.Episode
	}
	return filtered
}

type Writer struct {
	run     func(ctx context.Context, name string, args ...string) ([]byte, error)
	timeout time.Duration // when set, overrides per-tool defaults (tests)
}

const (
	defaultProbeTimeout = 10 * time.Second
	defaultRemuxTimeout = 30 * time.Second
)

func NewWriter() *Writer {
	return &Writer{
		run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			command := exec.CommandContext(ctx, name, args...)
			detach(command)
			return command.CombinedOutput()
		},
	}
}

func (writer *Writer) toolTimeout(name string) time.Duration {
	if writer.timeout > 0 {
		return writer.timeout
	}
	if name == "ffmpeg" {
		return defaultRemuxTimeout
	}
	return defaultProbeTimeout
}

func (writer *Writer) runTool(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), writer.toolTimeout(name))
	defer cancel()
	if writer.run == nil {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}
	return writer.run(ctx, name, args...)
}

func Supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mp4", ".m4v", ".mov":
		return true
	default:
		return false
	}
}

func (writer *Writer) Differs(path string, values Values) (bool, error) {
	if strings.EqualFold(filepath.Ext(path), ".mkv") {
		return writer.mkvDiffers(path, values)
	}
	output, err := writer.runTool("ffprobe", "-v", "error", "-show_entries", "format_tags", "-of", "json", path)
	if err != nil {
		return false, fmt.Errorf("ffprobe: %w: %s", err, strings.TrimSpace(string(output)))
	}
	var probe struct {
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &probe); err != nil {
		return false, fmt.Errorf("parse ffprobe metadata: %w", err)
	}
	actual := make(map[string]string, len(probe.Format.Tags))
	for key, value := range probe.Format.Tags {
		actual[strings.ToLower(key)] = value
	}
	for _, entry := range ffmpegMetadataEntries(values) {
		if (entry.value != "" || entry.cleared) && actual[entry.key] != entry.value {
			return true, nil
		}
	}
	return false, nil
}

// WriteInPlace writes metadata into the container at path without creating a
// second copy. MKV uses mkvpropedit; MP4/MOV/M4V use ffmpeg stream-copy to a
// temp file that replaces the original atomically.
func (writer *Writer) WriteInPlace(path string, values Values) error {
	if strings.EqualFold(filepath.Ext(path), ".mkv") {
		return writer.WriteMKVInPlace(path, values)
	}
	return writer.writeMP4InPlace(path, values)
}

const temporaryMark = ".filegot-tmp"

// IsTemporary reports whether path is the unfinished copy that writing metadata
// makes next to a file.
func IsTemporary(path string) bool {
	return strings.HasSuffix(strings.TrimSuffix(path, filepath.Ext(path)), temporaryMark)
}

func (writer *Writer) writeMP4InPlace(path string, values Values) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + temporaryMark + filepath.Ext(path)
	args := []string{"-v", "error", "-y", "-i", path, "-map", "0", "-c", "copy", "-map_metadata", "0"}
	args = append(args, "-movflags", "use_metadata_tags")
	for _, entry := range ffmpegMetadataEntries(values) {
		// ffmpeg removes a tag that is set to nothing.
		if entry.value != "" || entry.cleared {
			args = append(args, "-metadata", entry.key+"="+entry.value)
		}
	}
	args = append(args, tmp)
	if output, err := writer.runTool("ffmpeg", args...); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err := os.Chmod(tmp, info.Mode().Perm()); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("preserve mode: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace original: %w", err)
	}
	return nil
}

type ffmpegEntry struct {
	key, value string
	cleared    bool
}

func ffmpegMetadataEntries(values Values) []ffmpegEntry {
	season := ""
	if values.IsEpisode {
		season = optionalSeason(values.Season)
	}
	return []ffmpegEntry{
		{"title", values.Title, false},
		{"original_title", values.OriginalTitle, values.Cleared.OriginalTitle},
		{"date", values.Date, false},
		{"show", values.Series, false},
		{"season_number", season, false},
		{"episode_sort", optionalInt(values.Episode), false},
		{"tmdb_id", optionalInt(values.TMDBID), values.Cleared.TMDBID},
		{"synopsis", values.Overview, false},
		{"genre", values.Genre, false},
		{"rating", values.LawRating, values.Cleared.LawRating},
		{"director", strings.Join(values.Directors, "; "), values.Cleared.Directors},
		{"writer", strings.Join(values.Writers, "; "), values.Cleared.Writers},
		{"artist", strings.Join(values.Actors, "; "), values.Cleared.Actors},
	}
}

func optionalInt(value int) string {
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value)
}

// optionalSeason keeps season 0, which Matroska and MP4 use for specials.
func optionalSeason(value int) string {
	if value < 0 {
		return ""
	}
	return strconv.Itoa(value)
}
