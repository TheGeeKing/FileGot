package media

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/TheGeeKing/FileGot/internal/metadata"
)

var videoExtensions = map[string]struct{}{
	".mkv": {}, ".mp4": {}, ".m4v": {}, ".avi": {}, ".mov": {}, ".wmv": {},
	".ts": {}, ".m2ts": {}, ".webm": {}, ".mpg": {}, ".mpeg": {},
}

type DiscoverOptions struct {
	Recursive    bool
	IgnoreHidden bool
	// OnSkip, when set, is called once for each subfolder that cannot be fully
	// read. The files that could be listed in it are still returned.
	OnSkip func(folder string, err error)
}

// walkDir is replaced by tests to simulate unreadable folders.
var walkDir = filepath.WalkDir

// Discover returns the video files in paths. A path that cannot be read does not
// stop the others: the files found are returned together with the joined errors.
func Discover(paths []string, options DiscoverOptions) ([]File, error) {
	return DiscoverContext(context.Background(), paths, options)
}

// DiscoverContext is Discover, but fails once ctx is done.
func DiscoverContext(ctx context.Context, paths []string, options DiscoverOptions) ([]File, error) {
	seen := make(map[string]struct{})
	var files []File
	var failures []error

	add := func(path string) error {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		absolute = filepath.Clean(absolute)
		key := pathKey(absolute)
		if _, exists := seen[key]; exists {
			return nil
		}
		if !IsVideo(absolute) || metadata.IsTemporary(absolute) {
			return nil
		}
		seen[key] = struct{}{}
		parsed := Parse(absolute)
		status := Unmatched
		message := ""
		if parsed.Problem != "" {
			status = Unsupported
			message = parsed.Problem
		}
		files = append(files, File{Path: absolute, Parsed: parsed, Status: status, Message: message})
		return nil
	}

	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", path, err))
			continue
		}
		if !info.IsDir() {
			if err := add(path); err != nil {
				failures = append(failures, err)
			}
			continue
		}

		root := filepath.Clean(path)
		err = walkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if current == root {
					return walkErr
				}
				absolute, err := filepath.Abs(current)
				if err != nil {
					return err
				}
				key := pathKey(absolute)
				if _, exists := seen[key]; exists {
					return nil
				}
				seen[key] = struct{}{}
				if options.OnSkip != nil {
					options.OnSkip(current, walkErr)
				}
				return nil
			}
			if current != root && entry.IsDir() && !options.Recursive {
				return filepath.SkipDir
			}
			if current != root && options.IgnoreHidden && isHidden(current, entry) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			return add(current)
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("scan %s: %w", root, err))
		}
	}

	return files, errors.Join(failures...)
}

// pathKey is the same for every spelling of an absolute path.
func pathKey(absolute string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(absolute)
	}
	return absolute
}

func IsVideo(path string) bool {
	_, ok := videoExtensions[strings.ToLower(filepath.Ext(path))]
	return ok
}
